package main

// The native window: its handle (from Gio's Win32ViewEvent), its Windows 11
// styling (dark title bar, Mica, rounded corners) and notifications.

import (
	"sync"
	"sync/atomic"
	"unsafe"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/unit"
	"golang.org/x/sys/windows"
)

var (
	mainHWND             atomic.Uintptr
	user32w              = windows.NewLazySystemDLL("user32.dll")
	dwmapi               = windows.NewLazySystemDLL("dwmapi.dll")
	procFlashWindow      = user32w.NewProc("FlashWindowEx")
	procSystemParamsInfo = user32w.NewProc("SystemParametersInfoW")
	procGetDpiForSystem  = user32w.NewProc("GetDpiForSystem")
	procDwmSetAttr       = dwmapi.NewProc("DwmSetWindowAttribute")
)

// initialWindowSize is 1400×950, shrunk to 90 % of the desktop's work area
// (the screen minus the taskbar) on smaller screens.
func initialWindowSize() (w, h unit.Dp) {
	w, h = 1400, 950
	var r struct{ left, top, right, bottom int32 }
	const spiGetWorkArea = 0x0030
	if ok, _, _ := procSystemParamsInfo.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0); ok == 0 {
		return
	}
	dpi := uintptr(96)
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d != 0 {
			dpi = d
		}
	}
	toDp := func(px int32) unit.Dp { return unit.Dp(float32(px) * 96 / float32(dpi) * 0.9) }
	return min(w, toDp(r.right-r.left)), min(h, toDp(r.bottom-r.top))
}

// platformEvent records the window handle when Gio creates (or destroys) the window.
func platformEvent(e event.Event) {
	if v, ok := e.(app.Win32ViewEvent); ok {
		mainHWND.Store(v.HWND)
		styled.Lock()
		styled.hwnd = 0 // restyle the new window on its first frame
		styled.Unlock()
	}
}

// DWM window attributes (dwmapi.h).
const (
	dwmwaUseImmersiveDarkMode   = 20 // Windows 10 20H1+
	dwmwaWindowCornerPreference = 33 // Windows 11
	dwmwaSystemBackdropType     = 38 // Windows 11 22H2+
	dwmwcpRound                 = 2
	dwmsbtMainWindow            = 2 // Mica
)

var styled struct {
	sync.Mutex
	hwnd uintptr
	dark bool
}

func dwmSet(hwnd uintptr, attr uint32, v uint32) {
	procDwmSetAttr.Call(hwnd, uintptr(attr), uintptr(unsafe.Pointer(&v)), 4)
}

// platformFrame styles the window once it exists and again whenever the
// palette switches between light and dark: a title bar that follows the
// theme, Mica behind it, and rounded corners. Older Windows versions ignore
// the attributes they don't know.
func platformFrame(p Palette) {
	h := mainHWND.Load()
	if h == 0 || procDwmSetAttr.Find() != nil {
		return
	}
	styled.Lock()
	defer styled.Unlock()
	if styled.hwnd == h && styled.dark == p.Dark {
		return
	}
	if styled.hwnd != h {
		dwmSet(h, dwmwaWindowCornerPreference, dwmwcpRound)
		dwmSet(h, dwmwaSystemBackdropType, dwmsbtMainWindow)
	}
	dark := uint32(0)
	if p.Dark {
		dark = 1
	}
	dwmSet(h, dwmwaUseImmersiveDarkMode, dark)
	styled.hwnd, styled.dark = h, p.Dark
}

// desktopNotify shows a Windows notification (see notify_windows.go) and
// flashes the taskbar button until ccdesk is brought to the front.
func desktopNotify(title, body string) {
	h := mainHWND.Load()
	if h == 0 {
		return
	}
	showToast(title, body)
	const flashwTray, flashwTimerNoFG = 0x2, 0xC
	type flashInfo struct {
		size  uint32
		hwnd  uintptr
		flags uint32
		_     uint32 // uCount
		_     uint32 // dwTimeout
	}
	fi := flashInfo{hwnd: h, flags: flashwTray | flashwTimerNoFG}
	fi.size = uint32(unsafe.Sizeof(fi))
	procFlashWindow.Call(uintptr(unsafe.Pointer(&fi)))
}

// platformExit removes the notification-area icon, if one is showing.
func platformExit() { removeToastIcon() }
