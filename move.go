package main

import "github.com/egoist/mygo/ui"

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
