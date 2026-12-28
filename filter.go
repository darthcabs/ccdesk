package main

// The session list's account filter: one bar with a segment per account, just
// its color, and a first segment with all the colors together for every account.

import (
	"image"
	"image/color"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
)

const filterH = 26 // dp

// filterDots is how many overlapping dots the first segment shows at most.
const filterDots = 5

func (u *UI) layoutFilter(gtx C) D {
	h := gtx.Dp(filterH)
	m := op.Record(gtx.Ops)
	g := gtx
	g.Constraints.Min = image.Point{}
	d := u.label("Filter:", u.size*0.78, u.p.Dim, false).Layout(g)
	call := m.Stop()
	labelW := d.Size.X + gtx.Dp(8)
	off := op.Offset(image.Pt(0, (h-d.Size.Y)/2)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()

	// beside the label, or under it when that would squeeze the bar too much
	at := image.Pt(labelW, 0)
	if u.filterPad(gtx, gtx.Constraints.Max.X-labelW) < gtx.Dp(5) {
		at = image.Pt(0, h)
	}
	g.Constraints.Max.X -= at.X
	off = op.Offset(at).Push(gtx.Ops)
	b := u.filterBar(g)
	off.Pop()
	return D{Size: at.Add(b.Size)}
}

// filterPad is the room beside the dots of each segment in a bar at most maxW wide.
func (u *UI) filterPad(gtx C, maxW int) int {
	n := len(u.app.accounts)
	dots := gtx.Dp(12) + (min(n, filterDots)-1)*gtx.Dp(7)
	return min((maxW-dots-n*gtx.Dp(12))/(2*(n+1)), gtx.Dp(11))
}

func (u *UI) filterBar(gtx C) D {
	accts := u.app.accounts
	h, dot := gtx.Dp(filterH), gtx.Dp(12)
	step := gtx.Dp(7) // between the first segment's overlapping dots
	pad := max(u.filterPad(gtx, gtx.Constraints.Max.X), gtx.Dp(2))
	some := accts[:min(len(accts), filterDots)]
	dots := dot + (len(some)-1)*step
	allW, segW := dots+2*pad, dot+2*pad
	size := image.Pt(allW+len(accts)*segW, h)

	bar := mix(u.p.Side, u.p.Fg, 0.07)
	fillRect(gtx, bar, size, h/2)
	circle := func(gtx C, x, d int, c color.NRGBA) {
		defer op.Offset(image.Pt(x, (h-d)/2)).Push(gtx.Ops).Pop()
		fillRect(gtx, c, image.Pt(d, d), d/2)
	}
	// segment is one choice; sel is its background when selected, and draw gets
	// the background it's on.
	segment := func(btn *widget.Clickable, on bool, x, w int, sel color.NRGBA, draw func(gtx C, bg color.NRGBA)) {
		defer op.Offset(image.Pt(x, 0)).Push(gtx.Ops).Pop()
		g := gtx
		g.Constraints = layout.Exact(image.Pt(w, h))
		btn.Layout(g, func(gtx C) D {
			pointer.CursorPointer.Add(gtx.Ops)
			bg := bar
			if on {
				bg = sel
			} else if btn.Hovered() {
				bg = mix(bar, u.p.Fg, 0.08)
			}
			if bg != bar {
				in := gtx.Dp(2)
				off := op.Offset(image.Pt(in, in)).Push(gtx.Ops)
				fillRect(gtx, bg, image.Pt(w-2*in, h-2*in), min(w, h)/2-in)
				off.Pop()
			}
			draw(gtx, bg)
			return D{Size: gtx.Constraints.Min}
		})
	}

	segment(&u.filterAll, u.filterIdx == -1, 0, allW, mix(u.p.Side, u.p.Fg, 0.2), func(gtx C, bg color.NRGBA) {
		ring := max(1, gtx.Dp(1.5)) // a gap around each dot, where it covers the one before
		for i, a := range some {
			if i > 0 {
				circle(gtx, pad+i*step-ring, dot+2*ring, bg)
			}
			circle(gtx, pad+i*step, dot, a.Pal.Accent)
		}
	})
	for i, a := range accts {
		segment(&a.filter, u.filterIdx == a.Idx, allW+i*segW, segW, mix(u.p.Side, a.Pal.Accent, 0.35), func(gtx C, _ color.NRGBA) {
			circle(gtx, pad, dot, a.Pal.Accent)
		})
	}
	return D{Size: size}
}
