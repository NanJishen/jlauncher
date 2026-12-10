package main

import (
	"github.com/egoist/mygo/ui"
)

// 搜索框里的放大镜（stroke 用 currentColor，随文字颜色着色）。
var iconSearch = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg>`))

// 尺寸（单位：DIP）。
const (
	// 应用磁贴是正方形。磁贴内容（图标 32 + 间距 6 + 文字约 16）垂直居中，
	// 上、下各留 tileTop，所以窗口边缘到第一行图标、最后一行文字到窗口边缘的距离相等。
	btnW, btnH = 84, 84
	// tileTop 磁贴内，图标上方的空白（= 文字下方的空白）。
	tileTop = (btnH - (32 + 6 + 16)) / 2
	// btnMargin 磁贴的外边距；rowHeight 网格一行的高度。
	btnMargin = 2
	rowHeight = btnH + 2*btnMargin

	// resultH 搜索结果一行的高度；resultGap 行间距。
	resultH   = 44
	resultGap = 4

	// pad 窗口四周的基础内边距。padExtraV 是上、下内边距在 pad 之外额外增加的像素
	// （用垫高元素实现，不依赖内边距参数的顺序）；padV 是上、下的有效内边距，用于窗口高度和浮层定位。
	pad       = 10
	padExtraV = 10
	padV      = pad + padExtraV

	// tabBarH 分类栏 / 搜索框的高度；barGap 分类栏与内容之间的间距。
	tabBarH = 34
	barGap  = 10

	// floatSearchGap 分类栏隐藏、搜索框浮在内容区顶部时，搜索框与下方搜索结果之间的间距。
	floatSearchGap = 8

	// tabPadH 分类标签的横向内边距；tabLead 是分类栏左侧要补的空白，
	// 让第一个分类图标的左边缘与第一列启动项的图标（在 btnW 宽的磁贴里居中、32 宽）的左边缘对齐。
	tabPadH = 14
	tabLead = btnMargin + (btnW-32)/2 - tabPadH

	// menuPad 子菜单卡片的内边距。
	menuPad = 8
)

// windowBgRef 是 colWindow 对应的 Windows COLORREF（0x00BBGGRR）。
// 去不掉系统给窗口画的边框时，把边框色设成它，边框就和背景融为一体了（见 window_windows.go）。
const windowBgRef = 15<<16 | 13<<8 | 13

// 深色配色：纯色底；悬停和聚焦只改文字色或叠一层很淡的白（不用窗口透明，保持低占用）。
var (
	// 底色
	colWindow = ui.RGB(13, 13, 15)
	colField  = ui.RGB(27, 27, 31)

	// 文字
	colText   = ui.RGB(236, 236, 240)
	colMuted  = ui.RGB(142, 142, 152)
	colOrange = ui.RGB(255, 152, 0)

	// 图标占位（取不到图标时显示名称首字母）
	colGlyphBG   = ui.RGBA(255, 255, 255, 0.08)
	colGlyphText = ui.RGB(199, 210, 254)

	// colFocus 键盘聚焦的启动项 / 搜索结果的底色，很淡。
	colFocus = ui.RGBA(255, 255, 255, 0.05)

	// colScrim 子菜单展开时盖在界面上的遮罩，让背景变暗。
	colScrim = ui.RGBA(0, 0, 0, 0.8)
)

// tabIconColor 分类图标的颜色：绘制前由标签设置，与标签文字同色。
var tabIconColor = colMuted

// 右键菜单（及其“移动”“新建”子菜单）的配色：与启动器同一色系，比窗口底色略亮一点，靠细边框和阴影从背景里分出来；
// 悬停 / 高亮项与启动项一致：淡淡的底色 + 橙色文字。
var (
	colMenu       = ui.RGB(22, 22, 26)
	colMenuBorder = ui.RGB(46, 46, 52)
	colMenuHover  = ui.RGB(38, 38, 44)
)

// launcherTheme 是整个窗口用的主题：界面各处的颜色都是显式指定的，
// 主题只影响框架自己画的东西，主要就是右键菜单。
var launcherTheme = func() *ui.Theme {
	t := ui.DarkTheme()
	t.Background = colMenu // 菜单面板的底色（根背景在 view 里另外设为 colWindow）
	t.Surface = colField
	t.SurfaceHover = colMenuHover
	t.SurfacePressed = colMenuHover
	t.Border = colMenuBorder
	t.Text = colText
	t.TextMuted = colMuted
	t.Accent = colMenuHover // 菜单里高亮的行
	t.AccentHover = colMenuHover
	t.AccentPressed = colMenuHover
	t.AccentText = colOrange
	return t
}()
