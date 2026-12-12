package main

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// keyTarget 快捷键对应的启动项，以及它所在的分类（用于带子项的启动项：先切到那个分类再展开）。
type keyTarget struct {
	item *Item
	cat  int
}

// buildKeyMap 收集配置里所有启动项的 key 字段（含子菜单里的）。
// key 可以是单个字符（字母、数字、符号都行），也可以是功能键 F1–F24；不区分大小写；重复的保留靠前的。
func (a *launcher) buildKeyMap() {
	a.keys = map[string]keyTarget{}
	for ci, cat := range a.cfg.Categories {
		walkItems(cat.Items, func(it *Item) {
			k := strings.ToLower(strings.TrimSpace(it.Key))
			if k == "" {
				return
			}
			if !isFunctionKey(k) && utf8.RuneCountInString(k) != 1 {
				return
			}
			if _, dup := a.keys[k]; dup { // 重复的快捷键保留靠前的
				return
			}
			a.keys[k] = keyTarget{item: it, cat: ci}
		})
	}
}

// rootInput 是焦点元素（见 view 里的 catcher）的输入处理：
// 键入的字符和功能键触发启动项快捷键，回车、方向键操作选择；其余（滚轮等）交给 wheel。
func (a *launcher) rootInput(ev ui.InputEvent) bool {
	switch {
	case ev.Kind == ui.InputText: // 键入的字符
		if ev.Text == "/" && !a.searching() {
			if _, taken := a.keys["/"]; !taken { // “/”没有被启动项占用时：打开搜索框（同 Ctrl+F）
				a.openSearch()
				return true
			}
		}
		return a.runKey(ev.Text)
	case ev.Kind == ui.InputKeyDown && ev.Mods == 0:
		if name, ok := functionKeyName(int(ev.Code)); ok { // 功能键：没有“文本”，要看按键本身
			return a.runKey(name)
		}
		// 有焦点的元素保留回车，窗口级的 c.Shortcut 收不到它，所以回车和方向键在这里直接处理
		if a.navKey(ev.Key) {
			return true
		}
	case ev.Kind == ui.InputKeyDown && ev.Mods == ui.Alt && ev.Key == ui.KeyEnter:
		return a.activate(true) // Alt+回车：打开所在目录
	}
	return a.wheel(ev)
}

// navKey 处理不带修饰键的回车和方向键：启动选中项，或在网格 / 子菜单 / 搜索结果里移动选择。
func (a *launcher) navKey(key ui.Key) bool {
	switch key {
	case ui.KeyEnter:
		return a.activate(false)
	case ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight:
		return a.moveSel(key)
	}
	return false
}

// searchKey 是搜索框（按 Ctrl+F 才出现）的按键处理：
//
//	Esc       先清空搜索词 / 收起子菜单，再收起搜索框，最后才隐藏窗口
//	Alt+Enter 打开选中项所在的目录
//	回车、方向键 同 navKey（搜索时 ↑↓ 在结果间移动，←→ 仍然移动光标）
func (a *launcher) searchKey(k ui.TextKey) bool {
	switch {
	case k.Mods == 0 && k.Key == ui.KeyEscape:
		if a.query != "" {
			k.SetText("")
			a.query, a.results, a.sel = "", nil, 0
			return true
		}
		if a.openMenu != nil {
			a.openMenu, a.subSel = nil, -1
			return true
		}
		if a.searchOpen { // 搜索词已经是空的：收起搜索框
			a.searchOpen = false
			return true
		}
	case k.Mods == ui.Alt && k.Key == ui.KeyEnter:
		return a.activate(true)
	case k.Key == ui.KeyTab && (k.Mods == 0 || k.Mods == ui.Shift): // Tab / Shift+Tab 切换分类（同时结束搜索）
		return a.cycleTab(k.Mods == ui.Shift)
	case k.Mods == 0:
		return a.navKey(k.Key)
	}
	return false
}

