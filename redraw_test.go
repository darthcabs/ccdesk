package main

import (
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

// TestSwitchRedraws: switching to another account's page must ask for another
// frame by itself, as the click arrives after the frame's colors were chosen.
func TestSwitchRedraws(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	cfg := Config{Font: defaultFont, MonoFont: defaultMonoFont, FontSize: 18, NewSessionAccount: "B",
		Accounts: []AccountConfig{{Name: "A", Theme: "dark"}, {Name: "B", Theme: "light"}}}
	a := &App{cfg: cfg, sessions: map[string]*Session{}}
	for i := range cfg.Accounts {
		a.accounts = append(a.accounts, &Account{Idx: i, Cfg: &cfg.Accounts[i], Pal: paletteFor(cfg.Accounts[i])})
	}
	a.active = newSession(a.accounts[0], "x", "/tmp", "A's conversation")
	u := newUI(a)
	var r input.Router
	var ops op.Ops
	start := time.Now()
	frame := func() (wake bool) {
		start = start.Add(time.Second)
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Source: r.Source(), Now: start,
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1400, 900))})
		r.Frame(&ops)
		at, ok := r.WakeupTime()
		return ok && !at.After(start)
	}
	for range 4 {
		frame()
	}
	if frame() {
		t.Fatal("redraws all the time while idle")
	}
	p := pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(100, 30), Time: time.Second}
	r.Queue(p)
	frame()
	p.Kind, p.Buttons = pointer.Release, 0
	r.Queue(p)
	wake := frame()
	if a.active != nil || a.draftAcct != a.accounts[1] {
		t.Fatal("the click didn't open B's page")
	}
	if u.p != a.accounts[1].Pal && !wake {
		t.Fatal("still in A's colors, and no new frame was requested")
	}
}
