package main

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

// Typing "/" must show the command list in the same frame: nothing asks for
// another one until the caret blinks.
func TestSlashListIsImmediate(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	cfg := Config{Font: defaultFont, MonoFont: defaultMonoFont, FontSize: 18,
		Accounts: []AccountConfig{{Name: "A", Theme: "dark"}}}
	acct := &Account{Cfg: &cfg.Accounts[0], Pal: paletteFor(cfg.Accounts[0]), Ready: true}
	a := &App{cfg: cfg, sessions: map[string]*Session{}, accounts: []*Account{acct}, invalidate: func() {}}
	a.active = newSession(acct, "x", "/tmp", "T")
	u := newUI(a)
	var r input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Source: r.Source(), Now: time.Now(),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1400, 900))})
		r.Frame(&ops)
	}
	for range 4 {
		frame()
	}
	r.Queue(key.EditEvent{Text: "/"})
	frame()
	if u.editor.Text() != "/" {
		t.Fatalf("the editor has %q", u.editor.Text())
	}
	if len(u.slashBtns) == 0 { // made when the list is drawn
		t.Error("the command list wasn't drawn in the frame that took the /")
	}
}
