// SPDX-License-Identifier: Unlicense OR MIT

package app

// ccdesk patch: Windows clipboard extras (HTML alongside plain text) and
// drag-and-drop from other applications.

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"
	"syscall"
	"unsafe"

	gowindows "golang.org/x/sys/windows"

	"gioui.org/app/internal/windows"
)

var (
	ccUser32                   = gowindows.NewLazySystemDLL("user32.dll")
	ccRegisterClipboardFormatW = ccUser32.NewProc("RegisterClipboardFormatW")
	ccSetClipboardData         = ccUser32.NewProc("SetClipboardData")
)

// registerClipboardFormat returns the id of a named clipboard format.
func registerClipboardFormat(name string) uint32 {
	p, _ := gowindows.UTF16PtrFromString(name)
	r, _, _ := ccRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
	return uint32(r)
}

// cfHTML wraps an HTML fragment in the "HTML Format" header Windows apps expect.
func cfHTML(fragment []byte) []byte {
	const hdr = "Version:0.9\r\nStartHTML:%010d\r\nEndHTML:%010d\r\nStartFragment:%010d\r\nEndFragment:%010d\r\n"
	const pre = "<html><body>\r\n<!--StartFragment-->"
	const post = "<!--EndFragment-->\r\n</body></html>"
	hlen := len(fmt.Sprintf(hdr, 0, 0, 0, 0))
	startFrag := hlen + len(pre)
	endFrag := startFrag + len(fragment)
	end := endFrag + len(post)
	var b bytes.Buffer
	fmt.Fprintf(&b, hdr, hlen, end, startFrag, endFrag)
	b.WriteString(pre)
	b.Write(fragment)
	b.WriteString(post)
	b.WriteByte(0)
	return b.Bytes()
}

// globalBytes copies b into a movable global memory block for SetClipboardData.
func globalBytes(b []byte) (gowindows.Handle, error) {
	mem, err := windows.GlobalAlloc(len(b))
	if err != nil {
		return 0, err
	}
	ptr, err := windows.GlobalLock(mem)
	if err != nil {
		windows.GlobalFree(mem)
		return 0, err
	}
	copy(unsafe.Slice((*byte)(ptr), len(b)), b)
	windows.GlobalUnlock(mem)
	return mem, nil
}

// writeRichClipboard offers HTML ("HTML Format") and Unicode text. data is
// HTML + "\x00" + plain text (see RichClipboardMime).
func (w *window) writeRichClipboard(data []byte) {
	html, plain := []byte(nil), data
	if i := bytes.IndexByte(data, 0); i >= 0 {
		html, plain = data[:i], data[i+1:]
	}
	// writeClipboard opens, empties, sets the text and closes the clipboard.
	if err := w.writeClipboard(string(plain)); err != nil || len(html) == 0 {
		return
	}
	if err := windows.OpenClipboard(w.hwnd); err != nil {
		return
	}
	defer windows.CloseClipboard()
	f := registerClipboardFormat("HTML Format")
	if f == 0 {
		return
	}
	mem, err := globalBytes(cfHTML(html))
	if err != nil {
		return
	}
	if r, _, _ := ccSetClipboardData.Call(uintptr(f), uintptr(mem)); r == 0 {
		windows.GlobalFree(mem)
	}
}

// ---- External drag-and-drop (ccdesk patch) ----
//
// An OLE IDropTarget on the window, the Windows counterpart of the Wayland
// data-device code in os_wayland.go. It accepts, in order of preference:
// files (CF_HDROP, delivered as text/uri-list), PNG data, bitmaps (packed DIB,
// delivered as image/x-dib for the app to convert), an image held as a virtual
// file (FileGroupDescriptorW + FileContents: what browsers offer for a dragged
// picture) and Unicode text.

