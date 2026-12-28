package main

// Row layouts for the sidebar's account buttons and filter chips, which have to
// fit any number of accounts with names of any length.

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

// fillRows splits buttons into rows that fill maxW exactly. natural holds the
// width each one needs. A row's buttons are equally wide when they all fit that
// way; otherwise each gets its natural width plus an equal share of the rest.
func fillRows(natural []int, maxW, gap int) [][]int {
	var rows [][]int
	for len(natural) > 0 {
		n, sum := 1, natural[0]
		for n < len(natural) && sum+gap*n+natural[n] <= maxW {
			sum += natural[n]
			n++
		}
		avail := maxW - gap*(n-1)
		equal := true
		for _, w := range natural[:n] {
			equal = equal && w <= avail/n
		}
		row := make([]int, n)
		left := avail
		for i := range row {
			row[i] = avail / n
			if !equal {
				row[i] = natural[i] + (avail-sum)/n
			}
			if i == n-1 {
				row[i] = left // the rounding remainder
			}
			left -= row[i]
		}
		rows = append(rows, row)
		natural = natural[n:]
	}
	return rows
}
