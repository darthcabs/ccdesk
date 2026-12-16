package main

// Win32 clipboard for images and copied files (Gio's own clipboard is text-only;
// rich HTML copies go through the Gio patch in third_party/gio/app/ccdesk_windows.go).

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                         = windows.NewLazySystemDLL("user32.dll")
	kernel32                       = windows.NewLazySystemDLL("kernel32.dll")
	shell32                        = windows.NewLazySystemDLL("shell32.dll")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procRegisterClipboardFormatW   = user32.NewProc("RegisterClipboardFormatW")
	procGlobalAlloc                = kernel32.NewProc("GlobalAlloc")
	procGlobalFree                 = kernel32.NewProc("GlobalFree")
	procGlobalLock                 = kernel32.NewProc("GlobalLock")
	procGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	procGlobalSize                 = kernel32.NewProc("GlobalSize")
	procDragQueryFileW             = shell32.NewProc("DragQueryFileW")
)

const (
	cfUnicodeText = 13
	cfDIB         = 8
	cfDIBV5       = 17
	cfHDROP       = 15
	gmemMoveable  = 0x0002
)

var imageExts = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp",
}

func registerFormat(name string) uintptr {
	p, _ := windows.UTF16PtrFromString(name)
	r, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
	return r
}

// withClipboard opens the clipboard on a locked OS thread (another app may hold
// it for a moment, so retry briefly), runs f and closes it again.
func withClipboard(f func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deadline := time.Now().Add(time.Second)
	for {
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("clipboard is busy")
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer procCloseClipboard.Call()
	return f()
}

func formatAvailable(f uintptr) bool {
	r, _, _ := procIsClipboardFormatAvailable.Call(f)
	return r != 0
}

// clipData copies a clipboard format's global memory (clipboard must be open).
func clipData(f uintptr) []byte {
	h, _, _ := procGetClipboardData.Call(f)
	if h == 0 {
		return nil
	}
	n, _, _ := procGlobalSize.Call(h)
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return nil
	}
	defer procGlobalUnlock.Call(h)
	return bytes.Clone(unsafe.Slice((*byte)(sysPtr(p)), n))
}

// setClipData puts b on the clipboard as format f (clipboard must be open and emptied).
func setClipData(f uintptr, b []byte) error {
	h, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(b)))
	if h == 0 {
		return err
	}
	p, _, err := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return err
	}
	copy(unsafe.Slice((*byte)(sysPtr(p)), len(b)), b)
	procGlobalUnlock.Call(h)
	if r, _, err := procSetClipboardData.Call(f, h); r == 0 {
		procGlobalFree.Call(h)
		return err
	}
	return nil
}

// sysPtr turns an address returned by a Windows call (GlobalLock) into a
// pointer. The memory belongs to Windows, not the Go heap, so the GC never
// moves it; going through a variable keeps go vet's uintptr check quiet.
func sysPtr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// droppedFiles reads a CF_HDROP file list (clipboard must be open).
func droppedFiles() []string {
	h, _, _ := procGetClipboardData.Call(cfHDROP)
	if h == 0 {
		return nil
	}
	return hdropFiles(h)
}

// hdropFiles lists the paths in an HDROP handle.
func hdropFiles(h uintptr) []string {
	n, _, _ := procDragQueryFileW.Call(h, 0xFFFFFFFF, 0, 0)
	var out []string
	for i := uintptr(0); i < n; i++ {
		l, _, _ := procDragQueryFileW.Call(h, i, 0, 0)
		buf := make([]uint16, l+1)
		procDragQueryFileW.Call(h, i, uintptr(unsafe.Pointer(&buf[0])), l+1)
		out = append(out, windows.UTF16ToString(buf))
	}
	return out
}

// clipboardImage returns an image from the clipboard, if it holds one: PNG data
// (browsers, Snipping Tool), a bitmap (Print Screen, most apps), or a copied
// image file from Explorer.
func clipboardImage() (mime string, data []byte, ok bool) {
	withClipboard(func() error {
		if f := registerFormat("PNG"); f != 0 && formatAvailable(f) {
			if b := clipData(f); len(b) > 0 {
				mime, data, ok = "image/png", b, true
				return nil
			}
		}
		for _, f := range []uintptr{cfDIBV5, cfDIB} {
			if !formatAvailable(f) {
				continue
			}
			if img, err := decodeDIB(clipData(f)); err == nil {
				var buf bytes.Buffer
				if png.Encode(&buf, img) == nil {
					mime, data, ok = "image/png", buf.Bytes(), true
					return nil
				}
			}
		}
		if formatAvailable(cfHDROP) {
			for _, p := range droppedFiles() {
				if m, isImg := imageExts[strings.ToLower(filepath.Ext(p))]; isImg {
					if b, err := os.ReadFile(p); err == nil {
						mime, data, ok = m, b, true
						return nil
					}
				}
			}
		}
		return nil
	})
	return
}

