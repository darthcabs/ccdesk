package main

// Windows notifications. A notification-area balloon (Shell_NotifyIcon with
// NIF_INFO) appears on Windows 10 and 11 as a regular toast, named after the
// executable's version info ("ccdesk"), and honours Do Not Disturb. Unlike a
// WinRT toast it needs no registered app identity, which an unpackaged EXE
// doesn't have. The icon only exists while a notification is up; clicking the
// toast (or the icon) brings ccdesk to the front.

import (
	"log"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32n             = windows.NewLazySystemDLL("shell32.dll")
	procShellNotifyIcon  = shell32n.NewProc("Shell_NotifyIconW")
	procRegisterClassEx  = user32w.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32w.NewProc("CreateWindowExW")
	procDefWindowProc    = user32w.NewProc("DefWindowProcW")
	procGetMessage       = user32w.NewProc("GetMessageW")
	procDispatchMessage  = user32w.NewProc("DispatchMessageW")
	procLoadImage        = user32w.NewProc("LoadImageW")
	procGetSystemMetrics = user32w.NewProc("GetSystemMetrics")
	procIsIconic         = user32w.NewProc("IsIconic")
	procShowWindow       = user32w.NewProc("ShowWindow")
	procSetForeground    = user32w.NewProc("SetForegroundWindow")
)

const (
	nimAdd, nimModify, nimDelete, nimSetVersion = 0, 1, 2, 4
	nifMessage, nifIcon, nifTip, nifInfo        = 0x1, 0x2, 0x4, 0x10
	niifUser, niifLargeIcon, niifRespectQuiet   = 0x4, 0x20, 0x80
	notifyIconVersion4                          = 4
	wmApp                                       = 0x8000
	wmTrayCallback                              = wmApp + 1
	ninSelect, ninBalloonHide                   = 0x400, 0x403
	ninBalloonTimeout, ninBalloonUserClick      = 0x404, 0x405
	wmLButtonUp                                 = 0x202
)

// notifyIconData is NOTIFYICONDATAW (976 bytes on 64-bit Windows).
type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	_                uint32 // dwState
	_                uint32 // dwStateMask
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	_                windows.GUID // guidItem
	hBalloonIcon     uintptr
}

var tray struct {
	sync.Mutex
	once   sync.Once
	hwnd   uintptr // hidden window receiving the icon's callbacks
	shown  bool    // the icon is in the notification area
	small  uintptr // icons from the EXE's resources
	large  uintptr
	failed bool
}

// trayWindow creates (once) the hidden window that receives notification
// callbacks, on a thread of its own that pumps its messages.
func trayWindow() uintptr {
	tray.once.Do(func() {
		if unsafe.Sizeof(notifyIconData{}) != 976 {
			tray.failed = true
			return
		}
		ready := make(chan uintptr)
		go func() {
			runtime.LockOSThread() // the window belongs to this thread
			inst, _ := getModuleHandle()
			name, _ := windows.UTF16PtrFromString("ccdeskTray")
			wc := struct {
				cbSize, style                    uint32
				wndProc                          uintptr
				clsExtra, wndExtra               int32
				instance, icon, cursor, bg, menu uintptr
				className                        *uint16
				iconSm                           uintptr
			}{wndProc: windows.NewCallback(trayProc), instance: inst, className: name}
			wc.cbSize = uint32(unsafe.Sizeof(wc))
			procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
			const hwndMessage = ^uintptr(2) // HWND_MESSAGE (-3): a message-only window
			h, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, inst, 0)
			if h == 0 {
				log.Println("notifications: CreateWindowEx:", err)
			}
			ready <- h
			if h == 0 {
				return
			}
			var msg [48]byte // MSG
			for {
				if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0); int32(r) <= 0 {
					return
				}
				procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg[0])))
			}
		}()
		tray.hwnd = <-ready
		tray.failed = tray.hwnd == 0
		// Icon 1 from the EXE's resources (winres/ccdesk.rc), at the sizes
		// Windows asks for (they follow the display scale).
		inst, _ := getModuleHandle()
		const imageIcon, lrShared, smCxSmIcon, smCySmIcon, smCxIcon, smCyIcon = 1, 0x8000, 49, 50, 11, 12
		metric := func(i uintptr) uintptr { v, _, _ := procGetSystemMetrics.Call(i); return v }
		tray.small, _, _ = procLoadImage.Call(inst, 1, imageIcon, metric(smCxSmIcon), metric(smCySmIcon), lrShared)
		tray.large, _, _ = procLoadImage.Call(inst, 1, imageIcon, metric(smCxIcon)*2, metric(smCyIcon)*2, lrShared)
	})
	return tray.hwnd
}

func getModuleHandle() (uintptr, error) {
	var h windows.Handle
	err := windows.GetModuleHandleEx(0, nil, &h)
	return uintptr(h), err
}

func (d *notifyIconData) base() {
	d.cbSize = uint32(unsafe.Sizeof(*d))
	d.hWnd = tray.hwnd
	d.uID = 1
}

func copyUTF16(dst []uint16, s string) {
	u, _ := windows.UTF16FromString(s)
	if len(u) > len(dst) {
		u = append(u[:len(dst)-2], '…', 0)
	}
	copy(dst, u)
}

// showToast shows title and body as a Windows notification.
func showToast(title, body string) {
	tray.Lock()
	defer tray.Unlock()
	if trayWindow() == 0 || tray.failed {
		return
	}
	var d notifyIconData
	d.base()
	if !tray.shown {
		d.uFlags = nifMessage | nifIcon | nifTip
		d.uCallbackMessage = wmTrayCallback
		d.hIcon = tray.small
		copyUTF16(d.szTip[:], "ccdesk")
		if r, _, err := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&d))); r == 0 {
			log.Println("notifications: NIM_ADD:", err)
			return
		}
		d.uVersion = notifyIconVersion4
		procShellNotifyIcon.Call(nimSetVersion, uintptr(unsafe.Pointer(&d)))
		tray.shown = true
	}
	d = notifyIconData{}
	d.base()
	d.uFlags = nifInfo
	copyUTF16(d.szInfoTitle[:], title)
	copyUTF16(d.szInfo[:], body)
	d.dwInfoFlags = niifUser | niifLargeIcon | niifRespectQuiet
	d.hBalloonIcon = tray.large
	procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&d)))
}

// removeToastIcon takes the icon out of the notification area.
func removeToastIcon() {
	tray.Lock()
	defer tray.Unlock()
	if !tray.shown {
		return
	}
	var d notifyIconData
	d.base()
	procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&d)))
	tray.shown = false
}

// trayProc handles the notification icon's callbacks (NOTIFYICON_VERSION_4:
// the event is in the low word of lParam).
func trayProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if msg == wmTrayCallback {
		switch lParam & 0xFFFF {
		case ninBalloonUserClick, ninSelect, wmLButtonUp:
			go removeToastIcon()
			bringToFront()
		case ninBalloonTimeout, ninBalloonHide:
			go removeToastIcon()
		}
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, wParam, lParam)
	return r
}

// bringToFront restores and activates ccdesk's window. Windows lets us take
// the foreground here because the user just clicked our notification.
func bringToFront() {
	h := mainHWND.Load()
	if h == 0 {
		return
	}
	const swRestore = 9
	if r, _, _ := procIsIconic.Call(h); r != 0 {
		procShowWindow.Call(h, swRestore)
	}
	procSetForeground.Call(h)
}
