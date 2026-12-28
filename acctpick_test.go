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

// TestAcctPick clicks through the new-session button and its color drop in the sidebar.
func TestAcctPick(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	cfg := Config{Font: defaultFont, MonoFont: defaultMonoFont, FontSize: 18,
		Accounts: []AccountConfig{{Name: "A", Theme: "dark"}, {Name: "B", Theme: "dark"}, {Name: "C", Theme: "dark"}}}
	a := &App{cfg: cfg, sessions: map[string]*Session{}}
	for i := range cfg.Accounts {
		a.accounts = append(a.accounts, &Account{Idx: i, Cfg: &cfg.Accounts[i], Pal: paletteFor(cfg.Accounts[i])})
	}
	u := newUI(a)
	u.sideW = 330
	var r input.Router
	var ops op.Ops
	at := time.Second
	frame := func() {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Source: r.Source(), Now: time.Now(),
			Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(image.Pt(1400, 900))}
		u.layoutSidebar(gtx)
		r.Frame(&ops)
	}
	click := func(x, y float32) {
		at += time.Second
		p := pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(x, y), Time: at}
		r.Queue(p)
		p.Kind, p.Buttons = pointer.Release, 0
		r.Queue(p)
		frame()
		frame()
	}
	frame()
	frame()
	const dropX, mainX, btnY = 300, 120, 30

	click(dropX, btnY)
	if !u.acctPick.open || a.draftAcct != nil {
		t.Fatalf("drop: open %v, draft %v; want the list only", u.acctPick.open, a.draftAcct)
	}
	click(dropX, btnY) // again closes it, without reopening
	if u.acctPick.open {
		t.Fatal("drop didn't close the list")
	}
	click(dropX, btnY)
	click(mainX, 800) // elsewhere
	if u.acctPick.open || a.draftAcct != nil {
		t.Fatal("a click outside should only close the list")
	}
	click(dropX, btnY)
	click(mainX, 140) // the second row
	if u.acctPick.open || a.draftAcct != nil || a.newAccount() != a.accounts[1] {
		t.Fatalf("pick: open %v, draft %+v, selected %s", u.acctPick.open, a.draftAcct, a.newAccount().Cfg.Name)
	}
	if b, _ := os.ReadFile(configPath()); !strings.Contains(string(b), `new_session_account = "B"`) {
		t.Fatalf("choice not saved:\n%s", b)
	}
	click(mainX, btnY)
	if a.draftAcct != a.accounts[1] {
		t.Fatal("the button should start a session with the selected account")
	}
	a.cfg.NewSessionAccount = "gone"
	if a.newAccount() != a.accounts[0] {
		t.Fatal("an unknown account should fall back to the first")
	}
}
