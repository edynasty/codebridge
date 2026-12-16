//go:build windows

package main

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procFindWindowW         = user32.NewProc("FindWindowW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procMessageBoxW         = user32.NewProc("MessageBoxW")

	dwmapi                    = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	swRestore                         = 9
	mbOK                              = 0x00000000
	mbIconInformation                 = 0x00000040
	dwmwaUseImmersiveDarkMode         = 20
	dwmwaUseImmersiveDarkModeOldWin10 = 19
)

func acquireSingleInstance(windowTitle string) (func(), bool) {
	name, err := windows.UTF16PtrFromString(`Local\CodeBridgeDesktopSingleton`)
	if err != nil {
		return func() {}, false
	}
	h, err := windows.CreateMutex(nil, false, name)
	if h == 0 {
		return func() {}, false
	}
	if err == windows.ERROR_ALREADY_EXISTS {
		_ = windows.CloseHandle(h)
		if titlePtr, terr := windows.UTF16PtrFromString(windowTitle); terr == nil {
			hwnd, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(titlePtr)))
			if hwnd != 0 {
				_, _, _ = procShowWindow.Call(hwnd, swRestore)
				_, _, _ = procSetForegroundWindow.Call(hwnd)
			}
		}
		return func() {}, true
	}
	return func() {
		_ = windows.CloseHandle(h)
	}, false
}

func enableDarkTitleBar(hwnd unsafe.Pointer) {
	if hwnd == nil {
		return
	}
	var enabled int32 = 1
	r, _, _ := procDwmSetWindowAttribute.Call(
		uintptr(hwnd),
		uintptr(dwmwaUseImmersiveDarkMode),
		uintptr(unsafe.Pointer(&enabled)),
		unsafe.Sizeof(enabled),
	)
	if r != 0 {
		_, _, _ = procDwmSetWindowAttribute.Call(
			uintptr(hwnd),
			uintptr(dwmwaUseImmersiveDarkModeOldWin10),
			uintptr(unsafe.Pointer(&enabled)),
			unsafe.Sizeof(enabled),
		)
	}
}

func showInfoMessageBox(title, body string) {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	bPtr, _ := syscall.UTF16PtrFromString(body)
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(bPtr)), uintptr(unsafe.Pointer(tPtr)), mbOK|mbIconInformation)
}
