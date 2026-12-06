//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	procShellExecuteW  = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	ole32              = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx = ole32.NewProc("CoInitializeEx")
	procCoUninit       = ole32.NewProc("CoUninitialize")
)

// independentLaunch 为 true 时，启动的软件不会成为启动器的子进程（见 startRaw）。
var independentLaunch = true

// spawnFlag 是“中间进程”模式的命令行标志：启动器重新运行自己，由它去启动软件后立即退出。
const spawnFlag = "--spawn"

// startRaw 启动 exe（args 是原始命令行字符串，原样传递）。
//
// Windows 的任务管理器按“创建者”把进程归在一起：直接在启动器里调 ShellExecute，
// 软件就成了启动器的子进程（浏览器这类多进程软件尤其明显，一整串都挂在启动器下面）。
// 所以默认让一个很快就退出的中间进程去启动：启动器运行自己 `jlauncher --spawn <exe> <args> <dir>`，
// 中间进程调用 ShellExecute 后立即退出；软件的“创建者”已经不存在，会作为独立的顶层进程显示。
// 中间进程起不来时退回直接启动。
func startRaw(exe, args, dir string) error {
	if !independentLaunch {
		return shellExecute(exe, args, dir)
	}
	self, err := os.Executable()
	if err != nil {
		return shellExecute(exe, args, dir)
	}
	cmd := exec.Command(self, spawnFlag, exe, args, dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return shellExecute(exe, args, dir)
	}
	if err := cmd.Wait(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return errors.New(msg) // 中间进程报告的启动错误（找不到文件、拒绝访问等）
		}
		return shellExecute(exe, args, dir) // 中间进程本身出了问题：退回直接启动
	}
	return nil
}

// runSpawn 是中间进程的入口：启动软件，成功返回 0；失败把错误写到标准错误并返回 1。
func runSpawn(exe, args, dir string) int {
	if err := shellExecute(exe, args, dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// shellExecute 用 ShellExecute 启动 exe，并把 args 当作原始命令行字符串原样传递。
//
// 这与 PowerShell 的 Start-Process 是同一个系统接口。不要改用 Go 的 os/exec 直接启动软件：
// 它会把子进程的标准输入/输出接到空设备（NUL），窗口程序没事，但 conhost → pwsh → *.ps1
// 这类控制台脚本拿到的是“空输入”，会立刻出错退出，表现为窗口一闪而过、反复闪烁。
func shellExecute(exe, args, dir string) error {
	runtime.LockOSThread() // ShellExecute 与 COM 都要求在同一个线程上完成
	defer runtime.UnlockOSThread()

	// COINIT_APARTMENTTHREADED | COINIT_DISABLE_OLE1DDE；成功（S_OK / S_FALSE）才需要配对的 Uninitialize
	if hr, _, _ := procCoInitializeEx.Call(0, 0x2|0x4); int32(hr) >= 0 {
		defer procCoUninit.Call()
	}

	file, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	var params, cwd *uint16
	if args != "" {
		if params, err = syscall.UTF16PtrFromString(args); err != nil {
			return err
		}
	}
	if dir != "" {
		if cwd, err = syscall.UTF16PtrFromString(dir); err != nil {
			return err
		}
	}

	const swShowNormal = 1
	r, _, _ := procShellExecuteW.Call(
		0, 0,
		uintptr(unsafe.Pointer(file)),
		uintptr(unsafe.Pointer(params)),
		uintptr(unsafe.Pointer(cwd)),
		swShowNormal,
	)
	if r > 32 { // 大于 32 表示成功
		return nil
	}
	switch r {
	case 2:
		return fmt.Errorf("找不到文件：%s", exe)
	case 3:
		return fmt.Errorf("找不到路径：%s", exe)
	case 5:
		return fmt.Errorf("拒绝访问：%s", exe)
	case 31:
		return fmt.Errorf("没有与该文件关联的程序：%s", exe)
	default:
		return fmt.Errorf("启动失败（ShellExecute 错误码 %d）：%s", r, exe)
	}
}

var procEmptyWorkingSet = syscall.NewLazyDLL("psapi.dll").NewProc("EmptyWorkingSet")

// trimMemory：把 Go 堆里空闲的内存还给系统，并收缩工作集。
// 任务管理器里的“内存”是工作集；收缩后需要用到的页面会按需重新载入，
// 对常驻托盘、偶尔唤出的启动器影响很小。
func trimMemory() {
	debug.FreeOSMemory()
	procEmptyWorkingSet.Call(^uintptr(0)) // ^uintptr(0) 即当前进程伪句柄 (HANDLE)-1
}

var procGetDoubleClickTime = syscall.NewLazyDLL("user32.dll").NewProc("GetDoubleClickTime")

// doubleClickTime 返回系统设置的双击间隔，用来判断托盘图标的两次单击是否算双击。
func doubleClickTime() time.Duration {
	if r, _, _ := procGetDoubleClickTime.Call(); r > 0 {
		return time.Duration(r) * time.Millisecond
	}
	return 500 * time.Millisecond
}
