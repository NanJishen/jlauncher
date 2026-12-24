package main

import (
	_ "embed"
	"flag"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// 托盘图标：128 px 的小图，足够托盘用；resources/icon.png（512 px）只留给 exe 图标，不再内嵌进程序。
//
//go:embed assets/tray.png
var defaultTrayIcon []byte

// 内置的默认配置：首次运行、exe 旁边没有 config.json 时用它生成一份（安装包不带 config.json，
// 这样升级安装不会覆盖用户自己的配置和调整过的顺序）。
//
//go:embed config.example.json
var defaultConfig []byte

// windowTitle 是启动器窗口的标题（窗口无边框、不在任务栏，用户看不到它）。
// 全局鼠标监听要靠它找到启动器的窗口，所以取一个不会和别的窗口重名的值。
const windowTitle = "极限启动器 JLauncher"

// launcher 是应用的全部状态。除标注的以外，字段都只在主线程访问。
type launcher struct {
	cfg      *Config
	cfgPath  string
	onTop    bool
	showCats bool // 是否显示分类栏（window.showCategories）
	panel    *mygo.Window
	quitting bool // 正在退出：OnClose 不再拦截

	shown       atomic.Bool // 启动器当前是否显示；鼠标监听线程也会读它，所以用原子变量
	refreshHook func()      // 通知鼠标监听：显示状态变了，重新评估是否需要钩子

	contentH   int // 内容区高度
	winW, winH int // 窗口大小（DIP），子菜单浮层、浮动搜索框定位用
	maxResults int // 搜索结果最多显示几条

	tab      int   // 当前分类
	lastTab  int   // 上一帧的分类，用于检测切换分类
	gridSel  int   // 网格中键盘选中的项（-1 表示没有）
	subSel   int   // 子菜单中键盘选中的项（-1 表示没有）
	openMenu *Item // 当前展开的子菜单（同一时间只开一个）

	modal        atomic.Int32 // >0：正在显示系统对话框（选文件、确认删除），此时不要因为失焦自动收回
	settingsOpen bool         // 设置面板（托盘菜单“配置”）是否打开
	prompt      *promptState // 正在显示的输入浮层（重命名、设参数等）；nil 表示没有
	promptSeq   int          // 输入浮层的序号，用作输入框的 key
	searchOpen  bool         // 搜索框是否显示（平时隐藏，Ctrl+F 才出现）
	focusSearch bool // 下一帧让搜索框获得焦点
	session     int  // 每次重置时 +1，换掉搜索框的 key 让它重建
	query       string
	results     []*Item
	sel         int // 搜索结果中选中的项

	iconPx    int                             // 图标的像素尺寸（随显示缩放）
	icons     map[string]*ui.Bitmap           // 已解码的位图，按图标来源路径缓存；nil 值表示取不到
	pending   map[string]bool                 // 正在后台提取的图标
	iconCache *iconCache                      // 磁盘缓存（nil 表示未启用）
	catIcons  map[*Category]func(*ui.Context) // 分类的 SVG 图标绘制函数；没有图标的分类不在表里

	keys map[string]keyTarget // 程序内快捷键（小写）→ 启动项

	lastWheel time.Time // 上一次滚轮切换分类
	lastDir   time.Time // 上一次“打开所在目录”
}

func main() {
	// 中间进程模式：启动软件后立即退出，让软件不成为启动器的子进程（见 launch_windows.go 的 startRaw）
	if len(os.Args) == 5 && os.Args[1] == spawnFlag {
		os.Exit(runSpawn(os.Args[2], os.Args[3], os.Args[4]))
	}

	cfgPath := flag.String("config", "", "config.json 路径（默认与程序同目录）")
	onTop := flag.Bool("ontop", false, "窗口始终置顶")
	flag.Parse()

	debug.SetGCPercent(30)

	if *cfgPath == "" {
		exe, _ := os.Executable()
		*cfgPath = filepath.Join(filepath.Dir(exe), "config.json")
		if _, err := os.Stat(*cfgPath); err != nil {
			if _, err := os.Stat("config.json"); err == nil {
				*cfgPath = "config.json" // 当前目录里有（开发时 go run）
			} else {
				_ = os.WriteFile(*cfgPath, defaultConfig, 0o644) // 首次运行：生成默认配置
			}
		}
	}
	if abs, err := filepath.Abs(*cfgPath); err == nil {
		*cfgPath = abs // 托盘菜单“打开配置文件”需要绝对路径
	}

	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	a := &launcher{
		cfgPath: *cfgPath,
		onTop:   *onTop,
		icons:   map[string]*ui.Bitmap{},
		pending: map[string]bool{},
		gridSel: -1,
		subSel:  -1,
	}

	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitting = true })
	mygo.App.OnSecondInstance(func([]string, string) { a.show() })
	mygo.App.WhenReady(a.ready)

	if err := mygo.App.Run(); err != nil {
		os.Exit(1)
	}
}

