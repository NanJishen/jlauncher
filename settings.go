package main

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// settingRow 是设置面板里的一行：开关，或点击后用输入浮层修改的文字 / 数字。
type settingRow struct {
	label   string
	restart bool // 重启后才生效

	toggle bool
	on     func() bool
	setOn  func(bool)

	value func() string // 当前值（显示在右边）
	edit  func()        // 点击后打开输入浮层

	second *settingRow // 同一行右边再放一项（单独点击）；目前只有“双击桌面呼出”
}

// colSwitchOff 是关闭状态的开关底色。
var colSwitchOff = ui.RGB(58, 58, 66)

func ptr[T any](v T) *T { return &v }

func boolJSON(v bool) []byte { return []byte(strconv.FormatBool(v)) }

// openSettings 托盘菜单“配置”：呼出启动器并打开设置面板。
func (a *launcher) openSettings() {
	a.panel.Update(func() {
		if !a.shown.Load() {
			a.show()
		}
		a.settingsOpen = true
	})
}

// saveSetting 把设置写回配置文件 window 对象里的字段。
func (a *launcher) saveSetting(fields ...winField) {
	a.save(func() error { return saveWindow(a.cfgPath, fields) }, "保存设置失败")
}

// settingRows 列出设置面板里的所有项目。改动后立即写回 config.json；
// 标了“重启生效”的项目要等下次启动才起作用（它们在启动时就装好了钩子 / 缓存 / 托盘）。
func (a *launcher) settingRows() []settingRow {
	w := &a.cfg.Window

	toggle := func(label, key string, restart bool, get func() bool, apply func(bool)) settingRow {
		return settingRow{label: label, restart: restart, toggle: true, on: get, setOn: func(v bool) {
			apply(v)
			a.saveSetting(winField{Key: key, Raw: boolJSON(v)})
		}}
	}
	// 托盘图标：文件路径，可以“浏览”，留空恢复默认
	trayIcon := settingRow{label: "托盘图标", restart: true,
		value: func() string {
			if w.TrayIcon != "" {
				return w.TrayIcon
			}
			return "默认"
		},
		edit: func() {
			a.openPrompt(&promptState{
				title: "托盘图标", hint: "图标文件（.ico / .png），留空用默认图标", value: w.TrayIcon,
				browse: func(set func(string)) {
					go func() {
						paths, err := a.dialogOpen(mygo.OpenDialogOptions{
							Title: "选择托盘图标",
							Filters: []mygo.FileFilter{
								{Name: "图标和图片", Extensions: []string{"ico", "png"}},
								{Name: "所有文件", Extensions: []string{"*"}},
							},
						})
						if err != nil || len(paths) == 0 {
							return
						}
						a.panel.Update(func() { set(filepath.ToSlash(paths[0])) })
					}()
				},
				onOK: func(v string) {
					v = filepath.ToSlash(strings.Trim(strings.TrimSpace(v), `"`))
					w.TrayIcon = fixUNC(expandEnv(v))
					a.saveSetting(winField{Key: "trayIcon", Raw: jsonString(v), Del: v == ""})
				},
			})
		}}

	doubleClick := toggle("双击桌面呼出", "desktopDoubleClick", true,
		w.DesktopDoubleClickOn,
		func(v bool) { w.DesktopDoubleClick = ptr(v) })

	return []settingRow{
		{label: "呼出快捷键", second: &doubleClick,
			value: func() string { return w.Hotkey },
			edit: func() {
				a.openPrompt(&promptState{
					title: "呼出快捷键", hint: "如 Alt+F12、Ctrl+Shift+Space，立即生效",
					value: w.Hotkey, validate: nonEmpty("快捷键"), tryOK: a.applyHotkey,
				})
			}},
		{label: "行数×列数",
			value: func() string { return strconv.Itoa(w.Rows) + "×" + strconv.Itoa(w.Columns) },
			edit: func() {
				a.openPrompt(&promptState{
					title: "行数×列数", hint: "如 4×7：行数 1～10（条目更多时会自动增高），列数 1～12",
					value:    strconv.Itoa(w.Rows) + "×" + strconv.Itoa(w.Columns),
					validate: func(v string) string {
						if _, _, ok := parseGridSize(v); !ok {
							return "格式如 4×7（行数 1～10，列数 1～12）"
						}
						return ""
					},
					onOK: func(v string) {
						rows, cols, _ := parseGridSize(v)
						w.Rows, w.Columns, a.gridSel = rows, cols, -1
						a.relayout()
						a.saveSetting(
							winField{Key: "rows", Raw: []byte(strconv.Itoa(rows))},
							winField{Key: "columns", Raw: []byte(strconv.Itoa(cols))})
					},
				})
			}},
		toggle("显示分类栏", "showCategories", false,
			w.ShowCategoriesOn,
			func(v bool) { w.ShowCategories = ptr(v); a.showCats = v; a.relayout() }),
		toggle("独立进程启动", "independentLaunch", false,
			w.IndependentLaunchOn,
			func(v bool) { w.IndependentLaunch = ptr(v); independentLaunch = v }),
		toggle("图标缓存", "iconCache", true,
			w.IconCacheOn,
			func(v bool) { w.IconCache = ptr(v) }),
		trayIcon,
	}
}

