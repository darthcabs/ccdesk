package main

import "testing"

func TestWithBackground(t *testing.T) {
	// same kind (dark on dark): text colors stay the theme's, surfaces follow
	dark := baseBuiltinPalette(true)
	p := withBackground(dark, hex("#0b0b0e"))
	if !p.Dark || p.Fg != dark.Fg || p.Bg != hex("#0b0b0e") {
		t.Errorf("dark on dark: Dark=%v Fg=%v Bg=%v", p.Dark, p.Fg, p.Bg)
	}
	if luminance(p.Side) >= luminance(p.Bg) || luminance(p.Card) <= luminance(p.Bg) {
		t.Error("dark background: sidebar should be darker and cards lighter than it")
	}

	// other kind (light background on a dark theme): readable dark text
	p = withBackground(dark, hex("#f4f1ea"))
	light := baseBuiltinPalette(false)
	if p.Dark || p.Fg != light.Fg || p.Bright != light.Bright {
		t.Errorf("light on dark theme: Dark=%v Fg=%v", p.Dark, p.Fg)
	}
	if luminance(p.Side) >= luminance(p.Bg) {
		t.Error("light background: sidebar should be a touch darker")
	}
}

func TestPaletteForBackground(t *testing.T) {
	p := paletteFor(AccountConfig{Theme: "dark", Accent: "#e8743b", Background: "#1a1b26"})
	if p.Bg != hex("#1a1b26") || p.Accent != hex("#e8743b") {
		t.Errorf("Bg=%v Accent=%v", p.Bg, p.Accent)
	}
	if p.Sel != mix(hex("#1a1b26"), hex("#e8743b"), 0.2) {
		t.Error("selection should mix the new background with the accent")
	}
	// no background: unchanged
	if paletteFor(AccountConfig{Theme: "dark"}).Bg != baseBuiltinPalette(true).Bg {
		t.Error("empty background should keep the theme's")
	}
}
