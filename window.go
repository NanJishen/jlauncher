package main

import (
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

// ---- 显示 / 隐藏 ----

var trimBusy atomic.Bool

// trimLater 在给定的（递增）延迟后依次回收内存。
// 已经有一组回收计划在等待时，直接忽略新的，避免反复触发时 goroutine 和整堆回收越积越多。
func trimLater(delays ...time.Duration) {
	if !trimBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer trimBusy.Store(false)
		var elapsed time.Duration
		for _, d := range delays {
			time.Sleep(d - elapsed)
			elapsed = d
			trimMemory()
		}
	}()
}

// show 在鼠标所在显示器的正中央呼出；showAtCursor 让启动器的左上角位于鼠标位置（双击桌面时用）。
func (a *launcher) show()         { a.showAt(false) }
func (a *launcher) showAtCursor() { a.showAt(true) }

func (a *launcher) showAt(atCursor bool) {
	if a.panel == nil {
		return
	}
	a.tab, a.lastTab = 0, 0 // 每次呼出都从“首页”（第一个分类）开始
	a.resetSearch()

	pt := mygo.Screen.CursorScreenPoint()
	d := mygo.Screen.DisplayNearestPoint(pt)
	w, h := a.panel.Size()
	if atCursor {
		x, y := placeTopLeft(float64(pt.X), float64(pt.Y), w, h,
			d.WorkArea.X, d.WorkArea.Y, d.WorkArea.Width, d.WorkArea.Height)
		a.panel.SetPosition(x, y)
		nudgeForeground() // 从桌面点击呼出时，系统常拒绝把焦点交给后台进程；先模拟一次 Alt 按键解除限制
	} else {
		a.panel.SetPosition(d.WorkArea.X+(d.WorkArea.Width-w)/2, d.WorkArea.Y+(d.WorkArea.Height-h)/2)
	}
	hideWindowBorder(windowTitle, windowBgRef) // 去掉 Windows 11 给窗口画的那圈细边框
	a.panel.Show()
	a.panel.Focus()
	a.shown.Store(true)
	a.notifyHook()

	if atCursor { // 焦点没拿到就收不到失焦事件，也就不会自动收回：多试几次
		go func() {
			for _, delay := range []time.Duration{60 * time.Millisecond, 90 * time.Millisecond, 150 * time.Millisecond} {
				time.Sleep(delay)
				a.panel.Update(func() {
					if a.shown.Load() && !a.panel.IsFocused() {
						a.panel.Focus()
					}
				})
			}
		}()
	}
}

// placeTopLeft 让 w×h 的窗口左上角位于 (px, py)（鼠标位置），并限制在工作区 (ax, ay, aw, ah) 之内：
// 靠近右 / 下边缘放不下时，整体往左 / 上挪到刚好放下。
func placeTopLeft[T ~int | ~int32 | ~int64 | ~float32 | ~float64](px, py float64, w, h, ax, ay, aw, ah T) (T, T) {
	clamp := func(v, lo, hi float64) float64 {
		if v > hi {
			v = hi
		}
		if v < lo {
			v = lo
		}
		return v
	}
	x := clamp(px, float64(ax), float64(ax+aw-w))
	y := clamp(py, float64(ay), float64(ay+ah-h))
	return T(x), T(y)
}

// notifyHook 告诉鼠标监听启动器的显示状态变了。
func (a *launcher) notifyHook() {
	if a.refreshHook != nil {
		a.refreshHook()
	}
}

func (a *launcher) hide() {
	wasShown := a.shown.Swap(false) // 先置位再 Hide：Hide 引发的失焦事件就不会再进来
	a.resetSearch()
	if a.panel != nil {
		a.panel.Hide()
	}
	if wasShown { // 只有真正从“显示”变为“隐藏”才通知监听并回收
		a.notifyHook()
		trimLater(800*time.Millisecond, 3*time.Second) // 稍等片刻，避开启动应用时的瞬时峰值
	}
}

// resetSearch 回到初始的浏览状态：清空搜索和选择，收起子菜单和搜索框，
// 并换一个 key 让搜索框重建（丢掉它的输入和焦点状态）。
func (a *launcher) resetSearch() {
	a.query, a.results, a.sel = "", nil, 0
	a.gridSel, a.subSel, a.openMenu = -1, -1, nil
	a.searchOpen, a.focusSearch = false, false
	a.session++
}

func (a *launcher) toggle() {
	if a.shown.Load() {
		a.hide()
	} else {
		a.show()
	}
}

// ---------------------------------------------------------------
// 托盘（双击显示）/ 全局热键
// ---------------------------------------------------------------

// launch 启动条目：先收回启动器，再在后台启动（访问网络盘等可能较慢）；失败时弹窗提示。
func (a *launcher) launch(it *Item) {
	a.hide()
	go func() {
		if err := launchItem(it); err != nil {
			mygo.Dialog.Error("启动失败："+it.Name, err.Error())
		}
	}()
}

// ---- 托盘 / 全局热键 ----

func (a *launcher) trayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示", Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
		// Relaunch：退出后用相同的参数再次启动；单实例锁会让新实例等旧实例退出后再运行
		{Label: "重启", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Relaunch() }},
		{Label: "配置", Click: func(*mygo.MenuItem, *mygo.Window) { a.openConfig() }},
		{Label: "刷新图标", Click: func(*mygo.MenuItem, *mygo.Window) { a.refreshIcons() }},
		mygo.Separator(),
		{Role: mygo.RoleQuit, Label: "退出"},
	})
}

func (a *launcher) setupTray() {
	icon := defaultTrayIcon
	if p := a.cfg.Window.TrayIcon; p != "" {
		if b := icoToPNG(winPath(p), 32); b != nil {
			icon = b
		} else if b, err := os.ReadFile(winPath(p)); err == nil {
			icon = b
		}
	}

	// 带菜单的托盘会在单击时直接弹出菜单，收不到双击；
	// 所以托盘本身不设菜单：左键双击显示启动器，右键临时挂上菜单并弹出。
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:    icon,
		ToolTip: "极限启动器（双击打开）",
	})
	if err != nil {
		return
	}
	a.tray = tray

	tray.OnClick(func() {
		now := time.Now()
		if !a.lastClick.IsZero() && now.Sub(a.lastClick) <= doubleClickTime() {
			a.lastClick = time.Time{}
			a.show()
			return
		}
		a.lastClick = now
	})
	tray.OnRightClick(func() {
		tray.SetMenu(a.trayMenu())
		tray.PopUpMenu()
		tray.SetMenu(nil) // 弹出结束后清除，保证左键继续走 OnClick
	})
}

func (a *launcher) registerHotkey() {
	spec := a.cfg.Window.Hotkey
	if err := mygo.GlobalShortcut.Register(spec, a.toggle); err != nil {
		go func() {
			_ = mygo.NewNotification(mygo.NotificationOptions{
				Title: "极限启动器",
				Body:  fmt.Sprintf("全局热键注册失败（可能被其他软件占用）：%s", spec),
			}).Show()
		}()
	}
}

// ---------------------------------------------------------------
// 图标：按需加载
// ---------------------------------------------------------------

// openConfig 用系统默认的程序打开配置文件（托盘菜单“配置”）。
func (a *launcher) openConfig() {
	go func() { // 打开失败要弹对话框，不能占着主线程
		if err := shellExecute(a.cfgPath, "", ""); err != nil {
			mygo.Dialog.Error("极限启动器", "无法打开配置文件："+err.Error())
		}
	}()
}
