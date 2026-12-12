package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Config 是 config.json 的结构。
type Config struct {
	Window WindowConfig `json:"window"`

	// 搜索没有本地匹配时，回车把搜索词交给本机常驻的 Everything 搜索；不写默认关闭
	Everything *bool `json:"everything"`

	// 可选：Everything.exe 的路径（支持环境变量）。不填时自动查找：
	// 正在运行的 Everything 进程 → 常见安装目录
	EverythingPath string `json:"everythingPath"`

	Categories []*Category `json:"categories"`
}

// EverythingOn 是否启用“调用 Everything 搜索”，默认关闭。
func (c *Config) EverythingOn() bool { return c.Everything != nil && *c.Everything }

type WindowConfig struct {
	Columns int `json:"columns"`
	// Rows 是网格内容区的最少行数；分类项目超出时窗口会自动增高以完整显示。
	Rows     int    `json:"rows"`
	Hotkey   string `json:"hotkey"`
	TrayIcon string `json:"trayIcon"`
	AutoHide *bool  `json:"autoHide"` // 点击其他地方时自动收回；不写默认开启

	// 双击桌面空白处时，让启动器的左上角出现在鼠标位置；不写默认开启
	DesktopDoubleClick *bool `json:"desktopDoubleClick"`

	// 把提取过的软件图标缓存到磁盘，下次启动直接使用；不写默认开启
	IconCache *bool `json:"iconCache"`

	// 是否显示顶部的分类栏；不写默认显示。关闭后分类栏完全隐藏、窗口也相应变矮，用滚轮切换分类
	ShowCategories *bool `json:"showCategories"`

	// 启动的软件是否作为独立的进程（不显示为启动器的子进程）；不写默认开启
	IndependentLaunch *bool `json:"independentLaunch"`
}

// IndependentLaunchOn 启动的软件是否作为独立进程，默认开启。
func (w WindowConfig) IndependentLaunchOn() bool {
	return w.IndependentLaunch == nil || *w.IndependentLaunch
}

// DesktopDoubleClickOn 是否启用“双击桌面呼出”，默认开启。
func (w WindowConfig) DesktopDoubleClickOn() bool {
	return w.DesktopDoubleClick == nil || *w.DesktopDoubleClick
}

// ShowCategoriesOn 是否显示分类栏，默认显示。
func (w WindowConfig) ShowCategoriesOn() bool { return w.ShowCategories == nil || *w.ShowCategories }

// IconCacheOn 是否启用图标磁盘缓存，默认开启。
func (w WindowConfig) IconCacheOn() bool { return w.IconCache == nil || *w.IconCache }

// AutoHideOn 是否在失去焦点（点击其他地方）时自动隐藏，默认开启。
func (w WindowConfig) AutoHideOn() bool { return w.AutoHide == nil || *w.AutoHide }

type Category struct {
	Name  string  `json:"name"`
	Icon  string  `json:"icon"` // 可选：SVG 源码（用 currentColor 着色）。有图标时分类标签只显示图标
	Items []*Item `json:"items"`
}

type Item struct {
	Name  string  `json:"name"`
	Path  string  `json:"path"`
	Args  string  `json:"args"`
	Icon  string  `json:"icon"`
	Type  string  `json:"type"` // app | folder | menu | ""
	Key   string  `json:"key"`  // 可选：程序内快捷键（单个字符）。启动器显示时按下它就启动该项
	Items []*Item `json:"items"`
}

// IsMenu 有子项就是子菜单，不要求 type 写成 "menu"；type 为 "menu" 时即使还没有子项也是（空菜单）。
func (it *Item) IsMenu() bool { return it.Type == "menu" || len(it.Items) > 0 }

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("找不到配置文件：%s", path)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // 去掉 UTF-8 BOM
	data = fixBackslashes(data)                           // 允许路径里直接写 Windows 的 \
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("配置文件解析失败：%v", err)
	}
	cfg.Categories = dropNils(cfg.Categories)
	for _, c := range cfg.Categories {
		pruneItems(c)
	}
	if len(cfg.Categories) == 0 {
		return nil, fmt.Errorf("配置文件中没有 categories：%s", path)
	}
	if cfg.Window.Columns <= 0 {
		cfg.Window.Columns = 7
	}
	if cfg.Window.Rows <= 0 {
		cfg.Window.Rows = 4
	}
	if cfg.Window.Hotkey == "" {
		cfg.Window.Hotkey = "Alt+F12"
	}

	// 展开 %USERPROFILE%、%APPDATA% 等环境变量，让配置不依赖用户名和机器
	cfg.Window.TrayIcon = fixUNC(expandEnv(cfg.Window.TrayIcon))
	cfg.EverythingPath = fixUNC(expandEnv(cfg.EverythingPath))
	for _, c := range cfg.Categories {
		walkItems(c.Items, func(it *Item) {
			it.Path = fixUNC(expandEnv(it.Path))
			it.Args = expandEnv(it.Args)
			it.Icon = fixUNC(expandEnv(it.Icon))
		})
	}
	return &cfg, nil
}

