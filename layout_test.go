package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestGridRowsUsesConfiguredMinimumAndExpandsForLargestCategory(t *testing.T) {
	categories := []*Category{
		{Items: make([]*Item, 5)},
		{Items: make([]*Item, 15)},
	}

	if got := gridRows(categories, 7, 4); got != 4 {
		t.Fatalf("gridRows() = %d, want configured minimum 4", got)
	}
	if got := gridRows(categories, 7, 1); got != 3 {
		t.Fatalf("gridRows() = %d, want 3 rows for 15 items at 7 columns", got)
	}
}

func TestGridRowsHandlesInvalidDimensionsAndNilCategories(t *testing.T) {
	if got := gridRows([]*Category{nil, {Items: make([]*Item, 3)}}, 0, 0); got != 3 {
		t.Fatalf("gridRows() = %d, want 3", got)
	}
	if got := gridRows(nil, 7, 0); got != 1 {
		t.Fatalf("gridRows() = %d, want minimum 1", got)
	}
}

func TestLoadConfigDefaultsHotkeyToAltF12(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"categories":[{"name":"Home","items":[]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Window.Hotkey != "Alt+F12" {
		t.Fatalf("default hotkey = %q, want %q", cfg.Window.Hotkey, "Alt+F12")
	}
	if cfg.Window.Rows != 4 {
		t.Fatalf("default rows = %d, want 4", cfg.Window.Rows)
	}
}

func TestLoadConfigDropsNullEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	src := `{"categories":[null,{"name":"A","items":[null,{"name":"m","items":[null,{"name":"x"}]}]}]}`
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Categories) != 1 || len(cfg.Categories[0].Items) != 1 {
		t.Fatalf("null categories/items not dropped: %+v", cfg.Categories)
	}
	if m := cfg.Categories[0].Items[0]; len(m.Items) != 1 || m.Items[0].Name != "x" {
		t.Fatalf("null sub-items not dropped: %+v", m.Items)
	}
}

