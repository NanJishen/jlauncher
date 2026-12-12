package main

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// ---------------------------------------------------------------
// 定位条目所在的列表
// ---------------------------------------------------------------

// locate 找到分类 cat 里（menu 不为 nil 时是它的这个子菜单里）的列表；
// it 不为 nil 时同时返回它在列表里的序号（找不到返回 ok=false），为 nil 时 at 是 -1。
// menuIdx 是子菜单条目在分类里的序号（不在子菜单里为 -1）。
func (a *launcher) locate(cat int, menu, it *Item) (owner *[]*Item, at, menuIdx int, ok bool) {
	if cat < 0 || cat >= len(a.cfg.Categories) {
		return nil, -1, -1, false
	}
	c := a.cfg.Categories[cat]
	owner, menuIdx = &c.Items, -1
	if menu != nil {
		for i, x := range c.Items {
			if x == menu {
				menuIdx = i
			}
		}
		if menuIdx < 0 {
			return nil, -1, -1, false
		}
		owner = &menu.Items
	}
	at = -1
	if it != nil {
		for i, x := range *owner {
			if x == it {
				at = i
			}
		}
		if at < 0 {
			return nil, -1, -1, false
		}
	}
	return owner, at, menuIdx, true
}

// save 把写回配置的动作放进后台队列；失败时弹窗提示。
func (a *launcher) save(run func() error, what string) {
	enqueueSave(saveJob{run: run, onErr: func(err error) {
		mygo.Dialog.Error("极限启动器", what+"：\n"+err.Error()) // 在后台 goroutine 里，对话框阻塞没关系
	}})
}

// relayout 重新计算布局；窗口大小变了就调整窗口。
func (a *launcher) relayout() {
	w, h := a.layout()
	if cw, ch := a.panel.Size(); cw != w || ch != h {
		a.panel.SetSize(w, h)
	}
}

// ---------------------------------------------------------------
// 新建：程序 / 目录 / 菜单 / 分类
// ---------------------------------------------------------------

// newMenu 往右键菜单里加“新建”子菜单：程序、目录、菜单、分类。
// 新条目放在 it 的右侧；it 为 nil 表示列表是空的（右键空分类 / 空菜单的空白处）。
// 子菜单里不能再建菜单（只支持一层）。
func (a *launcher) newMenu(m *ui.Menu, s slot, it *Item) {
	m.Submenu("新建", func(sm *ui.Menu) {
		if sm.Item("程序").Chosen() {
			a.queueNewItem(s, it, false)
		}
		if sm.Item("目录").Chosen() {
			a.queueNewItem(s, it, true)
		}
		if sm.Item("菜单").Disabled(s.menu != nil).Chosen() {
			a.promptNewMenu(s, it)
		}
		if sm.Item("分类").Chosen() {
			a.promptNewCategory()
		}
	})
}

// queueNewItem：弹出系统的选择对话框（dir 为 true 选目录，否则选程序 / 文件），
// 选好后把它作为新条目加在 it 的右侧。对话框会阻塞，所以放在后台 goroutine 里。
func (a *launcher) queueNewItem(s slot, it *Item, dir bool) {
	cat := a.tab // 选文件期间启动器可能已被收回，先记下所在的分类
	go func() {
		opts := mygo.OpenDialogOptions{Title: "选择要添加的程序"}
		if dir {
			opts = mygo.OpenDialogOptions{Title: "选择要添加的目录", Directory: true}
		} else {
			opts.Filters = []mygo.FileFilter{
				{Name: "程序和快捷方式", Extensions: []string{"exe", "lnk", "bat", "cmd", "ps1"}},
				{Name: "所有文件", Extensions: []string{"*"}},
			}
		}
		paths, err := mygo.Dialog.Open(opts)
		if err != nil || len(paths) == 0 {
			return
		}
		file := paths[0]
		name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		if name == "" || name == "." || name == string(filepath.Separator) {
			name = file
		}
		typ := "app"
		if dir {
			typ = "folder"
		}
		path := filepath.ToSlash(file)
		a.panel.Update(func() {
			a.insertAfter(cat, s.menu, it, &Item{Name: name, Path: path, Type: typ}, newItemJSON(name, path, typ))
		})
	}()
}

