package main

// Row layout for a message box's option menus, which wrap in a narrow window.

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
)

// wrapRow lays out widgets left to right, starting a new line when the next
// one doesn't fit in the available width.
func wrapRow(gtx C, hgap, vgap int, kids []layout.Widget, placed func(i int, pos image.Point)) D {
	maxW := gtx.Constraints.Max.X
	x, y, lineH, w := 0, 0, 0, 0
	for i, k := range kids {
		g := gtx
		g.Constraints.Min = image.Point{}
		m := op.Record(gtx.Ops)
		d := k(g)
		call := m.Stop()
		if x > 0 && x+d.Size.X > maxW {
			x, y, lineH = 0, y+lineH+vgap, 0
		}
		off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
		if placed != nil {
			placed(i, image.Pt(x, y))
		}
		x += d.Size.X + hgap
		w = max(w, x-hgap)
		lineH = max(lineH, d.Size.Y)
	}
	return D{Size: image.Pt(w, y+lineH)}
}
