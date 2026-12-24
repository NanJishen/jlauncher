package main

import "github.com/egoist/mygo/ui"

// headerH 分类栏占用的高度（含它与内容之间的间距）；分类栏隐藏时为 0。
func (a *launcher) headerH() int {
	if a.showCats {
		return tabBarH + barGap
	}
	return 0
}

// floatSearchInset 分类栏隐藏时，搜索框没有地方放，改为浮在内容区顶部；
// 此时搜索结果列表要往下让出这一块（搜索框高度 + 间距）。分类栏显示时为 0。
func (a *launcher) floatSearchInset() int {
	if a.showCats {
		return 0
	}
	return tabBarH + floatSearchGap
}

// layout 计算内容区高度、搜索结果最多显示几条和窗口大小，返回窗口的宽和高。
func (a *launcher) layout() (int, int) {
	cols := a.cfg.Window.Columns
	rows := gridRows(a.cfg.Categories, cols, a.cfg.Window.Rows)

	a.contentH = rows * rowHeight
	a.maxResults = max(1, (a.contentH-a.floatSearchInset())/(resultH+resultGap)) // 搜索结果显示在内容区，替换网格；至少 1 条

	// 宽：列数 × 单元宽 + 左右内边距 pad；高：上下内边距 padV + （分类栏 + 间距）+ 内容。
	w := cols*(btnW+2*btnMargin) + 2*pad
	h := 2*padV + a.headerH() + a.contentH
	a.winW, a.winH = w, h
	return w, h
}

// gridRows 返回窗口内容区的行数。配置 rows 是最少行数；如果任一分类项目更多，
// 则自动扩展到能容纳最多项目的行数，避免内容被裁切。
func gridRows(categories []*Category, cols, minRows int) int {
	if cols < 1 {
		cols = 1
	}
	if minRows < 1 {
		minRows = 1
	}
	rows := minRows
	for _, c := range categories {
		if c == nil {
			continue
		}
		r := (len(c.Items) + cols - 1) / cols
		if r > rows {
			rows = r
		}
	}
	return rows
}

// ---------------------------------------------------------------
// 视图
// ---------------------------------------------------------------

