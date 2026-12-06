//go:build windows

package main

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// 全局鼠标监听，做两件事：
//
//  1. 双击桌面空白处呼出启动器。只关心“左键按下”，并且只在按下位置属于桌面窗口
//     （Progman / WorkerW / 桌面图标列表）时才记录；桌面图标列表还要用 LVM_HITTEST
//     判断点到的是空白处还是某个图标——双击图标是在打开它，不应该呼出启动器。
//  2. 启动器可见时，在它的窗口之外按下任意鼠标键就收回。这不依赖窗口的失焦事件，
//     因为从桌面呼出时窗口有时拿不到焦点。
//
// 为了不在后台白白消耗资源：鼠标钩子不是常驻的，只在需要时才安装——
//   - 桌面处于前台（用户正在桌面上，可能要双击）；或者
//   - 启动器可见（要检测“点击外部收回”）。
// 其余时间钩子是卸载的，鼠标移动不会再触发我们的任何代码。
// “前台窗口变化”用 SetWinEventHook 监听，它只在切换前台窗口时才回调，开销可以忽略。
//
// 钩子回调里不做任何耗时操作，只往通道里放事件，真正的判断在另一个 goroutine 里完成。

// mouseHandlers 是全局鼠标监听的回调（仅 Windows 有实际实现，见 desktop_windows.go）。
// 字段为 nil 表示不需要对应的监听。
type mouseHandlers struct {
	OnDesktopDoubleClick func()      // 双击桌面空白处
	OnOutsideClick       func()      // 启动器可见时，在它的窗口之外按下鼠标
	IsVisible            func() bool // 启动器当前是否可见；会在钩子回调里调用，必须又快又线程安全
	WindowTitle          string      // 启动器窗口的标题，用来找到它的窗口句柄
}

const (
	whMouseLL     = 14
	wmLButtonDown = 0x0201
	wmRButtonDown = 0x0204
	wmMButtonDown = 0x0207
	gaRootOwner   = 3

	eventSystemForeground = 0x0003     // 前台窗口变化
	wmRefresh             = 0x8000 + 1 // WM_APP+1：通知钩子线程重新评估是否需要安装钩子
	lvmHitTest            = 0x1012
	smCxDoubleClk         = 36
	smCyDoubleClk         = 37
)

var (
	dUser32   = syscall.NewLazyDLL("user32.dll")
	dKernel32 = syscall.NewLazyDLL("kernel32.dll")

	pSetWindowsHookEx    = dUser32.NewProc("SetWindowsHookExW")
	pCallNextHookEx      = dUser32.NewProc("CallNextHookEx")
	pGetMessage          = dUser32.NewProc("GetMessageW")
	pWindowFromPoint     = dUser32.NewProc("WindowFromPoint")
	pGetClassName        = dUser32.NewProc("GetClassNameW")
	pGetParent           = dUser32.NewProc("GetParent")
	pGetAncestor         = dUser32.NewProc("GetAncestor")
	pFindWindow          = dUser32.NewProc("FindWindowW")
	pKeybdEvent          = dUser32.NewProc("keybd_event")
	pUnhookWindowsHookEx = dUser32.NewProc("UnhookWindowsHookEx")
	pSetWinEventHook     = dUser32.NewProc("SetWinEventHook")
	pGetForegroundWindow = dUser32.NewProc("GetForegroundWindow")
	pPostThreadMessage   = dUser32.NewProc("PostThreadMessageW")
	pPeekMessage         = dUser32.NewProc("PeekMessageW")
	pGetCursorPos        = dUser32.NewProc("GetCursorPos")
	pGetCurrentThreadId  = dKernel32.NewProc("GetCurrentThreadId")
	pScreenToClient      = dUser32.NewProc("ScreenToClient")
	pGetWindowThreadPID  = dUser32.NewProc("GetWindowThreadProcessId")
	pSendMessageTimeout  = dUser32.NewProc("SendMessageTimeoutW")
	pGetSystemMetrics    = dUser32.NewProc("GetSystemMetrics")
	pGetModuleHandle     = dKernel32.NewProc("GetModuleHandleW")
	pOpenProcess         = dKernel32.NewProc("OpenProcess")
	pCloseHandle         = dKernel32.NewProc("CloseHandle")
	pVirtualAllocEx      = dKernel32.NewProc("VirtualAllocEx")
	pVirtualFreeEx       = dKernel32.NewProc("VirtualFreeEx")
	pWriteProcessMemory  = dKernel32.NewProc("WriteProcessMemory")
)

type dPoint struct{ X, Y int32 }

