package main

import (
	"os"
	"path/filepath"
	"strings"
)

func isShellPath(p string) bool { return strings.HasPrefix(strings.ToLower(p), "shell:") }

// winPath 把 config 里的 "/" 换成系统分隔符（"//NanNAS" -> `\\NanNAS`，shell:AppsFolder/x -> shell:AppsFolder\x）。
func winPath(p string) string { return filepath.FromSlash(p) }

func openInExplorer(p string) error {
	return startRaw("explorer.exe", `"`+winPath(p)+`"`, "")
}

// launchItem 启动一个条目：shell: 路径和文件夹交给资源管理器，目录、文档同理，
// 可执行文件按 args 启动（工作目录为程序所在目录）。
func launchItem(it *Item) error {
	p := it.Path
	if p == "" {
		return nil
	}
	switch {
	case isShellPath(p): // UWP / shell 协议
		return openInExplorer(p)
	case it.Type == "folder":
		return openInExplorer(p)
	}

	fp := winPath(p)
	if fi, err := os.Stat(fp); err == nil && fi.IsDir() { // 如 D:/Qsync/Apps 这种 app 类型的目录
		return openInExplorer(fp)
	}

	// 工作目录设为程序所在目录（便携软件常依赖相对路径）
	dir := filepath.Dir(fp)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		dir = ""
	}

	switch strings.ToLower(filepath.Ext(fp)) {
	case ".exe", ".com", ".bat", ".cmd":
		return startRaw(fp, it.Args, dir)
	default: // 文档、快捷方式等：交给资源管理器按默认程序打开
		if it.Args == "" {
			return openInExplorer(fp)
		}
		return startRaw(fp, it.Args, dir)
	}
}

// openItemDir 对应“打开所在目录”：文件 -> 其父目录；文件夹 -> 自身。
func openItemDir(it *Item) error {
	if it.Path == "" || isShellPath(it.Path) {
		return nil
	}
	if it.Type == "folder" {
		return openInExplorer(it.Path)
	}
	dir := filepath.Dir(winPath(it.Path))
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return openInExplorer(dir)
	}
	return nil
}

func canOpenDir(it *Item) bool {
	return it.Type == "folder" || (it.Path != "" && !isShellPath(it.Path))
}
