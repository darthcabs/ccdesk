package main

// Resizable sidebar: drag its right edge; double-click the edge for the default
// width. The width is saved as sidebar_width when the drag ends.

import (
	"image"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/op/clip"
	"gioui.org/unit"
)

const (
	sideDefault = 330 // dp
	sideMin     = 240
	sideMax     = 640
	convMin     = 480 // what the conversation keeps beside the sidebar
)

type sideResize struct {
	dragging bool
	hovered  bool
	moved    bool
	grab     float32 // pointer's distance from the edge when the drag began (px)
	pressAt  time.Duration
}

// clampSide limits a sidebar width (dp) to what fits a window of width win (dp).
// In a narrow window the sidebar floats, so it only leaves room to click beside it.
func clampSide(w, win float32, narrow bool) float32 {
	if w <= 0 {
		w = sideDefault
	}
	room := win - convMin
	if narrow {
		room = win - 60
	}
	return max(min(w, sideMax, room), min(sideMin, max(room, 0)))
}

// updateSideWidth handles the edge's pointer events and sets u.sideW (px) for
// this frame. Called before the sidebar is laid out, with the whole window's
// width in gtx.Constraints.Max.
func (u *UI) updateSideWidth(gtx C) {
	r := &u.sideResize
	cfg := &u.app.cfg
	win := float32(gtx.Metric.PxToDp(gtx.Constraints.Max.X))
	if n := len(u.panes) * paneMin; !u.narrow && win-sideMin >= float32(n) {
		win -= float32(max(n-convMin, 0)) // leave every pane its room
	}
	width := func() int { return gtx.Dp(unit.Dp(clampSide(cfg.SidebarWidth, win, u.narrow))) }
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: r,
			Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Enter:
			r.hovered = true
		case pointer.Leave:
			r.hovered = false
		case pointer.Press:
			if e.Source == pointer.Mouse && e.Buttons != pointer.ButtonPrimary {
				continue
			}
			if r.pressAt > 0 && e.Time-r.pressAt < 400*time.Millisecond { // double-click
				r.pressAt, r.dragging = 0, false
				cfg.SidebarWidth = 0
				saveConfig(*cfg)
				continue
			}
			r.pressAt = e.Time
			r.dragging, r.moved = true, false
			r.grab = e.Position.X - float32(width())
		case pointer.Drag:
			if !r.dragging {
				continue
			}
			if px := int(e.Position.X - r.grab); r.moved || px != width() {
				r.moved = true
				r.pressAt = 0 // a drag isn't the first half of a double-click
				cfg.SidebarWidth = clampSide(max(1, float32(gtx.Metric.PxToDp(px))), win, u.narrow)
			}
		case pointer.Release, pointer.Cancel:
			if r.dragging && r.moved {
				saveConfig(*cfg)
			}
			r.dragging = false
		}
	}
	u.sideW = width()
}

// layoutSideEdge adds the drag strip over the sidebar's right edge. It's laid
// out in the window's coordinates, not the edge's, so that positions don't
// shift under the pointer as the edge moves.
func (u *UI) layoutSideEdge(gtx C) {
	r := &u.sideResize
	if r.hovered || r.dragging {
		line := clip.Rect{Min: image.Pt(u.sideW-gtx.Dp(1), 0), Max: image.Pt(u.sideW+gtx.Dp(1), gtx.Constraints.Max.Y)}.Push(gtx.Ops)
		fillRect(gtx, withAlpha(u.p.Accent, 0xb0), gtx.Constraints.Max, 0)
		line.Pop()
	}
	area := image.Rect(u.sideW-gtx.Dp(4), 0, u.sideW+gtx.Dp(4), gtx.Constraints.Max.Y)
	if r.dragging {
		area = image.Rectangle{Max: gtx.Constraints.Max} // keeps the resize cursor while dragging
	}
	defer clip.Rect(area).Push(gtx.Ops).Pop()
	pointer.CursorColResize.Add(gtx.Ops)
	event.Op(gtx.Ops, r)
}