// clipboardFiles lists files copied in Explorer that aren't images, so a paste
// can insert their paths (Explorer puts no text on the clipboard for them).
func clipboardFiles() []string {
	var out []string
	withClipboard(func() error {
		if !formatAvailable(cfHDROP) {
			return nil
		}
		for _, p := range droppedFiles() {
			if _, isImg := imageExts[strings.ToLower(filepath.Ext(p))]; !isImg {
				out = append(out, p)
			}
		}
		return nil
	})
	return out
}

// decodeDIB decodes a packed DIB (BITMAPINFOHEADER or V5 header followed by
// pixels) with 24 or 32 bits per pixel, the forms the clipboard hands out.
func decodeDIB(b []byte) (image.Image, error) {
	if len(b) < 40 {
		return nil, errors.New("short DIB")
	}
	le := binary.LittleEndian
	hdr := int(le.Uint32(b[0:]))
	w := int(int32(le.Uint32(b[4:])))
	h := int(int32(le.Uint32(b[8:])))
	bpp := int(le.Uint16(b[14:]))
	comp := le.Uint32(b[16:])
	if w <= 0 || h == 0 || (bpp != 24 && bpp != 32) || (comp != 0 && comp != 3) || hdr < 40 || hdr > len(b) {
		return nil, errors.New("unsupported DIB")
	}
	topDown := h < 0
	if topDown {
		h = -h
	}
	off := hdr
	if comp == 3 && hdr == 40 {
		off += 12 // BI_BITFIELDS masks follow a plain BITMAPINFOHEADER
	}
	// Alpha is only meaningful in a V5 header with an alpha mask; plain 32-bit
	// DIBs usually leave it zero.
	useAlpha := bpp == 32 && hdr >= 108 && le.Uint32(b[52:]) != 0
	stride := (w*bpp/8 + 3) &^ 3
	if off+stride*h > len(b) {
		return nil, errors.New("truncated DIB")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	allZeroAlpha := true
	for y := 0; y < h; y++ {
		sy := h - 1 - y
		if topDown {
			sy = y
		}
		row := b[off+sy*stride:]
		for x := 0; x < w; x++ {
			px := row[x*bpp/8:]
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = px[2], px[1], px[0]
			img.Pix[i+3] = 0xff
			if useAlpha {
				img.Pix[i+3] = px[3]
				if px[3] != 0 {
					allZeroAlpha = false
				}
			}
		}
	}
	if useAlpha && allZeroAlpha { // alpha mask declared but unused: opaque
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 0xff
		}
	}
	return img, nil
}

// normalizeDrop converts a dropped bitmap (packed DIB, which Gio delivers as
// image/x-dib) to PNG, a format Claude accepts.
func normalizeDrop(mime string, data []byte) (string, []byte) {
	if mime != "image/x-dib" {
		return mime, data
	}
	img, err := decodeDIB(data)
	if err != nil {
		return "", nil
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return "", nil
	}
	return "image/png", buf.Bytes()
}

// encodeDIB packs an image as a bottom-up 32-bit BI_RGB DIB.
func encodeDIB(src image.Image) []byte {
	r := src.Bounds()
	img := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(img, img.Bounds(), src, r.Min, draw.Src)
	w, h := r.Dx(), r.Dy()
	b := make([]byte, 40+w*h*4)
	le := binary.LittleEndian
	le.PutUint32(b[0:], 40)
	le.PutUint32(b[4:], uint32(w))
	le.PutUint32(b[8:], uint32(h))
	le.PutUint16(b[12:], 1)
	le.PutUint16(b[14:], 32)
	le.PutUint32(b[20:], uint32(w*h*4))
	for y := 0; y < h; y++ {
		row := b[40+(h-1-y)*w*4:]
		for x := 0; x < w; x++ {
			i := img.PixOffset(x, y)
			row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = img.Pix[i+2], img.Pix[i+1], img.Pix[i], img.Pix[i+3]
		}
	}
	return b
}

// copyImage puts an image on the clipboard as PNG (keeps transparency, for
// apps that read it) and as a bitmap (for everything else).
func copyImage(mime string, data []byte) error {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	pngData := data
	if mime != "image/png" {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return err
		}
		pngData = buf.Bytes()
	}
	return withClipboard(func() error {
		procEmptyClipboard.Call()
		if f := registerFormat("PNG"); f != 0 {
			setClipData(f, pngData)
		}
		return setClipData(cfDIB, encodeDIB(img))
	})
}

func copyText(s string) error {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return err
	}
	b := unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2)
	return withClipboard(func() error {
		procEmptyClipboard.Call()
		return setClipData(cfUnicodeText, b)
	})
}
