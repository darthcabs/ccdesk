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
	maxW := gtx.Constraints.Max.X
	x, y, rowH, w := 0, 0, 0, 0
	for _, it := range items {
		g := gtx
		g.Constraints.Min = image.Point{}
		m := op.Record(gtx.Ops)
		d := it(g)
		call := m.Stop()
		if x > 0 && x+d.Size.X > maxW {
			x, y, rowH = 0, y+rowH+gap, 0
		}
		off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
		w = max(w, x+d.Size.X)
		x += d.Size.X + gap
		rowH = max(rowH, d.Size.Y)
	}
	return D{Size: image.Pt(w, y+rowH)}
}
