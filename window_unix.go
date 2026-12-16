//go:build !windows

package main

import (
	"gioui.org/io/event"
	"gioui.org/unit"
)

// platformFrame runs after each frame with the active palette (Windows styles
// its title bar to match).
func platformFrame(p Palette) {}

// platformExit runs just before ccdesk exits.
func platformExit() {}

// normalizeDrop converts dropped data to a form handleDrop takes (Windows only).
func normalizeDrop(mime string, data []byte) (string, []byte) { return mime, data }

// initialWindowSize is the size of a new window.
func initialWindowSize() (w, h unit.Dp) { return 1400, 950 }

// platformEvent sees window events the main loop doesn't handle itself (Windows uses it).
func platformEvent(e event.Event) {}
