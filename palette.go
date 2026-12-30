package main

// Built-in themes (auto / light / dark), so ccdesk works without Omarchy, and
// each account's own accent, background and text colors on top of the theme.

import (
	"image/color"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// accentPresets are offered in the theme picker and suggested for new accounts.
var accentPresets = []string{"#3b82f6", "#e8743b", "#22a06b", "#8b5cf6", "#e0457b", "#0ea5a4", "#d99a00", "#e5484d"}

func isBuiltinTheme(name string) bool { return name == "auto" || name == "light" || name == "dark" }

// hasOmarchy reports whether this machine has an Omarchy theme to follow.
func hasOmarchy() bool {
	_, err := os.Stat(filepath.Join(currentThemeDir(), "colors.toml"))
	return err == nil
}

// defaultTheme follows the system: Omarchy's current theme when
// running on Omarchy, otherwise follow the system's light/dark preference.
func defaultTheme() string {
	if hasOmarchy() {
		return "current"
	}
	return "auto"
}

// baseTheme is the theme an account uses: light, dark, or the system's. Older
// configs may name any Omarchy theme; those follow the system now.
func baseTheme(name string) string {
	if name == "light" || name == "dark" {
		return name
	}
	return defaultTheme()
}

var darkCache struct {
	sync.Mutex
	at   time.Time
	dark bool
}

// systemDark reports the desktop's light/dark preference (see queryDark),
// cached for a couple of seconds.
func systemDark() bool {
	darkCache.Lock()
	defer darkCache.Unlock()
	if time.Since(darkCache.at) < 2*time.Second {
		return darkCache.dark
	}
	darkCache.at = time.Now()
	darkCache.dark = queryDark()
	return darkCache.dark
}

func hex(s string) color.NRGBA {
	c, _ := parseHex(s)
	return c
}

// builtinPalette is the built-in light or dark theme, in the desktop's accent
// color when it has one (Windows), else the first preset.
func builtinPalette(dark bool) Palette {
	p := baseBuiltinPalette(dark)
	p.OnAcc = onColor(p.Accent)
	if acc, ok := systemAccent(dark); ok {
		p = withAccent(p, acc)
	}
	return p
}

func baseBuiltinPalette(dark bool) Palette {
	if dark {
		return Palette{
			Name: "dark", Dark: true,
			Bg: hex("#1e1f22"), Side: hex("#18191b"), Deep: hex("#121314"), Card: hex("#2a2c30"),
			Fg: hex("#d4d4d4"), Dim: hex("#8b8f96"), Bright: hex("#f2f2f2"),
			Accent: hex(accentPresets[0]), Sel: hex("#34373d"), Muted: hex("#4a4d52"),
			Red: hex("#f47067"), Green: hex("#57ab5a"), Yellow: hex("#c69026"), Magenta: hex("#b083f0"), Cyan: hex("#39c5cf"),
		}
	}
	return Palette{
		Name: "light",
		Bg:   hex("#fafafa"), Side: hex("#f0f0f1"), Deep: hex("#e6e7e9"), Card: hex("#efeff1"),
		Fg: hex("#24292f"), Dim: hex("#6e7781"), Bright: hex("#000000"),
		Accent: hex(accentPresets[0]), Sel: hex("#dde3ec"), Muted: hex("#c8ccd2"),
		Red: hex("#cf222e"), Green: hex("#1a7f37"), Yellow: hex("#9a6700"), Magenta: hex("#8250df"), Cyan: hex("#1b7c83"),
	}
}

// paletteFor resolves an account's theme and its own colors.
func paletteFor(c AccountConfig) Palette {
	p := LoadPalette(c.Theme)
	bg, customBg := parseHex(c.Background)
	if customBg {
		p = withBackground(p, bg)
	}
	if acc, ok := parseHex(c.Accent); ok {
		p = withAccent(p, acc)
		if customBg {
			p.Sel = mix(p.Bg, acc, 0.2) // selection follows the new background too
		}
	}
	if fg, ok := parseHex(c.Foreground); ok {
		p = withForeground(p, fg)
	}
	return p
}

// withForeground changes the text color; headings are a bit stronger than it
// and secondary text fades towards the background.
func withForeground(p Palette, fg color.NRGBA) Palette {
	fg.A = 0xff
	p.Fg = fg
	p.Bright = shade(fg, !p.Dark, 0.35)
	p.Dim = mix(fg, p.Bg, 0.4)
	p.Muted = mix(fg, p.Bg, 0.7)
	return p
}

// withBackground puts a theme on another background. The sidebar, code
// blocks and cards are derived from it the way the built-in themes do it. If
// the new background is dark where the theme is light (or the reverse), the
// text and status colors come from the built-in theme of that kind, so
// everything stays readable.
func withBackground(p Palette, bg color.NRGBA) Palette {
	bg.A = 0xff
	dark := luminance(bg) < 0.5
	if dark != p.Dark {
		b := baseBuiltinPalette(dark)
		p.Fg, p.Dim, p.Bright, p.Muted = b.Fg, b.Dim, b.Bright, b.Muted
		p.Red, p.Green, p.Yellow, p.Magenta, p.Cyan = b.Red, b.Green, b.Yellow, b.Magenta, b.Cyan
		p.Dark = dark
		if isBuiltinTheme(p.Name) {
			if acc, ok := systemAccent(dark); ok { // the system accent's shade for this kind
				p = withAccent(p, acc)
			}
		}
	}
	p.Bg = bg
	if dark {
		p.Side, p.Deep, p.Card = shade(bg, true, 0.20), shade(bg, true, 0.40), shade(bg, false, 0.06)
	} else {
		p.Side, p.Deep, p.Card = shade(bg, true, 0.04), shade(bg, true, 0.08), shade(bg, true, 0.045)
	}
	p.Sel = mix(bg, p.Accent, 0.2)
	return p
}

// backgroundPresets are offered in the theme picker: dark ones, then light ones.
var backgroundPresets = []string{"#0b0b0e", "#1a1b26", "#1e1e2e", "#282a36", "#ffffff", "#f4f1ea", "#eef1f5"}

// foregroundPresets are the text colors offered: for dark backgrounds, then light.
var foregroundPresets = []string{"#ffffff", "#d4d4d4", "#fff1d8", "#a5d6ff", "#4a4f57", "#24292f", "#000000"}

func withAccent(p Palette, acc color.NRGBA) Palette {
	p.Accent = acc
	p.OnAcc = onColor(acc)
	if isBuiltinTheme(p.Name) {
		p.Sel = mix(p.Bg, acc, 0.2)
	}
	return p
}

func onColor(c color.NRGBA) color.NRGBA {
	if luminance(c) > 0.6 {
		return color.NRGBA{0x11, 0x11, 0x11, 0xff}
	}
	return color.NRGBA{0xff, 0xff, 0xff, 0xff}
}

// suggestAccent picks the preset that differs most from the other accounts' colors.
func suggestAccent(used []AccountConfig) string {
	best, bestDist := accentPresets[0], -1
	for _, p := range accentPresets {
		dist := 1 << 30
		for _, a := range used {
			c, o := hex(p), paletteFor(a).Accent
			dr, dg, db := int(c.R)-int(o.R), int(c.G)-int(o.G), int(c.B)-int(o.B)
			dist = min(dist, 2*dr*dr+4*dg*dg+3*db*db) // roughly as the eye sees it
		}
		if dist > bestDist {
			best, bestDist = p, dist
		}
	}
	return best
}