var (
	ccOle32            = gowindows.NewLazySystemDLL("ole32.dll")
	ccShell32          = gowindows.NewLazySystemDLL("shell32.dll")
	ccKernel32         = gowindows.NewLazySystemDLL("kernel32.dll")
	ccOleInitialize    = ccOle32.NewProc("OleInitialize")
	ccRegisterDragDrop = ccOle32.NewProc("RegisterDragDrop")
	ccReleaseStgMedium = ccOle32.NewProc("ReleaseStgMedium")
	ccDragQueryFileW   = ccShell32.NewProc("DragQueryFileW")
	ccGlobalLock       = ccKernel32.NewProc("GlobalLock")
	ccGlobalUnlock     = ccKernel32.NewProc("GlobalUnlock")
	ccGlobalSize       = ccKernel32.NewProc("GlobalSize")
)

const (
	dropEffectNone  = 0
	dropEffectCopy  = 1
	cfUnicodeText   = 13
	cfDIB           = 8
	cfHDROP         = 15
	tymedHGlobal    = 1
	tymedIStream    = 4
	dvAspectContent = 1
)

// formatEtc and stgMedium mirror FORMATETC and STGMEDIUM (64-bit layout).
type formatEtc struct {
	cfFormat uint16
	ptd      uintptr
	aspect   uint32
	lindex   int32
	tymed    uint32
}

type stgMedium struct {
	tymed          uint32
	hGlobal        uintptr
	pUnkForRelease uintptr
}

// dropTarget is a COM object: its first field points at the vtable.
type dropTarget struct {
	vtbl   *dropTargetVtbl
	effect uint32 // what DragEnter decided, repeated by DragOver
}

type dropTargetVtbl struct {
	QueryInterface, AddRef, Release, DragEnter, DragOver, DragLeave, Drop uintptr
}

var (
	dropVtbl    *dropTargetVtbl
	dropTargets []*dropTarget // keeps registered targets alive (the GC must not free them)
	// dropEvents delivers hook calls in order on one goroutine, off the
	// window thread: the hooks take the app's lock, which the frame loop holds
	// while it may be waiting on this thread.
	dropEvents = make(chan func(), 16)
)

