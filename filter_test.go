package main

import (
	"fmt"
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func filterUI(n int) *UI {
	cfg := Config{Font: defaultFont, MonoFont: defaultMonoFont, FontSize: 18}
	for i := range n {
		cfg.Accounts = append(cfg.Accounts, AccountConfig{Name: fmt.Sprint("A", i), Theme: "dark"})
	}
	a := &App{cfg: cfg, sessions: map[string]*Session{}, invalidate: func() {}}
	for i := range cfg.Accounts {
		a.accounts = append(a.accounts, &Account{Idx: i, Cfg: &cfg.Accounts[i], Pal: paletteFor(cfg.Accounts[i])})
	}
	u := newUI(a)
	u.p = a.accounts[0].Pal
	return u
}

func TestFilterBarFits(t *testing.T) {
	for _, n := range []int{2, 4, 8, 10} {
		gtx := layout.Context{Ops: new(op.Ops), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Constraints{Max: image.Pt(sideMin-20, 500)}}
		if d := filterUI(n).filterBar(gtx); d.Size.X > sideMin-20 {
			t.Errorf("%d accounts: %d wide in the narrowest sidebar", n, d.Size.X)
		}
	}
}

// Clicks through the bar in the real sidebar.
func TestFilterClicks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	u := filterUI(4)
	u.sideW = 330
	var r input.Router
	var ops op.Ops
	at := time.Second
	frame := func() {
		ops.Reset()
		u.layoutSidebar(layout.Context{Ops: &ops, Source: r.Source(), Now: time.Now(),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1400, 900))})
		r.Frame(&ops)
	}
	frame()
	seen := map[int]bool{}
	for x := float32(12); x < 320; x += 12 { // sweep along the row, resetting to All each time
		u.filterIdx = -1
		at += time.Second
		p := pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, 73), Time: at}
		r.Queue(p)
		p.Kind, p.Buttons = pointer.Release, 0
		r.Queue(p)
		frame()
		seen[u.filterIdx] = true
	}
	for i := range 4 {
		if !seen[i] {
			t.Errorf("no spot in the bar picks account %d", i)
		}
	}
}
