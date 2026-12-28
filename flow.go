package main

// Row layout for the sidebar's filter chips, which have to fit any number of
// accounts.

import (
	"image"

	"gioui.org/layout"
	"gioui.org/op"
)

// flow lays widgets out left to right at their natural size, wrapping whole
// widgets onto a new row when the next one doesn't fit.
func flow(gtx C, gap int, items []layout.Widget) D {
	return wrapRow(gtx, gap, gap, items)
}

// wrapRow lays out widgets left to right, starting a new line when the next
// one doesn't fit in the available width.
func wrapRow(gtx C, hgap, vgap int, kids []layout.Widget) D {
	maxW := gtx.Constraints.Max.X
	x, y, lineH, w := 0, 0, 0, 0
	for _, k := range kids {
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
		x += d.Size.X + hgap
		w = max(w, x-hgap)
		lineH = max(lineH, d.Size.Y)
	}
	return D{Size: image.Pt(w, y+lineH)}
}
