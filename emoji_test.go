package main

import (
	"testing"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"golang.org/x/image/math/fixed"
)

// Emojis come from the color font (which Bitmaps draws), a space after one is
// as wide as any other, and symbols such as ⚙ aren't turned into pictures.
func TestColorEmoji(t *testing.T) {
	sh := text.NewShaper(text.WithEmojiFont(emojiFont()))
	emojis := []string{"🤢", "🦀", "✅", "👋🏽", "🇧🇷", "1️⃣", "❤️", "❤️‍🔥", "🤷‍♂️", "🤷‍♂", "🏃🏽‍♀️‍➡️", "☝🏽", "🏴‍☠️"}
	width := func(s string) (w fixed.Int26_6, glyphs int) {
		sh.LayoutString(text.Parameters{Font: font.Font{Typeface: "DejaVu Sans, Segoe UI"}, PxPerEm: fixed.I(20), MaxWidth: 1e6}, s)
		for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
			w += g.Advance
			glyphs++
		}
		return
	}
	space, _ := width("a b")
	for _, s := range []string{"a", "b"} {
		w, _ := width(s)
		space -= w
	}
	for _, e := range emojis {
		alone, _ := width(e)
		b, _ := width("b")
		both, _ := width(e + " b")
		if got := both - alone - b; got != space {
			t.Errorf("space after %s is %v, want %v", e, got, space)
		}
		if alone < fixed.I(20) || alone > fixed.I(30) {
			t.Errorf("%s is %v wide, want one color emoji", e, alone)
		}
	}
	// a line of only emojis is as tall as one of text, and nothing sticks out
	line := func(s string) text.Glyph {
		sh.LayoutString(text.Parameters{Font: font.Font{Typeface: "Segoe UI, DejaVu Sans"}, PxPerEm: fixed.I(20), MaxWidth: 1e6}, s)
		g, _ := sh.NextGlyph()
		return g
	}
	plain := line("b")
	for _, e := range emojis {
		if g := line(e); g.Ascent < plain.Ascent || g.Descent < plain.Descent || -g.Bounds.Min.Y > g.Ascent {
			t.Errorf("%s is cut off: line %v/%v, text line %v/%v, top %v", e, g.Ascent, g.Descent, plain.Ascent, plain.Descent, -g.Bounds.Min.Y)
		}
	}
	// the same in a message, which is laid out word by word
	u := &UI{shaper: sh, pane: newPane()}
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	st := rstyle{Font: font.Font{Typeface: "DejaVu Sans, Segoe UI"}, Size: 20}
	_, _, word := u.shapeToken(gtx, st, "🤢")
	if _, _, w := u.shapeToken(gtx, st, "🤢 "); w-word < space.Floor() || w-word > space.Ceil() {
		t.Errorf("in a message the space after 🤢 is %d, want %v", w-word, space)
	}
	for _, e := range emojis {
		if _, _, w := u.shapeToken(gtx, st, e); w < 20 || w > 30 {
			t.Errorf("%s is %d wide in a message, want one color emoji", e, w)
		}
	}
	emoji, _ := width("🤢")
	for _, s := range []string{"⚙", "❤", "1", "#"} {
		if w, _ := width(s); w == emoji {
			t.Errorf("%s is drawn from the color emoji font", s)
		}
	}
}