// promptNewMenu 输入菜单名称，建一个空的子菜单（之后右键它里面的空白处添加子项）。
func (a *launcher) promptNewMenu(s slot, it *Item) {
	cat := a.tab
	a.openPrompt(&promptState{
		title:    "新建菜单",
		hint:     "菜单名称。建好后点开它，在里面右键新建程序 / 目录",
		validate: nonEmpty("名称"),
		onOK: func(v string) {
			name := strings.TrimSpace(v)
			a.insertAfter(cat, s.menu, it, &Item{Name: name, Type: "menu"}, newMenuJSON(name))
		},
	})
}

// promptNewCategory 输入分类名称，在当前分类的右边新建一个空分类并切换过去。
func (a *launcher) promptNewCategory() {
	cat := a.tab
	a.openPrompt(&promptState{
		title:    "新建分类",
		hint:     "分类名称。建好后在它的空白处右键新建程序 / 目录",
		validate: nonEmpty("名称"),
		onOK: func(v string) {
			if cat >= len(a.cfg.Categories) {
				return
			}
			name := strings.TrimSpace(v)
			after := a.cfg.Categories[cat]
			cats := append([]*Category{}, a.cfg.Categories[:cat+1]...)
			cats = append(cats, &Category{Name: name})
			a.cfg.Categories = append(cats, a.cfg.Categories[cat+1:]...)
			a.tab = cat + 1
			a.buildKeyMap() // 分类序号变了
			rec := catInsertRec{After: cat, AfterName: after.Name, Raw: newCategoryJSON(name)}
			a.save(func() error { return saveInsertCategory(a.cfgPath, rec) }, "保存新分类失败")
		},
	})
}

// insertAfter 在分类 cat（menu 不为 nil 时是它的这个子菜单）里，把 item 插在 after 右侧；
// after 为 nil 表示列表是空的，放在最前面。raw 是它在配置文件里的 JSON。
func (a *launcher) insertAfter(cat int, menu, after, item *Item, raw json.RawMessage) {
	owner, at, menuIdx, ok := a.locate(cat, menu, after)
	if !ok {
		return
	}
	rec := insertRec{Cat: cat, Menu: menuIdx, After: at, Raw: raw}
	if after != nil {
		rec.AfterName = after.Name
	}

	items := append([]*Item{}, (*owner)[:at+1]...)
	items = append(items, item)
	*owner = append(items, (*owner)[at+1:]...)

	a.buildKeyMap()
	a.relayout() // 新条目让网格多出一行时，窗口随之增高
	a.save(func() error { return saveInsert(a.cfgPath, rec) }, "保存新条目失败")
}

// ---------------------------------------------------------------
// 配置：重命名 / 改图标 / 设参数 / 快捷键
// ---------------------------------------------------------------

// configMenu 往右键菜单里加“配置”子菜单。参数和快捷键只对程序 / 目录有意义，子菜单条目置灰。
func (a *launcher) configMenu(m *ui.Menu, s slot, it *Item) {
	m.Submenu("配置", func(sm *ui.Menu) {
		if sm.Item("重命名").Chosen() {
			a.promptRename(s, it)
		}
		if sm.Item("改图标").Chosen() {
			a.promptIcon(s, it)
		}
		if sm.Item("设参数").Disabled(it.IsMenu()).Chosen() {
			a.promptArgs(s, it)
		}
		if sm.Item("快捷键").Disabled(it.IsMenu()).Chosen() {
			a.promptKey2(s, it)
		}
	})
}

func (a *launcher) promptRename(s slot, it *Item) {
	cat := a.tab
	a.openPrompt(&promptState{
		title:    "重命名",
		value:    it.Name,
		validate: nonEmpty("名称"),
		onOK: func(v string) {
			name := strings.TrimSpace(v)
			a.applySet(cat, s.menu, it, []fieldSet{{Key: "name", Val: name}}, func() { it.Name = name })
		},
	})
}

func (a *launcher) promptArgs(s slot, it *Item) {
	cat := a.tab
	a.openPrompt(&promptState{
		title: "设置参数",
		hint:  "启动时附带的命令行参数，留空清除",
		value: it.Args,
		onOK: func(v string) {
			v = strings.TrimSpace(v)
			a.applySet(cat, s.menu, it, []fieldSet{{Key: "args", Val: v, Del: v == ""}}, func() { it.Args = v })
		},
	})
}