// view 构建整个界面：键盘焦点元素、分类栏、网格（或搜索结果）、浮动搜索框和子菜单浮层。
func (a *launcher) view(c *ui.Context) {
	// 用与启动器同色系的主题（右键菜单画在窗口里，见 itemButton）。
	// 主题必须先于 Root().Background 设置：SetTheme 会重设根背景。
	c.SetTheme(launcherTheme)
	c.Root().Background(colWindow)

	// 切换分类（点标签或滚轮）：回到初始的浏览状态（清空搜索、选择，收起子菜单）
	if a.tab != a.lastTab {
		a.lastTab = a.tab
		a.resetSearch()
	}
	searching := a.searching()

	// 窗口级快捷键。键盘焦点平时在 catcher 上，回车、方向键由它的输入处理直接处理；
	// 焦点不在那里时（例如刚拖动过窗口）靠下面的窗口级快捷键兜底。两条路径不会同时触发。
	if c.Shortcut(ui.Alt, ui.KeyEnter) { // Alt+Enter：打开所在目录（activate 内部会对重复触发去重）
		a.activate(true)
	}
	if !c.FocusTakesText() && !a.settingsOpen { // 设置面板打开时不响应这些快捷键
		if c.Shortcut(ui.Ctrl, ui.KeyF) { // Ctrl+F：显示搜索框并聚焦（平时搜索框是隐藏的）
			a.openSearch()
		}
		if a.searchOpen && c.Shortcut(0, ui.KeyEscape) { // 搜索框已显示但没有焦点：Esc 先收起它
			a.searchOpen = false
			a.query, a.results, a.sel = "", nil, 0
			a.session++
		}
		// Tab / Shift+Tab 切换分类。注册成窗口快捷键后，框架就不会再用 Tab 移动焦点；
		// 搜索框有焦点时（FocusTakesText）不进这里，由 searchKey 处理。
		if c.Shortcut(0, ui.KeyTab) {
			a.cycleTab(false)
		}
		if c.Shortcut(ui.Shift, ui.KeyTab) {
			a.cycleTab(true)
		}
		for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown, ui.KeyLeft, ui.KeyRight, ui.KeyEnter} {
			if c.Shortcut(0, key) {
				a.navKey(key)
			}
		}
	}

	root := ui.Column(c).Fill().Padding(pad).Gap(0).Radius(14).TextColor(colText).DragWindow().HandleInput(a.wheel)
	if root.Clicked() && a.openMenu != nil { // 点在窗口空白处：收起子菜单（点到图标、标签等不会走到这里）
		a.openMenu, a.subSel = nil, -1
	}
	root.Children(func() {
		// 键盘焦点放在一个看不见的小元素上（透明、1×1、不占布局），键入的字符和回车、方向键由它处理。
		// 不让整个窗口的根元素聚焦：可聚焦元素用键盘操作时框架会给它画焦点环，
		// 画在整个窗口上就会和圆角对不上，四个角露出空白。
		// 搜索框打开时焦点交给搜索框；窗口没有显示时不请求焦点（避免隐藏状态下框架还在等焦点、反复重绘）。
		catcher := ui.Box(c).Size(1, 1).Absolute().Top(0).Left(0).Opacity(0).
			Focusable().TabStop(false).HandleInput(a.rootInput)
		if a.shown.Load() && !a.searchOpen && a.prompt == nil { // 输入浮层打开时焦点在它的输入框里
			catcher.Focus()
		}

		// 间距全部用显式的垫高元素（root 的 Gap 为 0）：顶部 / 底部各 padExtraV，分类栏与内容之间 barGap
		ui.Box(c).Height(padExtraV)
		if a.showCats {
			a.header(c)
			ui.Box(c).Height(barGap)
		}

		content := ui.Column(c).Height(float32(a.contentH))
		content.Children(func() {
			if searching {
				if !a.showCats && a.searchOpen {
					ui.Box(c).Height(float32(a.floatSearchInset())) // 让出浮动搜索框的位置
				}
				a.resultList(c)
				return
			}
			items := a.cfg.Categories[a.tab].Items
			if len(items) == 0 { // 空分类：提示，并可以在空白处右键新建
				empty := ui.Column(c).Height(float32(a.contentH)).Center().Gap(4)
				empty.PopoverMenu(func(m *ui.Menu) {
					a.newMenu(m, a.tab, slot{cols: a.cfg.Window.Columns}, nil)
				}, ctxMenuOpts)
				empty.Children(func() {
					ui.Text(c, "这个分类还是空的").FontSize(13).TextColor(colMuted)
					ui.Text(c, "右键这里新建程序、目录或菜单").FontSize(12).TextColor(colMuted)
				})
				return
			}
			// 网格按 session 做 key：每次隐藏 / 切换分类 session 都会变，条目的身份随之更新，
			// 开着的右键菜单（它属于旧的条目）就会关掉，不会在下次呼出时还停在界面上。
			ui.Grid(c.Key(a.session)).Columns(a.cfg.Window.Columns).HandleInput(a.wheel).Children(func() {
				for i, it := range items {
					a.itemButton(c, it, i == a.gridSel, slot{list: items, idx: i, cols: a.cfg.Window.Columns})
				}
			})
		})

		ui.Box(c).Height(padExtraV) // 底部垫高

		if !a.showCats && a.searchOpen {
			a.searchField(c) // 分类栏隐藏：搜索框浮在内容区顶部
		}

		if a.openMenu != nil && !searching {
			a.submenuOverlay(c) // 画在最后，盖在网格上面
		}
		if a.settingsOpen {
			a.settingsOverlay(c) // 设置面板
		}
		if a.prompt != nil {
			a.promptOverlay(c) // 输入浮层盖在最上面（设置面板里改文字 / 数字也用它）
		}
	})
}

