//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// 调用常驻的 Everything 搜索：配置 everything 开启后，搜索没有本地匹配时回车触发
// （见 keys.go 的 everythingFallback）。
//
// Everything 的官方 IPC（Everything_IPC.h）是 WM_COPYDATA 查询协议，只返回结果、不显示窗口；
// 而“设置搜索词并弹出结果窗口”使用官方命令行参数 -search*：
// Everything 1.5 会把该参数后面的整段命令行当作字面搜索词，避免手工拼接引号造成转义问题。
// 启动 Everything.exe 后，由 Everything 自己处理已有实例/窗口。
// 所以这里只需要找到 Everything.exe 的路径。查找顺序：
//  1. 配置里的 everythingPath；
//  2. 正在运行的 Everything 进程（按 IPC 窗口类名前缀找到它的窗口，再取进程映像路径——
//     兼容 1.4 的 EVERYTHING_TASKBAR_NOTIFICATION、1.5a 的 _(1.5a) 后缀和自定义实例名）；
//  3. 常见安装目录（含 1.5a 的默认安装目录）。

const everythingIPCClass = "EVERYTHING_TASKBAR_NOTIFICATION" // 类名前缀：实例名作为后缀加在后面

const processQueryLimitedInfo = 0x1000 // PROCESS_QUERY_LIMITED_INFORMATION

var (
	pEnumWindows               = dUser32.NewProc("EnumWindows")
	pQueryFullProcessImageName = dKernel32.NewProc("QueryFullProcessImageNameW")
)

// findEverythingExe 按上述顺序找 Everything.exe；找不到返回 ""。
func findEverythingExe(configured string) string {
	if configured != "" && exeExists(configured) {
		return configured
	}
	if exe := everythingExeFromWindow(); exe != "" {
		return exe
	}
	for _, dir := range everythingInstallDirs() {
		for _, name := range []string{"Everything64.exe", "Everything.exe"} {
			if p := filepath.Join(dir, name); exeExists(p) {
				return p
			}
		}
	}
	return ""
}

func exeExists(p string) bool {
	fi, err := os.Stat(winPath(p))
	return err == nil && !fi.IsDir()
}

// everythingExeFromWindow 按类名前缀找到 Everything 的 IPC 窗口，再取它所在进程的映像路径。
// Everything 以管理员运行、启动器不是时 OpenProcess 会失败，此时返回 ""，退回安装目录查找。
func everythingExeFromWindow() string {
	hwnd := findEverythingWindow()
	if hwnd == 0 {
		return ""
	}
	var pid uint32
	pGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)), 0)
	if pid == 0 {
		return ""
	}
	h, _, _ := pOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer pCloseHandle.Call(h)

	var buf [4096]uint16
	n := uint32(len(buf))
	r, _, _ := pQueryFullProcessImageName.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// findEverythingWindow 枚举顶层窗口，找类名以 EVERYTHING_TASKBAR_NOTIFICATION 开头的窗口：
// 1.4 没有后缀；1.5a 是 EVERYTHING_TASKBAR_NOTIFICATION_(1.5a)；命名实例是 _(实例名)。
func findEverythingWindow() uintptr {
	var found uintptr
	cb := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var cls [64]uint16
		n, _, _ := pGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), uintptr(len(cls)))
		if n > 0 && strings.HasPrefix(syscall.UTF16ToString(cls[:n]), everythingIPCClass) {
			found = hwnd
			return 0 // 找到就停止枚举
		}
		return 1
	})
	pEnumWindows.Call(cb, 0)
	return found
}

// everythingInstallDirs 常见安装目录（1.5a 默认装在 Program Files 的 Everything 1.5a，也支持 per-user 安装）。
func everythingInstallDirs() []string {
	var dirs []string
	for _, pf := range []string{
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("LOCALAPPDATA") + `\Programs`,
	} {
		if pf == "" {
			continue
		}
		dirs = append(dirs,
			filepath.Join(pf, "Everything"),
			filepath.Join(pf, "Everything 1.5a"),
			filepath.Join(pf, "Everything-1.5a"),
			filepath.Join(pf, "Everything 1.5"),
		)
	}
	return dirs
}
