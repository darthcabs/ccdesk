package main

import (
	"image/color"
	"os"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
)

func TestHSV(t *testing.T) {
	for r := 0; r < 256; r += 15 {
		for g := 0; g < 256; g += 15 {
			for b := 0; b < 256; b += 15 {
				c := color.NRGBA{uint8(r), uint8(g), uint8(b), 0xff}
				if got := hsv(toHSV(c)); got != c {
					t.Fatalf("%v came back as %v", c, got)
				}
			}
		}
	}
}

func (g *paneRig) typeIn(tag any, s string) {
	g.gtx().Execute(key.FocusCmd{Tag: tag})
	g.frame()
	g.r.Queue(key.EditEvent{Range: key.Range{Start: 0, End: 99}, Text: s})
	g.frame()
	g.frame()
}

// A new account's color is picked in the form and saved with it.
func TestNewAccountColor(t *testing.T) {
	g := newPaneRig(t)
	g.u.openAccounts()
	g.u.addAccountDraft()
	sc := &g.u.accts
	d := sc.drafts[len(sc.drafts)-1]
	d.wheel = true
	sc.list.Position.First = len(sc.drafts) - 1
	g.frame()
	want := func(what, accent string) {
		t.Helper()
		if d.accent != accent || d.config("").Accent != accent {
			t.Fatalf("%s: color %q, want %q", what, d.accent, accent)
		}
	}
	d.color.btns[4].Click()
	g.frame()
	want("preset", accentPresets[4])
	if d.color.hexEd.Text() != d.accent {
		t.Fatalf("the field shows %q", d.color.hexEd.Text())
	}
	d.color.own.Click()
	g.frame()
	g.frame()
	want("theme's own", "")
	g.typeIn(&d.color.hexEd, "FF895")
	want("unfinished", "")
	g.typeIn(&d.color.hexEd, "FF895D")
	want("typed", "#ff895d")
	g.typeIn(&d.color.rgbEd[1], "255")
	want("green field", "#ffff5d")
}

// The theme page changes all three colors, saves them, and drags on the wheel.
func TestThemePageColors(t *testing.T) {
	g := newPaneRig(t)
	a := g.a.accounts[0]
	a.Cfg = &g.a.cfg.Accounts[0]
	g.u.openPicker(a)
	g.frame()
	for i, v := range []string{"#ff895d", "#061321", "#fff1d8"} {
		g.u.colorTabs[i].Click()
		g.frame()
		g.typeIn(&g.u.colors[i].hexEd, v)
		if *a.Cfg.customColor(i) != v || a.Pal.color(i) != hex(v) {
			t.Fatalf("%s: %q, drawn %v", colorNames[i], *a.Cfg.customColor(i), a.Pal.color(i))
		}
	}
	saved := func() string { b, _ := os.ReadFile(configPath()); return string(b) }
	if s := saved(); !strings.Contains(s, `foreground = "#fff1d8"`) || !strings.Contains(s, `background = "#061321"`) {
		t.Fatalf("not saved:\n%s", s)
	}

	// find the wheel by pressing down the page until it reacts
	g.u.colorTabs[0].Click()
	g.frame()
	cp := g.u.colors[0]
	x, y := float32(g.size.X-g.u.contentW+22+10+20), float32(0)
	for y = 200; y < 900 && !cp.wheel.down; y += 10 {
		g.pointer(pointer.Press, x, y)
		if !cp.wheel.down {
			g.pointer(pointer.Release, x, y)
		}
	}
	if !cp.wheel.down {
		t.Fatal("no wheel under the pointer")
	}
	before := saved()
	g.pointer(pointer.Move, x+5000, y) // far to the right: the wheel's red edge
	if h, s, _ := toHSV(hex(a.Cfg.Accent)); s < 0.99 || (h > 0.02 && h < 0.98) {
		t.Fatalf("dragged right: %q", a.Cfg.Accent)
	}
	if saved() != before {
		t.Error("saved in the middle of a drag")
	}
	g.pointer(pointer.Release, x+5000, y)
	g.frame()
	if !strings.Contains(saved(), a.Cfg.Accent) {
		t.Error("not saved after the drag")
	}
}

func TestBaseTheme(t *testing.T) {
	for in, want := range map[string]string{"light": "light", "dark": "dark", "tokyo-night": defaultTheme(), "current": defaultTheme(), "": defaultTheme()} {
		if got := baseTheme(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