// submenuOverlay 把子菜单画成窗口内部的浮层（绝对定位）。
// 不用 Popover：超出窗口的 Popover 会变成独立的浮出窗口并抢走主窗口焦点，
// 使“点击其他地方自动收回”和键盘操作都不可靠。这里把卡片限制在窗口内，永远不会越界。
func (a *launcher) submenuOverlay(c *ui.Context) {
	it := a.openMenu
	items := a.cfg.Categories[a.tab].Items
	idx := -1
	for i, x := range items {
		if x == it {
			idx = i
			break
		}
	}
	if idx < 0 {
		a.openMenu, a.subSel = nil, -1
		return
	}

	tileW, tileH := btnW+2*btnMargin, btnH+2*btnMargin
	cols := a.cfg.Window.Columns
	mc := menuCols(it)
	rows := max(1, (len(it.Items)+mc-1)/mc) // 空菜单也占一行，用来显示提示
	cardW := mc*tileW + 2*menuPad
	cardH := rows*tileH + 2*menuPad

	const edge = 6 // 卡片与窗口边缘的最小距离
	gridTop := padV + a.headerH()
	// 水平、垂直：都以主条目图标（磁贴）的中心点为中心弹出。
	x := pad + (idx%cols)*tileW + (tileW-cardW)/2
	y := gridTop + (idx/cols)*tileH + (tileH-cardH)/2
	// 最后统一限制在窗口内，不超出启动器的外框。
	if x+cardW > a.winW-edge {
		x = a.winW - edge - cardW
	}
	if x < edge {
		x = edge
	}
	if y+cardH > a.winH-edge {
		y = a.winH - edge - cardH
	}
	if y < edge {
		y = edge
	}

	// 背景变暗：整个窗口盖一层半透明的黑色。遮罩不接收指针（没有查询 Hovered / Clicked），
	// 点击会穿过它落到下面的磁贴或空白处，所以点另一个带子项的图标仍然直接切换，点空白处仍然收起子菜单。
	ui.Box(c).Absolute().Top(0).Left(0).Width(float32(a.winW)).Height(float32(a.winH)).
		Radius(14).Background(colScrim)

	// 子菜单卡片的底色与窗口一致，靠遮罩和阴影从背景里突出出来。
	card := ui.Column(c).Absolute().Top(float32(y)).Left(float32(x)).Padding(menuPad).Radius(14).
		Background(colWindow).
		Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.45))
	_ = card.Clicked() // 让卡片接收指针：点卡片空白处不算“点了窗口空白处”
	card.Children(func() {
		if len(it.Items) == 0 {
			empty := ui.Column(c).Size(float32(tileW), float32(tileH)).Center().Gap(2)
			empty.PopoverMenu(func(m *ui.Menu) { // 空菜单：在这里右键新建子项
				a.newMenu(m, a.tab, slot{cols: mc, menu: it}, nil)
			}, ctxMenuOpts)
			empty.Children(func() {
				ui.Text(c, "空菜单").FontSize(12).TextColor(colMuted)
				ui.Text(c, "右键新建").FontSize(11).TextColor(colMuted)
			})
			return
		}
		ui.Grid(c).Columns(mc).Children(func() {
			for i, sub := range it.Items {
				a.itemButton(c, sub, i == a.subSel, slot{list: it.Items, idx: i, cols: mc, menu: it})
			}
		})
	})
}

// header 是分类栏：分类标签 + （按 Ctrl+F 才出现的）搜索框。
func (a *launcher) header(c *ui.Context) {
	ui.Row(c).Height(tabBarH).AlignItems(ui.Center).Gap(6).Padding(0, 0, 0, tabLead).Children(func() {
		tabs := ui.TabsBase(c.Key("tabs"), &a.tab, len(a.cfg.Categories))
		tabs.List.Gap(6).AlignItems(ui.Center).Children(func() {
			for i, cat := range a.cfg.Categories {
				draw := a.catIcons[cat]
				t := tabs.Tab(i).Radius(16)
				t.PopoverMenu(func(m *ui.Menu) { a.catMenu(m, i) }, ctxMenuOpts) // 右键分类标签
				if draw != nil {
					t.Padding(8, tabPadH) // 图标标签：18px 图标，高度与文字标签接近
				} else {
					t.Padding(6, tabPadH)
				}

				col := colMuted
				switch {
				case i == a.tab && !a.searching():
					col = colOrange // 当前分类：不用背景，只把图标线条 / 文字变成橙色（与悬停启动项一致）
				case i == a.tab: // 搜索中：不高亮当前分类
				case t.Hovered():
					col = colText // 悬停：同样只改颜色，不加背景
				}
				t.TextColor(col)

				t.Children(func() {
					if draw != nil {
						tabIconColor = col
						draw(c)
						return
					}
					ui.Text(c, cat.Name).FontSize(13)
				})
			}
		})

		if a.searchOpen {
			a.searchField(c)
		}
	})
}

// searchField 是搜索框（按 Ctrl+F 才出现）。分类栏显示时它在分类标签右边；
// 分类栏隐藏时没有地方放，改为浮在内容区顶部，带阴影盖住网格最上面一部分。
func (a *launcher) searchField(c *ui.Context) {
	row := ui.Row(c).Height(tabBarH).AlignItems(ui.Center).Gap(8).Padding(0, 12).Radius(17).
		Background(colField)
	if a.showCats {
		row.Grow(1) // 在分类栏里：占满标签右边的空间
	} else { // 分类栏隐藏：浮在内容区顶部，带阴影盖住网格
		row.Absolute().Top(padV).Left(pad).Width(float32(a.winW-2*pad)).
			Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, 0.5))
	}
	row.Children(func() {
		ui.Icon(c, iconSearch).Size(16, 16).TextColor(colMuted)

		in := ui.TextInputBase(c.Key(a.session), &a.query).Placeholder("搜索…").OnTextKey(a.searchKey)
		in.Grow(1).TextColor(colText).PlaceholderColor(colMuted)
		if a.focusSearch { // 只有按 Ctrl+F 的那一帧才聚焦，其余时候不抢焦点
			in.AutoFocus()
			a.focusSearch = false
		}
		if in.Changed() {
			a.updateResults()
		}
	})
}