// moveSel 按方向键移动当前选择；返回 true 表示按键已被处理（不再移动输入框光标）。
func (a *launcher) moveSel(key ui.Key) bool {
	if a.searching() { // 搜索中：结果是竖向列表
		if (key != ui.KeyUp && key != ui.KeyDown) || len(a.results) == 0 {
			return false // 左右留给输入框移动光标
		}
		step := 1
		if key == ui.KeyUp {
			step = -1
		}
		a.sel = (a.sel + step + len(a.results)) % len(a.results)
		return true
	}
	if a.openMenu != nil { // 子菜单已展开：在子菜单里移动
		a.subSel = stepGrid(a.subSel, len(a.openMenu.Items), menuCols(a.openMenu), key)
		return true
	}
	items := a.cfg.Categories[a.tab].Items
	a.gridSel = stepGrid(a.gridSel, len(items), a.cfg.Window.Columns, key)
	return true
}

// stepGrid 在 n 项、每行 cols 列的网格里移动选择；还没有选择时，任意方向键都选中第一项。
func stepGrid(sel, n, cols int, key ui.Key) int {
	if n == 0 {
		return -1
	}
	if sel < 0 || sel >= n {
		return 0
	}
	switch key {
	case ui.KeyLeft:
		if sel > 0 {
			return sel - 1
		}
	case ui.KeyRight:
		if sel < n-1 {
			return sel + 1
		}
	case ui.KeyUp:
		if sel-cols >= 0 {
			return sel - cols
		}
	case ui.KeyDown:
		if sel+cols < n {
			return sel + cols
		}
		if sel/cols < (n-1)/cols { // 下一行不够长：落到最后一项
			return n - 1
		}
	}
	return sel
}

// menuCols 子菜单的列数（最多 4 列）。
func menuCols(it *Item) int {
	if n := len(it.Items); n < 4 {
		return max(n, 1) // 空菜单也占一格的宽度，用来显示提示
	}
	return 4
}

// currentSelection 返回键盘当前选中的项；没有选中时返回 nil。
func (a *launcher) currentSelection() *Item {
	if a.searching() {
		if a.sel >= 0 && a.sel < len(a.results) {
			return a.results[a.sel]
		}
		return nil
	}
	if a.openMenu != nil {
		if a.subSel >= 0 && a.subSel < len(a.openMenu.Items) {
			return a.openMenu.Items[a.subSel]
		}
		return nil
	}
	items := a.cfg.Categories[a.tab].Items
	if a.gridSel >= 0 && a.gridSel < len(items) {
		return items[a.gridSel]
	}
	return nil
}

// activate 对选中项执行 Enter（启动 / 展开子菜单）或 Alt+Enter（打开所在目录）。
func (a *launcher) activate(openDir bool) bool {
	it := a.currentSelection()
	if it == nil {
		if openDir {
			return false
		}
		return a.everythingFallback() // 搜索没有本地匹配：回车交给 Everything（配置开启时）
	}
	if openDir {
		// Alt+Enter 可能同时从输入框和窗口快捷键两条路径到达，300ms 内只处理一次
		if time.Since(a.lastDir) < 300*time.Millisecond {
			return true
		}
		a.lastDir = time.Now()
		a.openDir(it)
		return true
	}
	if it.IsMenu() {
		a.openMenu, a.subSel = it, 0
		return true
	}
	a.launch(it)
	return true
}

// openSearch 显示搜索框并让它获得焦点（Ctrl+F 和 / 共用）。
func (a *launcher) openSearch() {
	a.searchOpen, a.focusSearch = true, true
	a.session++
}

// everythingFallback 在“正在搜索但没有本地匹配”时，如果配置开启了 everything，
// 就把搜索词交给本机常驻的 Everything（弹它的结果窗口）并收回启动器。
// 返回 true 表示这次回车已被接管。
func (a *launcher) everythingFallback() bool {
	q := strings.TrimSpace(a.query)
	if !a.cfg.EverythingOn() || !a.searching() || q == "" {
		return false
	}
	exe := findEverythingExe(a.cfg.EverythingPath)
	if exe == "" {
		go mygo.Dialog.Error("极限启动器", // 对话框会阻塞，不能占着主线程
			"没有找到 Everything。\n请确认 Everything 1.5 已安装并常驻，或在配置里用 everythingPath 指定它的 exe 路径。")
		return true
	}
	// Everything 1.5 的 -search* 会把后续整段命令行当作字面搜索词，
	// 不需要再给搜索词套引号，也不会因空格、引号等字符破坏参数边界。
	// 注意：-search* 是 Everything 1.5 功能，本项目的此调用方式面向 1.5。
	if err := startRaw(exe, `-search* `+q, ""); err != nil {
		go mygo.Dialog.Error("极限启动器", "调用 Everything 失败："+err.Error())
		return true
	}
	a.hide()
	return true
}