type msllHook struct { // MSLLHOOKSTRUCT
	Pt        dPoint
	MouseData uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type deskClick struct {
	pt   dPoint
	hwnd uintptr
	kind int // 1 = 桌面图标列表（需要判断是否点在图标上）；2 = 桌面背景；3 = 启动器窗口之外的点击
	at   time.Time
}

// startMouseHooks 启动全局鼠标监听；回调都在后台 goroutine 里执行。
// 返回的函数用来通知“启动器的可见状态变了”，让监听重新评估是否需要钩子。
func startMouseHooks(h mouseHandlers) (refresh func()) {
	if h.OnDesktopDoubleClick == nil && h.OnOutsideClick == nil {
		return func() {}
	}
	events := make(chan deskClick, 8)
	var threadID atomic.Uint32
	go mouseHookThread(h, events, &threadID)
	go mouseWorker(h, events)
	return func() {
		if id := threadID.Load(); id != 0 {
			pPostThreadMessage.Call(uintptr(id), wmRefresh, 0, 0)
		}
	}
}

// foregroundIsDesktop 当前前台窗口是不是桌面（Progman / WorkerW）。
func foregroundIsDesktop() bool {
	h, _, _ := pGetForegroundWindow.Call()
	if h == 0 {
		return false
	}
	switch classNameOf(h) {
	case "Progman", "WorkerW":
		return true
	}
	return false
}

func mouseHookThread(h mouseHandlers, events chan<- deskClick, threadID *atomic.Uint32) {
	runtime.LockOSThread() // 钩子必须由有消息循环的同一个线程安装并处理
	defer runtime.UnlockOSThread()

	title, _ := syscall.UTF16PtrFromString(h.WindowTitle)
	send := func(ev deskClick) { // 不阻塞：钩子回调超时会被系统丢弃
		select {
		case events <- ev:
		default:
		}
	}

	cb := syscall.NewCallback(func(nCode, wParam, lParam uintptr) uintptr {
		if int32(nCode) >= 0 && (wParam == wmLButtonDown || wParam == wmRButtonDown || wParam == wmMButtonDown) {
			ms := (*msllHook)(unsafe.Pointer(lParam))

			if h.OnOutsideClick != nil && h.IsVisible != nil && h.IsVisible() && outsideLauncher(ms.Pt, title) {
				send(deskClick{kind: 3})
			}
			if h.OnDesktopDoubleClick != nil && wParam == wmLButtonDown {
				if kind, hwnd := classifyDesktop(ms.Pt); kind != 0 {
					send(deskClick{pt: ms.Pt, hwnd: hwnd, kind: kind, at: time.Now()})
				}
			}
		}
		r, _, _ := pCallNextHookEx.Call(0, nCode, wParam, lParam) // 事件照常传给被点击的窗口
		return r
	})

	hmod, _, _ := pGetModuleHandle.Call(0)
	var hook uintptr // 0 表示当前没有安装鼠标钩子

	// evaluate 按当前状态安装或卸载鼠标钩子。
	evaluate := func(fromForegroundEvent bool) {
		desktopFg := h.OnDesktopDoubleClick != nil && foregroundIsDesktop()
		visible := h.OnOutsideClick != nil && h.IsVisible != nil && h.IsVisible()
		want := desktopFg || visible

		switch {
		case want && hook == 0:
			hk, _, _ := pSetWindowsHookEx.Call(whMouseLL, cb, hmod, 0)
			if hk == 0 {
				return
			}
			hook = hk
			// 用户正是点击桌面才让它变成前台的：这第一下点击发生在钩子安装之前，补记一次，
			// 否则从别的程序切到桌面后的第一次双击要点三下才能识别。
			if fromForegroundEvent && desktopFg && h.OnDesktopDoubleClick != nil {
				var p dPoint
				pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
				if kind, hwnd := classifyDesktop(p); kind != 0 {
					send(deskClick{pt: p, hwnd: hwnd, kind: kind, at: time.Now()})
				}
			}
		case !want && hook != 0:
			pUnhookWindowsHookEx.Call(hook)
			hook = 0
		}
	}

	// 监听前台窗口变化（只在切换前台窗口时回调）。回调函数必须有且仅有一个 uintptr 返回值。
	fgCb := syscall.NewCallback(func(hWinEventHook, event, hwnd, idObject, idChild, idThread, eventTime uintptr) uintptr {
		evaluate(true)
		return 0
	})
	// WINEVENT_OUTOFCONTEXT = 0：回调通过本线程的消息循环投递
	pSetWinEventHook.Call(eventSystemForeground, eventSystemForeground, 0, fgCb, 0, 0, 0)

	// 先让系统为本线程创建消息队列，再对外公布线程号，避免 PostThreadMessage 的消息丢失
	var msg [64]byte
	pPeekMessage.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0, 0)
	threadID.Store(uint32(func() uintptr { id, _, _ := pGetCurrentThreadId.Call(); return id }()))
	evaluate(false)

	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if *(*uint32)(unsafe.Pointer(&msg[8])) == wmRefresh { // MSG.message 位于偏移 8（64 位）
			evaluate(false)
		}
	}
}

// outsideLauncher 屏幕上这一点是否在启动器窗口之外。
// 用 GA_ROOTOWNER：启动器自己的浮出窗口、右键菜单等属于它的窗口都算“里面”。
func outsideLauncher(pt dPoint, title *uint16) bool {
	panel, _, _ := pFindWindow.Call(0, uintptr(unsafe.Pointer(title)))
	if panel == 0 {
		return false // 找不到启动器窗口：不处理，宁可不收回也不误收
	}
	h, _, _ := pWindowFromPoint.Call(uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32)
	if h == 0 {
		return true
	}
	if classNameOf(h) == "#32768" { // 系统弹出菜单
		return false
	}
	root, _, _ := pGetAncestor.Call(h, gaRootOwner)
	return root != panel
}