func (a *launcher) resultList(c *ui.Context) {
	if len(a.results) == 0 {
		ui.Column(c).Height(float32(a.contentH)).Center().Children(func() {
			ui.Text(c, "没有找到匹配的项目").FontSize(13).TextColor(colMuted)
		})
		return
	}
	if a.sel >= len(a.results) {
		a.sel = len(a.results) - 1
	}
	ui.Column(c).Gap(resultGap).Children(func() {
		for i, it := range a.results {
			r := ui.Row(c).Height(resultH).AlignItems(ui.Center).Gap(12).Padding(0, 12).Radius(10)
			hov := r.Hovered()
			if i == a.sel { // 键盘选中项：淡淡的底色（与网格里聚焦的启动项一致），方便 ↑↓ 操作时看到位置
				r.Background(colFocus)
			}
			r.Children(func() {
				a.iconView(c, it)
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					name := colText
					if hov || i == a.sel {
						name = colOrange // 悬停 / 键盘选中：文字变橙色
					}
					ui.Text(c, it.Name).FontSize(13).SingleLine().TextColor(name)
					ui.Text(c, it.Path).FontSize(11).SingleLine().TextColor(colMuted)
				})
			})
			if r.Clicked() {
				a.click(c, it)
			}
		}
	})
}

// itemButton：网格里的应用磁贴；有子项的变成子菜单按钮。
func (a *launcher) itemButton(c *ui.Context, it *Item, selected bool, s slot) {
	b := ui.Column(c).Size(btnW, btnH).Margin(btnMargin).AlignItems(ui.Center).Gap(6).Radius(12)
	hov := b.Hovered() // 悬停只改变文字颜色：无高亮背景，也没有路径提示
	if selected {      // 键盘聚焦的项：淡淡的底色 + 橙色文字
		b.Background(colFocus)
	}

	b.PopoverMenu(func(m *ui.Menu) {
		if !it.IsMenu() {
			if m.Item("启动").Chosen() {
				a.launch(it)
			}
		}
		if m.Item("定位").Disabled(!canOpenDir(it)).Chosen() {
			a.openDir(it) // 同 Alt+点击：打开目录并收回启动器
		}
		a.newMenu(m, a.tab, s, it) // 新建：程序 / 目录 / 菜单 / 分类，添加到该条目右侧；写回 config.json
		// 移动：往上 / 下 / 左 / 右移动条目（与邻居交换位置），到头的方向置灰；顺序会写回 config.json
		m.Submenu("移动", func(sm *ui.Menu) {
			for _, d := range moveDirs {
				if sm.Item(d.label).Disabled(moveTarget(s.idx, len(s.list), s.cols, d.key) < 0).Chosen() {
					a.queueMove(s, it, d.key)
				}
			}
		})
		a.configMenu(m, s, it) // 配置：重命名 / 改图标 / 设参数 / 快捷键，写回 config.json
		if m.Item("删除").Chosen() {
			a.queueDelete(s, it) // 确认后删除该条目，并写回 config.json
		}
	}, ctxMenuOpts)

	b.Children(func() {
		ui.Box(c).Height(tileTop - 6) // 顶部空白：加上 Gap(6)，图标上方正好是 tileTop
		a.iconView(c, it)
		color := colMuted
		if hov || selected { // 悬停或键盘选中：只改文字色
			color = colOrange
		}
		ui.Text(c, it.Name).FontSize(12).MaxWidth(btnW - 8).SingleLine().TextColor(color)
	})

	if it.IsMenu() {
		if b.Clicked() {
			switch {
			case c.Modifiers()&ui.Alt != 0 && canOpenDir(it): // Alt+点击：打开它自己的目录（菜单项配了 path 时）
				a.openDir(it)
			case a.openMenu == it: // 再点同一个图标收起
				a.openMenu, a.subSel = nil, -1
			default: // 点另一个带子项的图标直接切换
				a.openMenu, a.subSel = it, -1
			}
		}
		return
	}

	if b.Clicked() {
		a.click(c, it)
	}
}

// ctxMenuOpts 是右键菜单的外观：面板与启动器同色系、收窄最小宽度，行内边距收紧。
var ctxMenuOpts = ui.PopoverMenuOptions{
	// 菜单的最小宽度默认很宽（主题间距的 45 倍），条目名只有两三个字时右边空出一大块：收窄。
	Panel: func(p ui.Element) {
		p.MinWidth(0).Padding(4).Radius(10).Background(colMenu).Border(1, colMenuBorder).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.5))
	},
	Item: func(row ui.Element) { row.Padding(6, 10).Radius(6) },
}
