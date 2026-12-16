// SPDX-License-Identifier: Unlicense OR MIT

package app

// Hooks shared by ccdesk's platform patches (os_wayland.go, os_windows.go).
// Declared here so they exist on every platform. ccdesk patch.

// RichClipboardMime is a pseudo mime type: the data is HTML + "\x00" + plain text,
// and both are offered on the clipboard (ccdesk patch).
const RichClipboardMime = "application/x-ccdesk-rich"

// TouchpadScrollScale multiplies smooth (trackpad) scrolling (ccdesk patch).
var TouchpadScrollScale float32 = 1

// ExternalDragHook is called when an external drag with acceptable data enters
// (true) or leaves/finishes (false) a window. ccdesk patch.
var ExternalDragHook func(active bool)

// ExternalDropHook receives data dropped from another application. It is called
// from a background goroutine. ccdesk patch.
var ExternalDropHook func(mimeType string, data []byte)
