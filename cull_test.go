package main

import (
	"image"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// TestLongMessageAtEnd: with the transcript pinned to the end, the visible part
// of a message much taller than the window must be known, or it isn't painted.
func TestLongMessageAtEnd(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	cfg := Config{Font: defaultFont, MonoFont: defaultMonoFont, FontSize: 18,
		Accounts: []AccountConfig{{Name: "A", Theme: "dark"}}}
	acct := &Account{Cfg: &cfg.Accounts[0], Pal: paletteFor(cfg.Accounts[0])}
	a := &App{cfg: cfg, sessions: map[string]*Session{}, accounts: []*Account{acct}}
	s := newSession(acct, "x", "/tmp", "long")
	s.add(&Item{Kind: KUser, Text: strings.Repeat("a line of a long message\n", 400)})
	a.active = s
	u := newUI(a)
	var r input.Router
	var ops op.Ops
	now := time.Now()
	frame := func() (wake bool) {
		now = now.Add(time.Second)
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Source: r.Source(), Now: now,
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1400, 900))})
		r.Frame(&ops)
		at, ok := r.WakeupTime()
		return ok && !at.After(now)
	}
	n := 0
	for frame() { // as the window would: draw again only when asked to
		if n++; n > 10 {
			t.Fatal("redraws all the time while idle")
		}
	}
	off := s.list.Position.Offset
	if off < 3*u.transcriptH {
		t.Fatalf("message too short for this test: offset %d, view %d", off, u.transcriptH)
	}
	if u.visTop != off {
		t.Fatalf("painted around %d, but the view is at %d", u.visTop, off)
	}
}