// dropNils 去掉切片里的 nil（JSON 里写了 null 或多余的逗号时会出现），后面的代码就不必逐处判空。
func dropNils[T any](s []*T) []*T {
	out := s[:0]
	for _, p := range s {
		if p != nil {
			out = append(out, p)
		}
	}
	return out
}

// pruneItems 递归去掉分类和子菜单里的 nil 条目。
func pruneItems(c *Category) {
	c.Items = dropNils(c.Items)
	walkItems(c.Items, func(it *Item) { it.Items = dropNils(it.Items) })
}

var envRe = regexp.MustCompile(`%([A-Za-z_][A-Za-z0-9_]*)%`)

// expandEnv 展开 Windows 风格的 %NAME%。变量不存在时原样保留（不会把路径改坏）；
// 展开后的值统一用 "/"，与配置文件里的写法一致。
func expandEnv(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	return envRe.ReplaceAllStringFunc(s, func(m string) string {
		if v, ok := os.LookupEnv(m[1 : len(m)-1]); ok {
			return filepath.ToSlash(v)
		}
		return m
	})
}

// fixBackslashes 让配置里的路径可以直接写 Windows 风格的反斜杠，不必按 JSON 要求写成 \\：
//
//	"path": "C:\Program Files\App\app.exe"
//
// 标准 JSON 里单个反斜杠是转义符，上面这样写会解析失败，而且 \t、\n 之类还会被误当成制表符、换行。
// 所以在字符串内部只把下面这几种当作转义，其余的反斜杠一律当作路径里的普通字符：
//   - \\      一个反斜杠（标准写法，照常可用）
//   - \"      引号（用于 args 里的引号、SVG 里的属性）
//   - \uXXXX  Unicode 转义（后面正好跟 4 个十六进制数字时）
//
// 一个例外：路径以反斜杠结尾时（"D:\Games\"），\" 后面紧跟的是 , } ] 或文件结尾，
// 说明这个引号是字符串的结束，反斜杠按普通字符处理。
func fixBackslashes(b []byte) []byte {
	out := make([]byte, 0, len(b)+64)
	inStr := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if !inStr {
			out = append(out, c)
			if c == '"' {
				inStr = true
			}
			continue
		}
		switch {
		case c == '"':
			out = append(out, c)
			inStr = false
		case c == '\\':
			var next byte
			if i+1 < len(b) {
				next = b[i+1]
			}
			switch {
			case next == '\\': // \\ → 一个反斜杠（标准写法）
				out = append(out, '\\', '\\')
				i++
			case next == '"' && !endsString(b, i+2): // \" → 引号
				out = append(out, '\\', '"')
				i++
			case next == 'u' && i+5 < len(b) && isHex4(b[i+2:i+6]): // \uXXXX
				out = append(out, b[i:i+6]...)
				i += 5
			default: // 路径里单个的反斜杠：补成合法的 \\
				out = append(out, '\\', '\\')
			}
		default:
			out = append(out, c)
		}
	}
	return out
}

// endsString 从 b[j] 起跳过空白，看后面是不是 , } ] 或文件结尾——是的话，前面那个引号就是字符串的结束。
func endsString(b []byte, j int) bool {
	for ; j < len(b); j++ {
		switch b[j] {
		case ' ', '\t', '\r', '\n':
			continue
		case ',', '}', ']':
			return true
		default:
			return false
		}
	}
	return true
}

func isHex4(b []byte) bool {
	for _, c := range b {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return len(b) == 4
}

// fixUNC 网络路径写成 "\\NanNAS\share"（没按 JSON 转义成四个反斜杠）时，上面的处理会读成一个反斜杠，
// 这里把开头缺的那个补回来。以 // 开头的写法（"//NanNAS/share"）不受影响。
func fixUNC(p string) string {
	if len(p) > 1 && p[0] == '\\' && p[1] != '\\' {
		return `\` + p // 开头只有一个 \：补上缺的那个，变成 \\
	}
	return p
}