var (
	iidIUnknown    = gowindows.GUID{Data1: 0x00000000, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIDropTarget = gowindows.GUID{Data1: 0x00000122, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

func initDropVtbl() {
	dropVtbl = &dropTargetVtbl{
		QueryInterface: gowindows.NewCallback(func(this, riid, ppv uintptr) uintptr {
			if g := *(*gowindows.GUID)(ccPtr(riid)); g == iidIUnknown || g == iidIDropTarget {
				*(*uintptr)(ccPtr(ppv)) = this
				return 0
			}
			*(*uintptr)(ccPtr(ppv)) = 0
			return 0x80004002 // E_NOINTERFACE
		}),
		AddRef:  gowindows.NewCallback(func(this uintptr) uintptr { return 1 }),
		Release: gowindows.NewCallback(func(this uintptr) uintptr { return 1 }),
		DragEnter: gowindows.NewCallback(func(this, dataObj, keyState, pt, effect uintptr) uintptr {
			t := (*dropTarget)(ccPtr(this))
			t.effect = dropEffectNone
			if acceptableData(dataObj) {
				t.effect = dropEffectCopy
				dropEvents <- func() {
					if ExternalDragHook != nil {
						ExternalDragHook(true)
					}
				}
			}
			*(*uint32)(ccPtr(effect)) = t.effect
			return 0
		}),
		DragOver: gowindows.NewCallback(func(this, keyState, pt, effect uintptr) uintptr {
			*(*uint32)(ccPtr(effect)) = (*dropTarget)(ccPtr(this)).effect
			return 0
		}),
		DragLeave: gowindows.NewCallback(func(this uintptr) uintptr {
			if (*dropTarget)(ccPtr(this)).effect != dropEffectNone {
				dropEvents <- func() {
					if ExternalDragHook != nil {
						ExternalDragHook(false)
					}
				}
			}
			return 0
		}),
		Drop: gowindows.NewCallback(func(this, dataObj, keyState, pt, effect uintptr) uintptr {
			t := (*dropTarget)(ccPtr(this))
			mime, data := readDropData(dataObj)
			if t.effect != dropEffectNone {
				dropEvents <- func() {
					if ExternalDragHook != nil {
						ExternalDragHook(false)
					}
					if ExternalDropHook != nil && len(data) > 0 {
						ExternalDropHook(mime, data)
					}
				}
			}
			*(*uint32)(ccPtr(effect)) = t.effect
			return 0
		}),
	}
	go func() {
		for f := range dropEvents {
			f()
		}
	}()
}

// ccPtr turns an address handed over by Windows into a pointer. It points at
// memory the Go GC doesn't move (OLE's, or our pinned globals).
func ccPtr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// registerDropTarget makes hwnd accept drops. It must run on the window's thread.
func registerDropTarget(hwnd gowindows.Handle) {
	if dropVtbl == nil {
		initDropVtbl()
	}
	ccOleInitialize.Call(0) // S_FALSE (already initialized) is fine too
	t := &dropTarget{vtbl: dropVtbl}
	if r, _, _ := ccRegisterDragDrop.Call(uintptr(hwnd), uintptr(unsafe.Pointer(t))); r == 0 {
		dropTargets = append(dropTargets, t)
	}
}

// dataObjCall calls method i of an IDataObject's vtable.
func dataObjCall(obj uintptr, i int, args ...uintptr) uintptr {
	vtbl := *(*[12]uintptr)(ccPtr(*(*uintptr)(ccPtr(obj))))
	r, _, _ := syscall.SyscallN(vtbl[i], append([]uintptr{obj}, args...)...)
	return r
}

const (
	idataGetData      = 3
	idataQueryGetData = 5
)

func fmtEtc(f uint16) formatEtc {
	return formatEtc{cfFormat: f, aspect: dvAspectContent, lindex: -1, tymed: tymedHGlobal}
}

// dropFormats lists the formats we take, best first.
func dropFormats() []uint16 {
	return []uint16{cfHDROP, uint16(registerClipboardFormat("PNG")), cfDIB,
		uint16(registerClipboardFormat("FileGroupDescriptorW")), cfUnicodeText}
}

func acceptableData(obj uintptr) bool {
	for _, f := range dropFormats() {
		fe := fmtEtc(f)
		if f != 0 && dataObjCall(obj, idataQueryGetData, uintptr(unsafe.Pointer(&fe))) == 0 {
			return true
		}
	}
	return false
}

// readDropData fetches the best format a dropped data object offers.
func readDropData(obj uintptr) (mime string, data []byte) {
	png := uint16(registerClipboardFormat("PNG"))
	fgd := uint16(registerClipboardFormat("FileGroupDescriptorW"))
	for _, f := range dropFormats() {
		if f == 0 {
			continue
		}
		if f == fgd {
			if mime, data = virtualImage(obj, fgd); len(data) > 0 {
				return mime, data
			}
			continue
		}
		fe := fmtEtc(f)
		var m stgMedium
		if dataObjCall(obj, idataGetData, uintptr(unsafe.Pointer(&fe)), uintptr(unsafe.Pointer(&m))) != 0 {
			continue
		}
		if m.tymed == tymedHGlobal && m.hGlobal != 0 {
			switch f {
			case cfHDROP:
				mime, data = "text/uri-list", []byte(fileURIList(m.hGlobal))
			case png:
				mime, data = "image/png", globalData(m.hGlobal)
			case cfDIB:
				mime, data = "image/x-dib", globalData(m.hGlobal)
			case cfUnicodeText:
				b := globalData(m.hGlobal)
				u := unsafe.Slice((*uint16)(unsafe.Pointer(unsafe.SliceData(b))), len(b)/2)
				mime, data = "text/plain;charset=utf-8", []byte(gowindows.UTF16ToString(u))
			}
		}
		ccReleaseStgMedium.Call(uintptr(unsafe.Pointer(&m)))
		if len(data) > 0 {
			return mime, data
		}
	}
	return "", nil
}

// globalData copies a global memory block.
func globalData(h uintptr) []byte {
	n, _, _ := ccGlobalSize.Call(h)
	p, _, _ := ccGlobalLock.Call(h)
	if p == 0 {
		return nil
	}
	defer ccGlobalUnlock.Call(h)
	return bytes.Clone(unsafe.Slice((*byte)(ccPtr(p)), n))
}

// fileURIList turns an HDROP into a text/uri-list of file:// URIs, the form
// the Wayland code delivers: C:\a b.png → file:///C:/a%20b.png,
// \\server\share\x → file://server/share/x.
func fileURIList(hdrop uintptr) string {
	n, _, _ := ccDragQueryFileW.Call(hdrop, 0xFFFFFFFF, 0, 0)
	var lines []string
	for i := uintptr(0); i < n; i++ {
		l, _, _ := ccDragQueryFileW.Call(hdrop, i, 0, 0)
		buf := make([]uint16, l+1)
		ccDragQueryFileW.Call(hdrop, i, uintptr(unsafe.Pointer(&buf[0])), l+1)
		p := gowindows.UTF16ToString(buf)
		u := url.URL{Scheme: "file"}
		if strings.HasPrefix(p, `\\`) {
			rest := strings.ReplaceAll(p[2:], `\`, "/")
			host, path, _ := strings.Cut(rest, "/")
			u.Host, u.Path = host, "/"+path
		} else {
			u.Path = "/" + strings.ReplaceAll(p, `\`, "/")
		}
		lines = append(lines, u.String())
	}
	return strings.Join(lines, "\r\n")
}

// virtualImage reads the first image among the virtual files a drag offers
// (FileGroupDescriptorW names them, FileContents with lindex = n holds file n).
// Its type comes from the data's own signature, not the file name.
func virtualImage(obj uintptr, fgd uint16) (mime string, data []byte) {
	fe := fmtEtc(fgd)
	var m stgMedium
	if dataObjCall(obj, idataGetData, uintptr(unsafe.Pointer(&fe)), uintptr(unsafe.Pointer(&m))) != 0 {
		return "", nil
	}
	var desc []byte
	if m.tymed == tymedHGlobal && m.hGlobal != 0 {
		desc = globalData(m.hGlobal)
	}
	ccReleaseStgMedium.Call(uintptr(unsafe.Pointer(&m)))
	if len(desc) < 4 {
		return "", nil
	}
	// FILEGROUPDESCRIPTORW: a count, then 592-byte FILEDESCRIPTORW entries.
	const entry = 592
	n := int(*(*uint32)(unsafe.Pointer(&desc[0])))
	contents := uint16(registerClipboardFormat("FileContents"))
	for i := 0; i < n && i < 16 && 4+(i+1)*entry <= len(desc); i++ {
		fc := formatEtc{cfFormat: contents, aspect: dvAspectContent, lindex: int32(i), tymed: tymedHGlobal | tymedIStream}
		var cm stgMedium
		if dataObjCall(obj, idataGetData, uintptr(unsafe.Pointer(&fc)), uintptr(unsafe.Pointer(&cm))) != 0 {
			continue
		}
		var b []byte
		switch cm.tymed {
		case tymedHGlobal:
			b = globalData(cm.hGlobal)
		case tymedIStream:
			b = readStream(cm.hGlobal) // the union holds the IStream pointer
		}
		ccReleaseStgMedium.Call(uintptr(unsafe.Pointer(&cm)))
		if t := sniffImage(b); t != "" {
			return t, b
		}
	}
	return "", nil
}

// readStream reads an IStream to the end (at most 64 MB).
func readStream(stream uintptr) []byte {
	if stream == 0 {
		return nil
	}
	read := (*[4]uintptr)(ccPtr(*(*uintptr)(ccPtr(stream))))[3] // QueryInterface, AddRef, Release, Read
	var out []byte
	buf := make([]byte, 64<<10)
	for len(out) < 64<<20 {
		var got uint32
		hr, _, _ := syscall.SyscallN(read, stream, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&got)))
		out = append(out, buf[:got]...)
		if hr != 0 || got == 0 { // S_FALSE or an error: end of stream
			break
		}
	}
	return out
}

// sniffImage names an image format Claude accepts from its first bytes.
func sniffImage(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "image/gif"
	case len(b) >= 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return "image/webp"
	}
	return ""
}