// ---------------------------------------------------------------
// 鼠标滚轮 / 功能键 / 点击
// ---------------------------------------------------------------

// wheel 滚轮切换分类（搜索时不切换）；短时间内的连续滚动只算一次，避免触摸板一滑翻过好几个分类。
func (a *launcher) wheel(ev ui.InputEvent) bool {
	n := len(a.cfg.Categories)
	if ev.Kind != ui.InputScroll || ev.DY == 0 || n < 2 || a.searching() {
		return false
	}
	if time.Since(a.lastWheel) < 120*time.Millisecond {
		return true
	}
	a.lastWheel = time.Now()
	step := 1
	if ev.DY < 0 {
		step = -1
	}
	a.tab = (a.tab + step + n) % n
	a.openMenu = nil
	return true
}

// cycleTab 切换到下一个（back 为 true 时上一个）分类，首尾循环；只有一个分类时什么也不做，
// 但仍返回 true，不让 Tab 去移动焦点。切换后回到初始浏览状态（清空搜索、选择，收起子菜单），
// 和点分类标签的效果一致。
func (a *launcher) cycleTab(back bool) bool {
	n := len(a.cfg.Categories)
	if n < 2 {
		return true
	}
	step := 1
	if back {
		step = -1
	}
	a.tab = (a.tab + step + n) % n
	a.lastTab = a.tab
	a.resetSearch()
	return true
}

// 功能键用 InputEvent.Code 识别：它的值是 USB HID 键盘页的用途 ID（见 MyGo 文档“输入”一节），
// F1–F12 是 0x3A–0x45（58–69），F13–F24 是 0x68–0x73（104–115）。
// 直接比较数值，不依赖按键常量的名字。
const (
	hidF1  = 58
	hidF13 = 104
)

// functionKeyName 把按键编码转成 "f1"…"f24"；不是功能键返回 false。
func functionKeyName(code int) (string, bool) {
	switch {
	case code >= hidF1 && code < hidF1+12:
		return "f" + strconv.Itoa(code-hidF1+1), true
	case code >= hidF13 && code < hidF13+12:
		return "f" + strconv.Itoa(code-hidF13+13), true
	}
	return "", false
}

// isFunctionKey 判断配置里的 key 是不是 "f1"…"f24"。
func isFunctionKey(k string) bool {
	if len(k) < 2 || k[0] != 'f' {
		return false
	}
	n, err := strconv.Atoi(k[1:])
	return err == nil && n >= 1 && n <= 24
}

// runKey 按下了字符 text：有对应的启动项就启动它（带子项的则展开子菜单）。返回 true 表示已处理。
// 搜索框打开或正在搜索时不触发，字符要留给搜索输入。
func (a *launcher) runKey(text string) bool {
	if a.searchOpen || a.searching() {
		return false
	}
	t, ok := a.keys[strings.ToLower(text)]
	if !ok {
		return false
	}
	if t.item.IsMenu() {
		a.tab, a.lastTab = t.cat, t.cat // lastTab 同步，否则会被当作“切换分类”而清掉刚展开的子菜单
		a.openMenu, a.subSel = t.item, 0
		return true
	}
	a.launch(t.item)
	return true
}

// openDir 打开条目所在的目录并收回启动器；没有目录可打开（如 UWP 应用）时什么也不做。
func (a *launcher) openDir(it *Item) {
	if !canOpenDir(it) {
		return
	}
	go func() { _ = openItemDir(it) }()
	a.hide()
}

// click 处理鼠标左键对条目的点击：按住 Alt 点击打开所在目录（同 Alt+Enter），否则启动。
func (a *launcher) click(c *ui.Context, it *Item) {
	if c.Modifiers()&ui.Alt != 0 {
		a.openDir(it)
		return
	}
	a.launch(it)
}
