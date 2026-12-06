package main

import (
	"os"
	"path/filepath"
	"testing"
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
