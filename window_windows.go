//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	dDwmapi                = syscall.NewLazyDLL("dwmapi.dll")
	pDwmSetWindowAttribute = dDwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	dwmwaBorderColor        = 34         // DWMWA_BORDER_COLOR（Windows 11）
	dwmColorNone     uint32 = 0xFFFFFFFE // DWMWA_COLOR_NONE：不绘制边框
)

// hideWindowBorder 去掉系统给窗口画的那一圈细边框。
//
// Windows 11 会给无边框窗口也画一圈 1 像素的边框（颜色随系统设置），在深色背景上很显眼，
// 这不是程序自己画的，所以要用 DWM 属性关掉。先尝试“不画边框”；
// 系统不支持时，退而求其次，把边框颜色设成窗口背景色（fallback 是 0x00BBGGRR 格式）。
// 在 Windows 10 等不支持该属性的系统上调用无副作用。
func hideWindowBorder(title string, fallback uint32) {
	t, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	hwnd, _, _ := pFindWindow.Call(0, uintptr(unsafe.Pointer(t)))
	if hwnd == 0 {
		return
	}
	v := dwmColorNone
	if hr, _, _ := pDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&v)), 4); int32(hr) != 0 {
		c := fallback
		pDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&c)), 4)
	}
}
