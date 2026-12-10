package main

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// moveDir 是右键菜单“移动”子菜单里的一项：显示的文字和对应的方向键。
type moveDir struct {
	label string
	key   ui.Key
}

var moveDirs = []moveDir{
	{"上移", ui.KeyUp},
	{"下移", ui.KeyDown},
	{"左移", ui.KeyLeft},
	{"右移", ui.KeyRight},
}

// slot 描述一个条目在所属列表里的位置，右键菜单“移动”靠它移动条目。
type slot struct {
	list []*Item // 条目所在的列表（分类的条目，或子菜单的子项）；与配置共用底层数组
	idx  int     // 条目在列表里的序号
	cols int     // 列表按几列排布（决定上 / 下移动几格）
	menu *Item   // 列表属于哪个子菜单；nil 表示分类自己的条目
}

// moveTarget 返回序号 idx 的条目往 key 方向移动后的序号（与方向键移动选择的规则一致：
// 左 / 右按列表顺序，上 / 下按行，下一行不够长时落到最后一项）；不能移动返回 -1。
func moveTarget(idx, n, cols int, key ui.Key) int {
	if idx < 0 || idx >= n || cols < 1 {
		return -1
	}
	if to := stepGrid(idx, n, cols, key); to != idx {
		return to
	}
	return -1
}

// queueMove 在构建界面的过程中被菜单调用：不能当场改动正在遍历的列表，
// 所以交给 Update 在这一轮构建结束后再执行。
func (a *launcher) queueMove(s slot, it *Item, key ui.Key) {
	a.panel.Update(func() { a.applyMove(s, it, key) })
}

// applyMove 把条目与它所在方向的邻居交换位置，并在后台写回 config.json。
func (a *launcher) applyMove(s slot, it *Item, key ui.Key) {
	to := moveTarget(s.idx, len(s.list), s.cols, key)
	if to < 0 || s.list[s.idx] != it { // 位置已变（界面刷新过）：放弃
		return
	}
	rec := moveRec{Cat: a.tab, Menu: -1, From: s.idx, To: to, FromName: it.Name, ToName: s.list[to].Name}
	if s.menu != nil {
		for i, x := range a.cfg.Categories[a.tab].Items {
			if x == s.menu {
				rec.Menu = i
			}
		}
		if rec.Menu < 0 {
			return
		}
	}

	s.list[s.idx], s.list[to] = s.list[to], s.list[s.idx]
	// 键盘选中的正是被移动的条目：选中跟着它走
	if s.menu != nil {
		if a.subSel == s.idx {
			a.subSel = to
		}
	} else if a.gridSel == s.idx {
		a.gridSel = to
	}

	a.save(func() error { return saveMove(a.cfgPath, rec) }, "保存条目顺序失败")
}

// save 把写回配置的动作放进后台队列；失败时弹窗提示。
func (a *launcher) save(run func() error, what string) {
	enqueueSave(saveJob{run: run, onErr: func(err error) {
		mygo.Dialog.Error("极限启动器", what+"：\n"+err.Error()) // 在后台 goroutine 里，对话框阻塞没关系
	}})
}

// queueNewItem 由右键菜单“新建”的子选项调用：弹出系统的选择对话框（dir 为 true 选目录，否则选程序 / 文件），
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
		a.panel.Update(func() { a.insertItemAfter(cat, s.menu, it, paths[0], dir) })
	}()
}

// insertItemAfter 在分类 cat（menu 不为 nil 时是它的这个子菜单）里，把 file（dir 为 true 时是目录）作为新条目插在 after 右侧。
func (a *launcher) insertItemAfter(cat int, menu, after *Item, file string, dir bool) {
	if cat < 0 || cat >= len(a.cfg.Categories) {
		return
	}
	c := a.cfg.Categories[cat]
	owner := &c.Items
	menuIdx := -1
	if menu != nil {
		for i, x := range c.Items {
			if x == menu {
				menuIdx = i
			}
		}
		if menuIdx < 0 {
			return
		}
		owner = &menu.Items
	}
	at := -1
	for i, x := range *owner {
		if x == after {
			at = i
		}
	}
	if at < 0 {
		return
	}

	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = file
	}
	typ := "app"
	if dir {
		typ = "folder"
	}
	item := &Item{Name: name, Path: filepath.ToSlash(file), Type: typ}
	items := append([]*Item{}, (*owner)[:at+1]...)
	items = append(items, item)
	*owner = append(items, (*owner)[at+1:]...)

	a.buildKeyMap()
	a.relayout() // 新条目让网格多出一行时，窗口随之增高

	rec := insertRec{Cat: cat, Menu: menuIdx, After: at, AfterName: after.Name, Name: item.Name, Path: item.Path, Type: typ}
	a.save(func() error { return saveInsert(a.cfgPath, rec) }, "保存新条目失败")
}

// relayout 重新计算布局；窗口大小变了就调整窗口。
func (a *launcher) relayout() {
	w, h := a.layout()
	if cw, ch := a.panel.Size(); cw != w || ch != h {
		a.panel.SetSize(w, h)
	}
}

// queueDelete 由右键菜单“删除”调用：先弹窗确认（删除带子菜单的条目会连子项一起删），
// 确认后从列表和配置文件里去掉。对话框会阻塞，所以放在后台 goroutine 里。
func (a *launcher) queueDelete(s slot, it *Item) {
	cat := a.tab // 确认期间启动器可能已被收回，先记下所在的分类
	detail := ""
	if it.IsMenu() {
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
	if cat < 0 || cat >= len(a.cfg.Categories) {
		return
	}
	c := a.cfg.Categories[cat]
	owner := &c.Items
	menuIdx := -1
	if menu != nil {
		for i, x := range c.Items {
			if x == menu {
				menuIdx = i
			}
		}
		if menuIdx < 0 {
			return
		}
		owner = &menu.Items
	}
	at := -1
	for i, x := range *owner {
		if x == it {
			at = i
		}
	}
	if at < 0 {
		return
	}

	*owner = append(append([]*Item{}, (*owner)[:at]...), (*owner)[at+1:]...)
	a.gridSel, a.subSel = -1, -1
	if menu != nil && len(menu.Items) == 0 {
		a.openMenu = nil // 子菜单删空了：不再是子菜单
	}
	a.buildKeyMap()
	a.relayout()

	rec := deleteRec{Cat: cat, Menu: menuIdx, Index: at, Name: it.Name}
	a.save(func() error { return saveDelete(a.cfgPath, rec) }, "保存删除失败")
}
