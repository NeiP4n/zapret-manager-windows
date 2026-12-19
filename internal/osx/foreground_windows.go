//go:build windows

package osx

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

func ForegroundProcessPath() string {
	u := windows.NewLazySystemDLL("user32.dll")
	hwnd, _, _ := u.NewProc("GetForegroundWindow").Call()
	if hwnd == 0 {
		return ""
	}
	var pid uint32
	u.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	return processImagePath(int(pid))
}
