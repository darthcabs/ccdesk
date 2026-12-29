package main

import (
	"io"
	"log"
	"os"
	"testing"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/text"
	"gioui.org/unit"
	"github.com/go-text/typesetting/fontscan"
	"golang.org/x/image/math/fixed"
)

// Emojis come from the color font (only it draws bitmaps), a space after one is
// as wide as any other, and symbols such as ⚙ aren't turned into pictures.
func TestColorEmoji(t *testing.T) {
	dir, err := os.UserCacheDir()
	if err != nil {
		t.Skip(err)
	}
	fm := fontscan.NewFontMap(log.New(io.Discard, "", 0))
	if err := fm.UseSystemFonts(dir); err != nil {
		t.Skip(err)
	}
	if _, ok := fm.FindSystemFont("Noto Color Emoji"); !ok {
		t.Skip("no Noto Color Emoji")
	}
	sh := text.NewShaper()
	width := func(s string) (w fixed.Int26_6, glyphs int) {
		sh.LayoutString(text.Parameters{Font: font.Font{Typeface: "DejaVu Sans"}, PxPerEm: fixed.I(20), MaxWidth: 1e6}, s)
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
	for _, e := range []string{"🤢", "🦀", "✅", "👋🏽", "🇧🇷", "1️⃣"} {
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
	// the same in a message, which is laid out word by word
	u := &UI{shaper: sh}
	gtx := layout.Context{Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	st := rstyle{Font: font.Font{Typeface: "DejaVu Sans"}, Size: 20}
	_, _, word := u.shapeToken(gtx, st, "🤢")
	if _, _, w := u.shapeToken(gtx, st, "🤢 "); w-word < space.Floor() || w-word > space.Ceil() {
		t.Errorf("in a message the space after 🤢 is %d, want %v", w-word, space)
	}
	if gs, _, _ := u.shapeToken(gtx, st, "1️⃣"); len(gs) == 0 || gs[0].Advance < fixed.I(20) {
		t.Error("1️⃣ isn't one color emoji in a message")
	}
	emoji, _ := width("🤢")
	if gear, _ := width("⚙"); gear == emoji {
		t.Error("⚙ is drawn from the color emoji font")
	}
}