func TestFixBackslashes(t *testing.T) {
	cases := []struct{ in, want string }{
		{`{"p":"C:\Program Files\a.exe"}`, `C:\Program Files\a.exe`}, // 单个反斜杠
		{`{"p":"D:\tools\new"}`, `D:\tools\new`},                   // \t、\n 不能被当成制表符、换行
		{`{"p":"D:\Games\"}`, `D:\Games\`},                         // 以反斜杠结尾
		{`{"p":"C:\\NAS\\x"}`, `C:\NAS\x`},                         // 标准写法 \\ 照常可用
		{`{"p":"say \"hi\""}`, `say "hi"`},                         // 转义引号
		{`{"p":"A\u0041"}`, `AA`},                                  // \uXXXX
	}
	for _, c := range cases {
		var v struct{ P string }
		if err := json.Unmarshal(fixBackslashes([]byte(c.in)), &v); err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if v.P != c.want {
			t.Errorf("fixBackslashes(%s) = %q, want %q", c.in, v.P, c.want)
		}
	}
}

func TestFixUNCAndExpandEnv(t *testing.T) {
	if got := fixUNC(`\NAS\share`); got != `\\NAS\share` {
		t.Errorf("fixUNC = %q", got)
	}
	if got := fixUNC(`//NAS/share`); got != `//NAS/share` {
		t.Errorf("fixUNC changed a // path: %q", got)
	}
	t.Setenv("JL_TEST_DIR", `C:\x`)
	if got := expandEnv("%JL_TEST_DIR%/a"); got != "C:/x/a" {
		t.Errorf("expandEnv = %q", got)
	}
	if got := expandEnv("%JL_NO_SUCH_VAR%/a"); got != "%JL_NO_SUCH_VAR%/a" {
		t.Errorf("expandEnv should keep unknown variables, got %q", got)
	}
}

func TestStepGrid(t *testing.T) {
	cases := []struct {
		sel, n, cols int
		key          ui.Key
		want         int
	}{
		{-1, 5, 4, ui.KeyRight, 0},  // 还没有选择：任意方向键选第一项
		{0, 0, 4, ui.KeyDown, -1},   // 空网格
		{1, 10, 4, ui.KeyUp, 1},     // 第一行再往上：不动
		{5, 10, 4, ui.KeyDown, 9},   // 下一行有对应列
		{3, 7, 4, ui.KeyDown, 6},    // 下一行不够长：落到最后一项
		{9, 10, 4, ui.KeyDown, 9},   // 已在最后一行
		{9, 10, 4, ui.KeyRight, 9},  // 最后一项再往右：不动
		{0, 10, 4, ui.KeyLeft, 0},   // 第一项再往左：不动
	}
	for _, c := range cases {
		if got := stepGrid(c.sel, c.n, c.cols, c.key); got != c.want {
			t.Errorf("stepGrid(%d, %d, %d, %v) = %d, want %d", c.sel, c.n, c.cols, c.key, got, c.want)
		}
	}
}

func TestFunctionKeys(t *testing.T) {
	for code, want := range map[int]string{58: "f1", 69: "f12", 104: "f13", 115: "f24"} {
		if got, ok := functionKeyName(code); !ok || got != want {
			t.Errorf("functionKeyName(%d) = %q, %v, want %q", code, got, ok, want)
		}
	}
	if _, ok := functionKeyName(70); ok {
		t.Error("functionKeyName(70) should not be a function key")
	}
	for k, want := range map[string]bool{"f1": true, "f24": true, "f25": false, "f0": false, "f": false, "fx": false} {
		if isFunctionKey(k) != want {
			t.Errorf("isFunctionKey(%q) = %v, want %v", k, !want, want)
		}
	}
}

func TestPlaceTopLeftStaysInsideWorkArea(t *testing.T) {
	// 工作区 1920×1080，窗口 300×200
	if x, y := placeTopLeft(100, 100, 300, 200, 0, 0, 1920, 1080); x != 100 || y != 100 {
		t.Errorf("inside: got %d,%d", x, y)
	}
	if x, y := placeTopLeft(1900, 1000, 300, 200, 0, 0, 1920, 1080); x != 1620 || y != 880 {
		t.Errorf("bottom-right: got %d,%d", x, y)
	}
	if x, y := placeTopLeft(-50, -50, 300, 200, 0, 0, 1920, 1080); x != 0 || y != 0 {
		t.Errorf("top-left: got %d,%d", x, y)
	}
}

func TestMoveTarget(t *testing.T) {
	cases := []struct {
		idx, n, cols int
		key          ui.Key
		want         int
	}{
		{0, 10, 4, ui.KeyLeft, -1},  // 第一项不能再左移
		{3, 10, 4, ui.KeyRight, 4},  // 按列表顺序右移（可跨行）
		{1, 10, 4, ui.KeyUp, -1},    // 第一行不能上移
		{5, 10, 4, ui.KeyUp, 1},     // 上移一行
		{5, 10, 4, ui.KeyDown, 9},   // 下移一行
		{3, 7, 4, ui.KeyDown, 6},    // 下一行不够长：与最后一项交换
		{9, 10, 4, ui.KeyDown, -1},  // 已在最后一行
		{9, 10, 4, ui.KeyRight, -1}, // 最后一项不能再右移
		{-1, 10, 4, ui.KeyRight, -1},
	}
	for _, c := range cases {
		if got := moveTarget(c.idx, c.n, c.cols, c.key); got != c.want {
			t.Errorf("moveTarget(%d, %d, %d, %v) = %d, want %d", c.idx, c.n, c.cols, c.key, got, c.want)
		}
	}
}

func TestIsMenu(t *testing.T) {
	if (&Item{}).IsMenu() {
		t.Error("普通条目不是菜单")
	}
	if !(&Item{Items: []*Item{{Name: "a"}}}).IsMenu() {
		t.Error("有子项的条目是菜单")
	}
	if !(&Item{Type: "menu"}).IsMenu() {
		t.Error("type 为 menu 的空菜单也是菜单")
	}
	if got := menuCols(&Item{Type: "menu"}); got != 1 {
		t.Errorf("空菜单的列数 = %d, want 1", got)
	}
}

func TestParseGridSize(t *testing.T) {
	cases := []struct {
		in         string
		rows, cols int
		ok         bool
	}{
		{"4×7", 4, 7, true}, {"4x7", 4, 7, true}, {"4 * 7", 4, 7, true}, {"10,12", 10, 12, true},
		{"0×7", 0, 0, false}, {"4×13", 0, 0, false}, {"11×7", 0, 0, false},
		{"4", 0, 0, false}, {"a×b", 0, 0, false}, {"4×7×2", 0, 0, false}, {"", 0, 0, false},
	}
	for _, c := range cases {
		rows, cols, ok := parseGridSize(c.in)
		if ok != c.ok || (ok && (rows != c.rows || cols != c.cols)) {
			t.Errorf("parseGridSize(%q) = %d, %d, %v", c.in, rows, cols, ok)
		}
	}
}
