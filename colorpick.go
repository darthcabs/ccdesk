package main

// The color picker: a hue/saturation wheel, a brightness slider, and #rrggbb
// and red/green/blue fields, for one color that may also be left to the theme.

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
)

type colorPicker struct {
	presets []string
	btns    []widget.Clickable
	own     widget.Clickable // back to the theme's own color

	h, s, v    float64 // what the wheel and slider show; keeps the hue of grays and black
	shown      color.NRGBA
	synced     bool
	hexEd      widget.Editor
	rgbEd      [3]widget.Editor
	wheel, bar pickArea
}

// pickArea is a region the pointer presses and drags in.
type pickArea struct {
	size image.Point // as last laid out
	down bool
}

func newColorPicker(presets []string) *colorPicker {
	cp := &colorPicker{presets: presets, btns: make([]widget.Clickable, len(presets))}
	cp.hexEd.SingleLine = true
	for i := range cp.rgbEd {
		cp.rgbEd[i].SingleLine = true
		cp.rgbEd[i].Filter = "0123456789"
		cp.rgbEd[i].MaxLen = 3
	}
	return cp
}

func (cp *colorPicker) dragging() bool { return cp.wheel.down || cp.bar.down }

func hexOf(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// update handles input. value is the chosen color, "" for the theme's own.
func (cp *colorPicker) update(gtx C) (value string, changed bool) {
	set := func(v string) { value, changed = v, true }
	for i, c := range cp.presets {
		if cp.btns[i].Clicked(gtx) {
			set(c)
		}
	}
	if cp.own.Clicked(gtx) {
		set("")
	}
	if p, ok := cp.wheel.update(gtx); ok {
		r := float64(cp.wheel.size.X) / 2
		x, y := float64(p.X)-r, float64(p.Y)-r
		cp.h, cp.s = math.Mod(math.Atan2(y, x)/(2*math.Pi)+1, 1), min(math.Hypot(x, y)/r, 1)
		if cp.v == 0 {
			cp.v = 1 // every hue of black is black
		}
		cp.shown = hsv(cp.h, cp.s, cp.v)
		cp.setFields(gtx)
		set(hexOf(cp.shown))
	}
	if p, ok := cp.bar.update(gtx); ok {
		cp.v = min(max(float64(p.X)/float64(cp.bar.size.X), 0), 1)
		cp.shown = hsv(cp.h, cp.s, cp.v)
		cp.setFields(gtx)
		set(hexOf(cp.shown))
	}
	if edited(gtx, &cp.hexEd) {
		t := strings.TrimPrefix(strings.TrimSpace(cp.hexEd.Text()), "#")
		if c, ok := parseHex(t); ok && len(t) == 6 {
			set(hexOf(c))
		}
	}
	for i := range cp.rgbEd {
		if edited(gtx, &cp.rgbEd[i]) {
			if n, err := strconv.Atoi(cp.rgbEd[i].Text()); err == nil && n <= 255 {
				c := cp.shown
				*[]*uint8{&c.R, &c.G, &c.B}[i] = uint8(n)
				set(hexOf(c))
			}
		}
	}
	return value, changed
}

// edited reports whether the user changed a field's text.
func edited(gtx C, ed *widget.Editor) (changed bool) {
	for {
		ev, ok := ed.Update(gtx)
		if !ok {
			return changed
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			changed = true
		}
	}
}

// show moves the controls to a color, which may have been set elsewhere.
func (cp *colorPicker) show(gtx C, c color.NRGBA) {
	c.A = 0xff
	if cp.synced && c == cp.shown {
		return
	}
	cp.synced, cp.shown = true, c
	h, s, v := toHSV(c)
	if s > 0 {
		cp.h = h
	}
	if v > 0 {
		cp.s = s
	}
	cp.v = v
	cp.setFields(gtx)
}

// setFields writes the color into the fields, except one being typed in.
func (cp *colorPicker) setFields(gtx C) {
	set := func(ed *widget.Editor, t string) {
		if !gtx.Focused(ed) && ed.Text() != t {
			ed.SetText(t)
		}
	}
	set(&cp.hexEd, hexOf(cp.shown))
	for i, n := range []uint8{cp.shown.R, cp.shown.G, cp.shown.B} {
		set(&cp.rgbEd[i], strconv.Itoa(int(n)))
	}
}

func (a *pickArea) update(gtx C) (at f32.Point, ok bool) {
	for {
		ev, more := gtx.Event(pointer.Filter{Target: a, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !more {
			return at, ok && a.size.X > 0
		}
		e, isPtr := ev.(pointer.Event)
		if !isPtr {
			continue
		}
		switch {
		case e.Kind == pointer.Press && (e.Source == pointer.Touch || e.Buttons == pointer.ButtonPrimary):
			a.down = true
			gtx.Execute(pointer.GrabCmd{Tag: a, ID: e.PointerID})
			gtx.Execute(key.FocusCmd{}) // so a field that was being typed in follows too
			at, ok = e.Position, true
		case e.Kind == pointer.Drag && a.down:
			at, ok = e.Position, true
		case e.Kind == pointer.Release || e.Kind == pointer.Cancel:
			a.down = false
		}
	}
}

func (a *pickArea) add(gtx C, size image.Point) {
	a.size = size
	event.Op(gtx.Ops, a)
	pointer.CursorCrosshair.Add(gtx.Ops)
}

// hsv converts a color; all values are 0..1.
func hsv(h, s, v float64) color.NRGBA {
	f := func(n float64) uint8 {
		k := math.Mod(n+h*6, 6)
		return uint8(math.Round(255 * (v - v*s*max(0, min(k, 4-k, 1)))))
	}
	return color.NRGBA{f(5), f(3), f(1), 0xff}
}

func toHSV(c color.NRGBA) (h, s, v float64) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	v = max(r, g, b)
	d := v - min(r, g, b)
	if d == 0 {
		return 0, 0, v
	}
	switch v {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, d / v, v
}

// wheelOp is the wheel's picture, w pixels wide.
func (u *UI) wheelOp(w int) paint.ImageOp {
	if u.wheelImg.Size().X != w {
		img := image.NewRGBA(image.Rect(0, 0, w, w))
		r := float64(w) / 2
		for y := range w {
			for x := range w {
				dx, dy := float64(x)+0.5-r, float64(y)+0.5-r
				img.Set(x, y, hsv(math.Mod(math.Atan2(dy, dx)/(2*math.Pi)+1, 1), min(math.Hypot(dx, dy)/r, 1), 1))
			}
		}
		u.wheelImg = paint.NewImageOp(img)
	}
	return u.wheelImg
}

// knob is the ring marking the picked spot, visible on any color.
func knob(gtx C, at image.Point, c color.NRGBA) {
	for _, k := range []struct {
		r unit.Dp
		c color.NRGBA
	}{{10, color.NRGBA{A: 0xff}}, {8.5, color.NRGBA{0xff, 0xff, 0xff, 0xff}}, {6.5, c}} {
		r := gtx.Dp(k.r)
		paint.FillShape(gtx.Ops, k.c, clip.Ellipse{Min: at.Sub(image.Pt(r, r)), Max: at.Add(image.Pt(r, r))}.Op(gtx.Ops))
	}
}

// presetRow offers the ready-made colors and a reset to the theme's own. current is the
// custom color, "" for none; extra goes at the end.
func (u *UI) presetRow(gtx C, cp *colorPicker, current string, extra ...layout.FlexChild) D {
	var kids []layout.FlexChild
	for i, c := range cp.presets {
		kids = append(kids, layout.Rigid(func(gtx C) D {
			return layout.Inset{Right: 10}.Layout(gtx, func(gtx C) D {
				return u.colorDot(gtx, &cp.btns[i], hex(c), strings.EqualFold(current, c))
			})
		}))
	}
	btns := []layout.FlexChild{layout.Rigid(func(gtx C) D {
		fg := u.p.Fg
		if current == "" {
			fg = u.p.Dim // nothing to reset
		}
		return layout.Inset{Right: 8}.Layout(gtx, func(gtx C) D { return u.button(gtx, &cp.own, "Reset colors", u.p.Bg, fg, true) })
	})}
	btns = append(btns, extra...)
	if gtx.Constraints.Max.X < gtx.Dp(560) { // the buttons go below
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return layout.Flex{}.Layout(gtx, kids...) }),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx C) D { return layout.Flex{}.Layout(gtx, btns...) }),
		)
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, append(kids, btns...)...)
}