// parseGridSize 解析“行数×列数”（如 4×7；× 也可以写成 x、X、*、逗号或空格）。
// 行数 1～10，列数 1～12。
func parseGridSize(v string) (rows, cols int, ok bool) {
	parts := strings.FieldsFunc(v, func(r rune) bool {
		return r == '×' || r == 'x' || r == 'X' || r == '*' || r == ',' || r == '，' || r == ' '
	})
	if len(parts) != 2 {
		return 0, 0, false
	}
	rows, err1 := strconv.Atoi(parts[0])
	cols, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || rows < 1 || rows > 10 || cols < 1 || cols > 12 {
		return 0, 0, false
	}
	return rows, cols, true
}

// applyHotkey 换全局热键：先注册新的，失败就恢复旧的并返回错误提示。
func (a *launcher) applyHotkey(spec string) string {
	spec = strings.TrimSpace(spec)
	old := a.cfg.Window.Hotkey
	if spec == old {
		return ""
	}
	mygo.GlobalShortcut.Unregister(old)
	if err := mygo.GlobalShortcut.Register(spec, a.toggle); err != nil {
		_ = mygo.GlobalShortcut.Register(old, a.toggle)
		return "无法注册这个热键（格式不对，或被其他软件占用）"
	}
	a.cfg.Window.Hotkey = spec
	a.saveSetting(winField{Key: "hotkey", Raw: jsonString(spec)})
	return ""
}

// settingsOverlay 把设置面板画在最上层：遮罩（点它关闭）+ 居中的卡片，卡片里的列表可以滚动。
func (a *launcher) settingsOverlay(c *ui.Context) {
	scrim := ui.Box(c).Absolute().Top(0).Left(0).Width(float32(a.winW)).Height(float32(a.winH)).
		Radius(14).Background(colScrim)
	if scrim.Clicked() {
		a.settingsOpen = false
		return
	}

	const edge = 10
	cardW := min(a.winW-2*edge, 440)
	cardH := min(a.winH-2*edge, 420)
	x, y := (a.winW-cardW)/2, (a.winH-cardH)/2

	card := ui.Column(c).Absolute().Top(float32(y)).Left(float32(x)).Width(float32(cardW)).Height(float32(cardH)).
		Padding(16).Gap(8).Radius(14).Background(colWindow).Border(1, colMenuBorder).
		Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.45))
	_ = card.Clicked() // 卡片接收指针：点卡片空白处不会算作点了遮罩
	card.Children(func() {
		ui.Text(c, "设置").FontSize(14).Bold().TextColor(colText)

		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			// 右边留出滚动条的位置，不然滚动条会盖住开关
			ui.Column(c).Gap(2).Padding(0, 14, 0, 0).Children(func() {
				for _, row := range a.settingRows() {
					a.settingRowView(c, row)
				}
			})
		})

		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			if a.promptButton(c, "打开配置文件", false) {
				a.openConfig()
			}
			ui.Box(c).Grow(1)
			if a.promptButton(c, "重启", false) {
				mygo.App.Relaunch()
			}
			if a.promptButton(c, "关闭", true) {
				a.settingsOpen = false
			}
		})
	})
}

// settingRowView 画一行设置；row.second 不为空时，右边再放一项，两项各自可点击。
func (a *launcher) settingRowView(c *ui.Context, row settingRow) {
	ui.Row(c).Height(34).AlignItems(ui.Center).Gap(4).Children(func() {
		a.settingCell(c, row, true)
		if row.second != nil {
			a.settingCell(c, *row.second, false)
		}
	})
}

// settingCell 画一项设置：左边名称，右边开关或当前值；整项可点击。grow 为 true 时占满剩余宽度。
func (a *launcher) settingCell(c *ui.Context, row settingRow, grow bool) {
	r := ui.Row(c).Height(34).AlignItems(ui.Center).Gap(8).Padding(0, 8).Radius(8)
	if grow {
		r.Grow(1)
	}
	hov := r.Hovered()
	if hov {
		r.Background(colFocus)
	}
	r.Children(func() {
		ui.Text(c, row.label).FontSize(13).TextColor(colText)
		if row.restart {
			ui.Text(c, "重启生效").FontSize(11).TextColor(colMuted)
		}
		if grow {
			ui.Box(c).Grow(1)
		}

		if row.toggle {
			on := row.on()
			track := ui.Row(c).Size(36, 20).Padding(2).AlignItems(ui.Center).Radius(10)
			if on {
				track.Background(colOrange)
			} else {
				track.Background(colSwitchOff)
			}
			track.Children(func() {
				if on {
					ui.Box(c).Grow(1)
				}
				ui.Box(c).Size(16, 16).Radius(8).Background(colText)
				if !on {
					ui.Box(c).Grow(1)
				}
			})
			return
		}
		col := colMuted
		if hov {
			col = colOrange
		}
		ui.Text(c, row.value()).FontSize(13).MaxWidth(240).SingleLine().TextColor(col)
		ui.Text(c, "›").FontSize(14).TextColor(col)
	})

	if r.Clicked() {
		switch {
		case row.toggle:
			v := !row.on()
			a.panel.Update(func() { row.setOn(v) }) // 开关会改布局 / 写文件，放到构建之外做
		case row.edit != nil:
			row.edit()
		}
	}
}