// ready 在 MyGo 应用就绪后执行：读取配置，创建窗口、托盘、全局热键和鼠标监听。
func (a *launcher) ready() {
	cfg, err := loadConfig(a.cfgPath)
	if err != nil {
		go func() { // 对话框会阻塞，不能占着主线程
			mygo.Dialog.Error("极限启动器", err.Error())
			os.Exit(1)
		}()
		return
	}
	a.cfg = cfg
	a.showCats = cfg.Window.ShowCategoriesOn()
	independentLaunch = cfg.Window.IndependentLaunchOn()

	a.iconPx = iconPixels()
	if cfg.Window.IconCacheOn() {
		a.iconCache = newIconCache(a.iconPx)
	}
	a.loadCategoryIcons()
	a.buildKeyMap()

	a.createWindow()
	a.setupTray()
	a.registerHotkey()
	a.startMouseListeners()

	// 启动完成后才回收内存：此刻托盘、热键、窗口还在初始化，立刻回收会漏掉之后才产生的内存。
	// 分几次做（1s / 3s / 8s），等启动阶段的内存全部稳定下来，效果与“显示后再隐藏”一致。
	trimLater(1*time.Second, 3*time.Second, 8*time.Second)
	if a.iconCache != nil {
		go a.validateIcons()
	}
}

// createWindow 创建启动器窗口：面板只创建一次，以隐藏状态常驻，用完隐藏而不是关闭。
func (a *launcher) createWindow() {
	w, h := a.layout()
	a.panel = mygo.NewWindow(mygo.WindowOptions{
		Title:           windowTitle,
		Panel:           true,
		Hidden:          true,
		Frameless:       true,
		CornerRadius:    14,
		Width:           w,
		Height:          h,
		AlwaysOnTop:     a.onTop,
		DisableResize:   true,
		DisableMaximize: true,
		Content:         ui.View(a.view),
	})
	a.panel.OnClose(func(e *mygo.CloseEvent) { // 没有被处理的 Esc / Alt+F4
		if !a.quitting {
			e.PreventDefault()
			a.hide()
		}
	})

	// 点击其他地方（窗口失去焦点）时自动收回。
	// 子菜单画在窗口内部（见 submenuOverlay），不会产生抢焦点的浮出窗口，所以失焦就是真的离开了。
	// 失去焦点就收回（系统对话框打开期间例外）。
	a.panel.OnBlur(func() {
		// 用自己维护的 shown 去重：hide() 会先把它置为 false，
		// 即使 Hide() 又引发失焦事件，也不会再次进入 hide()，避免“隐藏→失焦→隐藏”的循环。
		if a.shown.Load() && a.autoHideNow() {
			a.hide()
		}
	})
}

// autoHideNow 此刻是否应该自动收回：点击其他地方 / 失去焦点总是收回，只有系统对话框开着时例外。
func (a *launcher) autoHideNow() bool { return a.modal.Load() == 0 }

// startMouseListeners 启动全局鼠标监听（Windows 低级鼠标钩子，按需安装，见 desktop_windows.go）：
//   - 双击桌面空白处：让启动器的左上角出现在鼠标位置（window.desktopDoubleClick 可关闭）
//   - 启动器显示时，在它之外按下鼠标就收回：不依赖窗口失焦事件，
//     因为从桌面呼出时窗口有时拿不到焦点，也就收不到失焦事件
func (a *launcher) startMouseListeners() {
	handlers := mouseHandlers{IsVisible: a.shown.Load, WindowTitle: windowTitle}
	if a.cfg.Window.DesktopDoubleClickOn() {
		handlers.OnDesktopDoubleClick = func() { a.panel.Update(a.showAtCursor) }
	}
	// 外部点击的钩子只在启动器显示时才安装；点到启动器以外的地方就收回（系统对话框打开期间例外）
	handlers.OnOutsideClick = func() {
		a.panel.Update(func() {
			if a.shown.Load() && a.autoHideNow() {
				a.hide()
			}
		})
	}
	a.refreshHook = startMouseHooks(handlers)
}