// nudgeForeground 模拟一次 Alt 按键。
// Windows 不允许后台进程随便抢前台，但“刚收到过输入”的进程可以；
// 从桌面双击呼出时我们的进程没有收到过输入，所以先发一次无害的 Alt 按下 / 抬起来解除限制。
func nudgeForeground() {
	const vkMenu, keyEventKeyUp = 0x12, 0x2
	pKeybdEvent.Call(vkMenu, 0, 0, 0)
	pKeybdEvent.Call(vkMenu, 0, keyEventKeyUp, 0)
}

func classNameOf(h uintptr) string {
	var buf [64]uint16
	n, _, _ := pGetClassName.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:n])
}

// classifyDesktop 判断屏幕上这一点属于不属于桌面。
func classifyDesktop(pt dPoint) (int, uintptr) {
	// WindowFromPoint 按值接收 POINT：64 位下打包进一个寄存器
	h, _, _ := pWindowFromPoint.Call(uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32)
	if h == 0 {
		return 0, 0
	}
	switch classNameOf(h) {
	case "SysListView32": // 桌面图标列表，父窗口是 SHELLDLL_DefView
		if p, _, _ := pGetParent.Call(h); p != 0 && classNameOf(p) == "SHELLDLL_DefView" {
			return 1, h
		}
	case "Progman", "WorkerW": // 没有图标列表遮挡时直接点到桌面背景
		return 2, h
	}
	return 0, 0
}

func mouseWorker(h mouseHandlers, events <-chan deskClick) {
	var prev deskClick
	havePrev := false
	for ev := range events {
		if ev.kind == 3 {
			if h.OnOutsideClick != nil {
				h.OnOutsideClick()
			}
			continue
		}
		if h.OnDesktopDoubleClick == nil {
			continue
		}
		if ev.kind == 1 && desktopItemAt(ev.hwnd, ev.pt) { // 点在图标上：不算
			havePrev = false
			continue
		}
		if havePrev && ev.at.Sub(prev.at) <= doubleClickTime() && nearEnough(prev.pt, ev.pt) {
			havePrev = false
			time.Sleep(80 * time.Millisecond) // 等第二次点击的按键动作结束，避免新窗口刚出现就收到残余事件
			h.OnDesktopDoubleClick()
			continue
		}
		prev, havePrev = ev, true
	}
}

// nearEnough 两次点击的距离是否在系统规定的双击范围内。
func nearEnough(a, b dPoint) bool {
	cx, _, _ := pGetSystemMetrics.Call(smCxDoubleClk)
	cy, _, _ := pGetSystemMetrics.Call(smCyDoubleClk)
	abs := func(v int32) int32 {
		if v < 0 {
			return -v
		}
		return v
	}
	return uintptr(abs(a.X-b.X)) <= cx/2 && uintptr(abs(a.Y-b.Y)) <= cy/2
}

// desktopItemAt 用 LVM_HITTEST 询问桌面图标列表：这一点是否落在某个图标上。
// 桌面列表属于 explorer 进程，所以要把 LVHITTESTINFO 写进对方的内存再发消息。
// 任何一步失败都返回 false（当作空白处），保证功能可用。
func desktopItemAt(hwnd uintptr, pt dPoint) bool {
	cp := pt
	pScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&cp)))

	var pid uint32
	pGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return false
	}
	const processVMOperation, processVMWrite = 0x0008, 0x0020
	proc, _, _ := pOpenProcess.Call(processVMOperation|processVMWrite, 0, uintptr(pid))
	if proc == 0 {
		return false // 无法访问桌面进程：按空白处处理
	}
	defer pCloseHandle.Call(proc)

	const memCommitReserve, pageReadWrite, memRelease = 0x3000, 0x04, 0x8000
	remote, _, _ := pVirtualAllocEx.Call(proc, 0, 64, memCommitReserve, pageReadWrite)
	if remote == 0 {
		return false
	}
	defer pVirtualFreeEx.Call(proc, remote, 0, memRelease)

	info := struct { // LVHITTESTINFO
		Pt    dPoint
		Flags uint32
		Item  int32
		Sub   int32
		Group int32
	}{Pt: cp, Item: -1}
	var written uintptr
	if r, _, _ := pWriteProcessMemory.Call(proc, remote, uintptr(unsafe.Pointer(&info)),
		unsafe.Sizeof(info), uintptr(unsafe.Pointer(&written))); r == 0 {
		return false
	}

	const smtoAbortIfHung = 0x2
	var res uintptr
	if r, _, _ := pSendMessageTimeout.Call(hwnd, lvmHitTest, 0, remote,
		smtoAbortIfHung, 200, uintptr(unsafe.Pointer(&res))); r == 0 {
		return false
	}
	return int32(res) >= 0 // 返回图标序号；-1 表示空白处
}