// choiceButton is one of several alternatives, filled when it's the chosen one.
func (u *UI) choiceButton(gtx C, b *widget.Clickable, txt string, on bool) D {
	if on {
		return u.button(gtx, b, txt, u.p.Accent, u.p.OnAcc, false)
	}
	return u.button(gtx, b, txt, u.p.Bg, u.p.Fg, true)
}

// layoutWheel draws the wheel, slider and fields for the color in effect.
func (u *UI) layoutWheel(gtx C, cp *colorPicker, c color.NRGBA) D {
	cp.show(gtx, c)
	w, prevW, gap := gtx.Dp(200), gtx.Dp(34), gtx.Dp(14)
	total := w + gap + prevW
	left := func(gtx C) D {
		func() { // wheel
			defer clip.Ellipse{Max: image.Pt(w, w)}.Push(gtx.Ops).Pop()
			u.wheelOp(w).Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			cp.wheel.add(gtx, image.Pt(w, w))
		}()
		r := float64(w) / 2
		sin, cos := math.Sincos(cp.h * 2 * math.Pi)
		knob(gtx, image.Pt(int(r+cos*cp.s*r), int(r+sin*cp.s*r)), hsv(cp.h, cp.s, 1))

		func() { // the color itself
			defer op.Offset(image.Pt(w+gap, 0)).Push(gtx.Ops).Pop()
			fillRect(gtx, u.p.Muted, image.Pt(prevW, w), gtx.Dp(5))
			in := gtx.Dp(1)
			defer op.Offset(image.Pt(in, in)).Push(gtx.Ops).Pop()
			fillRect(gtx, cp.shown, image.Pt(prevW-2*in, w-2*in), gtx.Dp(4))
		}()

		barH, hitH := gtx.Dp(12), gtx.Dp(24)
		defer op.Offset(image.Pt(0, w+gap)).Push(gtx.Ops).Pop()
		func() { // brightness: the hit area is taller than the bar
			defer clip.Rect{Max: image.Pt(total, hitH)}.Push(gtx.Ops).Pop()
			cp.bar.add(gtx, image.Pt(total, hitH))
			defer op.Offset(image.Pt(0, (hitH-barH)/2)).Push(gtx.Ops).Pop()
			fillRect(gtx, u.p.Muted, image.Pt(total, barH), barH/2)
			in := gtx.Dp(1)
			defer op.Offset(image.Pt(in, in)).Push(gtx.Ops).Pop()
			sz := image.Pt(total-2*in, barH-2*in)
			defer clip.UniformRRect(image.Rectangle{Max: sz}, sz.Y/2).Push(gtx.Ops).Pop()
			paint.LinearGradientOp{Stop2: f32.Pt(float32(sz.X), 0), Color1: color.NRGBA{A: 0xff}, Color2: hsv(cp.h, cp.s, 1)}.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
		}()
		knob(gtx, image.Pt(int(cp.v*float64(total)), hitH/2), cp.shown)
		return D{Size: image.Pt(total, w+gap+hitH)}
	}
	field := func(ed *widget.Editor, label string, width unit.Dp) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return layout.Inset{Bottom: 10}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(width))
						return u.field(gtx, ed, "", u.size*0.85, true, false)
					}),
					layout.Rigid(layout.Spacer{Width: 10}.Layout),
					layout.Rigid(u.label(label, u.size*0.8, u.p.Dim, false).Layout),
				)
			})
		})
	}
	return layout.Inset{Top: 14, Bottom: 6, Left: 10}.Layout(gtx, func(gtx C) D {
		return layout.Flex{}.Layout(gtx,
			layout.Rigid(left),
			layout.Rigid(layout.Spacer{Width: 28}.Layout),
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					field(&cp.hexEd, "", 110),
					field(&cp.rgbEd[0], "Red", 70),
					field(&cp.rgbEd[1], "Green", 70),
					field(&cp.rgbEd[2], "Blue", 70),
				)
			}),
		)
	})
}