// promptKey2 设置程序内快捷键（启动器显示时按下它就启动该项）。
func (a *launcher) promptKey2(s slot, it *Item) {
	cat := a.tab
	a.openPrompt(&promptState{
		title: "设置快捷键",
		hint:  "单个字符（如 q）或功能键（如 f2），留空清除",
		value: it.Key,
		validate: func(v string) string {
			k := strings.ToLower(strings.TrimSpace(v))
			if k == "" {
				return ""
			}
			if !isFunctionKey(k) && utf8.RuneCountInString(k) != 1 {
				return "只能是单个字符或功能键（f1～f12）"
			}
			if t, taken := a.keys[k]; taken && t.item != it {
				return "已被“" + t.item.Name + "”使用"
			}
			return ""
		},
		onOK: func(v string) {
			k := strings.ToLower(strings.TrimSpace(v))
			a.applySet(cat, s.menu, it, []fieldSet{{Key: "key", Val: k, Del: k == ""}}, func() {
				it.Key = k
				a.buildKeyMap()
			})
		},
	})
}

func (a *launcher) promptIcon(s slot, it *Item) {
	cat := a.tab
	a.openPrompt(&promptState{
		title: "更改图标",
		hint:  "图标文件（.ico / .png / .exe 等），留空恢复自动图标",
		value: it.Icon,
		browse: func(set func(string)) {
			go func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
					Title: "选择图标文件",
					Filters: []mygo.FileFilter{
						{Name: "图标和图片", Extensions: []string{"ico", "png", "jpg", "jpeg", "bmp", "exe", "dll", "lnk"}},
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
			v = filepath.ToSlash(strings.Trim(strings.TrimSpace(v), `"`)) // 粘贴的路径常带引号
			// 内存里的值与读取配置时一样展开环境变量；文件里保留用户写的原样
			a.applySet(cat, s.menu, it, []fieldSet{{Key: "icon", Val: v, Del: v == ""}}, func() {
				it.Icon = fixUNC(expandEnv(v))
			})
		},
	})
}

// applySet 修改条目 it 的字段：mutate 改内存里的值，fields 在后台写回配置文件。
func (a *launcher) applySet(cat int, menu, it *Item, fields []fieldSet, mutate func()) {
	_, at, menuIdx, ok := a.locate(cat, menu, it)
	if !ok {
		return
	}
	rec := setRec{Cat: cat, Menu: menuIdx, Index: at, Name: it.Name, Fields: fields}
	mutate()
	a.save(func() error { return saveSet(a.cfgPath, rec) }, "保存修改失败")
}

// ---------------------------------------------------------------
// 删除
// ---------------------------------------------------------------

// queueDelete 由右键菜单“删除”调用：先弹窗确认（删除带子菜单的条目会连子项一起删），
// 确认后从列表和配置文件里去掉。对话框会阻塞，所以放在后台 goroutine 里。
func (a *launcher) queueDelete(s slot, it *Item) {
	cat := a.tab // 确认期间启动器可能已被收回，先记下所在的分类
	detail := ""
	if len(it.Items) > 0 {
		detail = "它包含的 " + strconv.Itoa(len(it.Items)) + " 个子项也会一起删除。"
	}
	go func() {
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Type:         mygo.MessageWarning,
			Title:        "极限启动器",
			Message:      "确定要删除“" + it.Name + "”吗？",
			Detail:       detail,
			Buttons:      []string{"删除", "取消"},
			CancelButton: 1,
		})
		if err != nil || res.Button != 0 {
			return
		}
		a.panel.Update(func() { a.deleteItem(cat, s.menu, it) })
	}()
}

// deleteItem 从分类 cat（menu 不为 nil 时是它的这个子菜单）里删掉条目 it，并在后台写回配置。
func (a *launcher) deleteItem(cat int, menu, it *Item) {
	owner, at, menuIdx, ok := a.locate(cat, menu, it)
	if !ok {
		return
	}
	*owner = append(append([]*Item{}, (*owner)[:at]...), (*owner)[at+1:]...)
	a.gridSel, a.subSel = -1, -1
	if menu != nil && !menu.IsMenu() {
		a.openMenu = nil // 子菜单删空了而且不是 type 为 menu 的空菜单：它已经变成普通条目
	}
	a.buildKeyMap()
	a.relayout()

	rec := deleteRec{Cat: cat, Menu: menuIdx, Index: at, Name: it.Name}
	a.save(func() error { return saveDelete(a.cfgPath, rec) }, "保存删除失败")
}
