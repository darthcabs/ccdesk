package main

import (
	"image"
	"os"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func TestClampSide(t *testing.T) {
	for _, c := range []struct {
		w, win float32
		narrow bool
		want   float32
	}{
		{0, 1400, false, 330}, {100, 1400, false, 240}, {900, 1400, false, 640},
		{600, 900, false, 420}, {600, 500, true, 440}, {330, 200, true, 140},
	} {
		if got := clampSide(c.w, c.win, c.narrow); got != c.want {
			t.Errorf("clampSide(%v, %v, %v) = %v, want %v", c.w, c.win, c.narrow, got, c.want)
		}
	}
}

// TestDragSidebar drags the edge through the real window layout.
func TestDragSidebar(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	cfg := Config{Font: defaultFont, MonoFont: defaultMonoFont, FontSize: 18,
		Accounts: []AccountConfig{{Name: "A", Theme: "dark"}, {Name: "B", Theme: "dark"}}}
	a := &App{cfg: cfg, sessions: map[string]*Session{}}
	for i := range cfg.Accounts {
		a.accounts = append(a.accounts, &Account{Idx: i, Cfg: &cfg.Accounts[i], Pal: paletteFor(cfg.Accounts[i])})
	}
	u := newUI(a)
	var r input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Source: r.Source(), Now: time.Now(),
			Metric: unit.Metric{PxPerDp: 2, PxPerSp: 2}, Constraints: layout.Exact(image.Pt(2800, 1200))})
		r.Frame(&ops)
	}
	send := func(k pointer.Kind, x float32, at time.Duration) {
		b := pointer.ButtonPrimary
		if k == pointer.Release {
			b = 0
		}
		r.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: b, Position: f32.Pt(x, 600), Time: at})
		frame()
	}
	frame()
	frame()
	if u.sideW != 660 {
		t.Fatalf("default width = %d px, want 660", u.sideW)
	}
	send(pointer.Press, 662, time.Second)
	for i, x := range []float32{700, 800, 902} {
		send(pointer.Move, x, time.Second+time.Duration(i+1)*50*time.Millisecond)
	}
	send(pointer.Release, 902, 2*time.Second)
	if u.sideW != 900 || a.cfg.SidebarWidth != 450 {
		t.Fatalf("after drag: %d px, %v dp, want 900 and 450", u.sideW, a.cfg.SidebarWidth)
	}
	if b, _ := os.ReadFile(configPath()); !strings.Contains(string(b), "sidebar_width = 450") {
		t.Fatalf("width not saved:\n%s", b)
	}
	send(pointer.Move, 1500, 3*time.Second) // released: no longer follows
	if u.sideW != 900 {
		t.Fatalf("still dragging after release: %d", u.sideW)
	}
	for i := range 2 { // double-click resets
		at := 4*time.Second + time.Duration(i)*150*time.Millisecond
		send(pointer.Press, 900, at)
		send(pointer.Release, 900, at+50*time.Millisecond)
	}
	if u.sideW != 660 || a.cfg.SidebarWidth != 0 {
		t.Fatalf("after double-click: %d px, %v dp", u.sideW, a.cfg.SidebarWidth)
	}
}
