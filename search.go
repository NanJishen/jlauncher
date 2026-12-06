package main

import (
	"strings"
)

// searching 是否正在搜索：搜索词不是空白时，网格会换成搜索结果列表。
func (a *launcher) searching() bool { return strings.TrimSpace(a.query) != "" }

// updateResults 按 a.query 重新生成搜索结果：名称前缀 > 名称包含 > 路径包含，跨所有分类和子菜单。
func (a *launcher) updateResults() {
	q := strings.ToLower(strings.TrimSpace(a.query))
	a.sel = 0
	a.openMenu, a.subSel = nil, -1 // 开始输入就收起子菜单
	if q == "" {
		a.results = nil
		return
	}
	var prefix, name, path []*Item
	seen := map[*Item]bool{}
	for _, cat := range a.cfg.Categories {
		walkItems(cat.Items, func(it *Item) {
			if it.IsMenu() || it.Path == "" || seen[it] {
				return
			}
			seen[it] = true
			n := strings.ToLower(it.Name)
			switch {
			case strings.HasPrefix(n, q):
				prefix = append(prefix, it)
			case strings.Contains(n, q):
				name = append(name, it)
			case strings.Contains(strings.ToLower(it.Path), q):
				path = append(path, it)
			}
		})
	}
	all := append(append(prefix, name...), path...)
	if len(all) > a.maxResults {
		all = all[:a.maxResults]
	}
	a.results = all
}
