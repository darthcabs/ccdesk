package main

import (
	"image"
	"slices"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func TestPaneEdges(t *testing.T) {
	for _, c := range []struct {
		ws       []float32
		w, least int
		want     []int
	}{
		{[]float32{1}, 900, 360, []int{0, 900}},
		{[]float32{1, 1}, 1000, 360, []int{0, 500, 1000}},
		{[]float32{3, 1}, 2000, 360, []int{0, 1500, 2000}},
		{[]float32{9, 1}, 1000, 360, []int{0, 640, 1000}},           // the small one keeps its minimum
		{[]float32{8, 1, 1.9}, 1200, 360, []int{0, 480, 840, 1200}}, // so do two
		{[]float32{1, 1}, 600, 360, []int{0, 300, 600}},             // no room: just share
	} {
		if got := paneEdges(c.ws, c.w, c.least); !slices.Equal(got, c.want) {
			t.Errorf("paneEdges(%v, %d, %d) = %v, want %v", c.ws, c.w, c.least, got, c.want)
		}
	}
}

// paneRig drives the real window layout with two accounts and three sessions.
type paneRig struct {
	t    *testing.T
	a    *App
	u    *UI
	r    input.Router
	ops  op.Ops
	size image.Point
	now  time.Duration
	rows []*SessionInfo
}

func newPaneRig(t *testing.T) *paneRig {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	cfg := Config{Font: defaultFont, MonoFont: defaultMonoFont, FontSize: 18,
		Accounts: []AccountConfig{{Name: "A", Theme: "dark"}, {Name: "B", Theme: "light"}}}
	g := &paneRig{t: t, size: image.Pt(2000, 1000)}
	g.a = &App{cfg: cfg, sessions: map[string]*Session{}, invalidate: func() {}}
	for i := range cfg.Accounts {
		g.a.accounts = append(g.a.accounts, &Account{Idx: i, Cfg: &g.a.cfg.Accounts[i], Pal: paletteFor(cfg.Accounts[i]), Ready: true})
	}
	for i, id := range []string{"one", "two", "three"} {
		acct := g.a.accounts[i%2]
		r := &SessionInfo{ID: id, CWD: "/tmp", Title: id, Acct: acct}
		acct.Sessions = append(acct.Sessions, r)
		s := newSession(acct, id, "/tmp", id)
		for range 60 {
			s.add(&Item{Kind: KUser, Text: "message in " + id})
		}
		g.a.sessions[skey(acct, id)] = s
		g.rows = append(g.rows, r)
	}
	g.u = newUI(g.a)
	g.u.fontWarn = nil
	g.a.openSession(g.rows[0])
	g.frame()
	g.frame()
	return g
}

func (g *paneRig) gtx() C {
	return layout.Context{Ops: &g.ops, Source: g.r.Source(), Now: time.Unix(1000, 0).Add(g.now),
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(g.size)}
}

func (g *paneRig) frame() {
	g.now += 20 * time.Millisecond
	g.ops.Reset()
	g.u.Layout(g.gtx())
	g.r.Frame(&g.ops)
	if g.u.pane != g.u.focus || len(g.a.others) != len(g.u.panes)-1 {
		g.t.Fatal("the focused pane isn't the current one after a frame")
	}
}

func (g *paneRig) key(n key.Name, m key.Modifiers) {
	g.r.Queue(key.Event{Name: n, Modifiers: m, State: key.Press}, key.Event{Name: n, Modifiers: m, State: key.Release})
	g.frame()
	g.frame()
}

func (g *paneRig) pointer(k pointer.Kind, x, y float32) {
	b := pointer.ButtonPrimary
	if k == pointer.Release {
		b = 0
	}
	g.r.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: b, Position: f32.Pt(x, y), Time: g.now})
	g.frame()
}

func (g *paneRig) click(x, y float32) {
	g.now += time.Second
	g.pointer(pointer.Press, x, y)
	g.pointer(pointer.Release, x, y)
	g.frame()
}

// titles are what the panes show, left to right, the focused one in brackets.
func (g *paneRig) titles() (out []string) {
	for _, p := range g.u.panes {
		v := p.view
		if p == g.u.focus {
			v = g.a.view
		}
		name := "blank"
		if v.active != nil {
			name = v.active.ID
		} else if v.draftAcct != nil {
			name = "new " + v.draftAcct.Cfg.Name
		}
		if p == g.u.focus {
			name = "[" + name + "]"
		}
		out = append(out, name)
	}
	return
}

func (g *paneRig) want(what string, titles ...string) {
	g.t.Helper()
	if got := g.titles(); !slices.Equal(got, titles) {
		g.t.Fatalf("%s: panes %q, want %q", what, got, titles)
	}
}

func TestPanes(t *testing.T) {
	g := newPaneRig(t)
	u, a := g.u, g.a
	g.want("start", "[one]")
	g.key("W", key.ModShortcut)
	g.want("closing the only pane", "[one]")

	g.key("\\", key.ModShortcut)
	g.want("split", "one", "[new A]")
	u.openRow(g.gtx(), g.rows[1])
	g.frame()
	g.want("row click", "one", "[two]")
	u.openRow(g.gtx(), g.rows[0])
	g.frame()
	g.want("a session that's already open", "[one]", "two")

	// typing goes to the pane that was clicked, wherever in it
	g.click(1900, 400)
	g.want("click", "one", "[two]")
	g.key("1", key.ModShortcut)
	g.click(1900, 4) // the header's empty edge
	g.want("click on the header", "one", "[two]")
	g.r.Queue(key.EditEvent{Text: "hi"})
	g.frame()
	if got, other := u.panes[1].editor.Text(), u.panes[0].editor.Text(); got != "hi" || other != "" {
		t.Fatalf("typed into %q and %q", other, got)
	}
	// keys no field wants scroll the focused pane only
	one, two := a.sessions[skey(g.rows[0].Acct, "one")], a.sessions[skey(g.rows[1].Acct, "two")]
	was := one.list.Position
	g.key(key.NameHome, key.ModCtrl)
	if two.list.Position.First != 0 || one.list.Position.First != was.First {
		t.Fatalf("Ctrl+Home: positions %+v and %+v", one.list.Position, two.list.Position)
	}
	g.key("F", key.ModShortcut)
	if u.panes[0].find.open || !u.panes[1].find.open {
		t.Fatal("find opened in the wrong pane")
	}

	g.key("1", key.ModShortcut)
	g.want("Ctrl+1", "[one]", "two")
	g.key("4", key.ModShortcut)
	g.want("Ctrl+4 with two panes", "[one]", "two")

	// removing a session closes its pane, but not with an unsent message in it
	u.openBeside(g.gtx(), g.rows[2])
	g.frame()
	g.want("open beside", "one", "[three]", "two")
	a.removeSessionByID(g.rows[2].Acct, "three")
	g.frame()
	g.want("removed", "one", "[two]")
	g.key("1", key.ModShortcut)
	a.removeSessionByID(g.rows[1].Acct, "two")
	g.frame()
	g.want("removed with text", "[one]", "new A")

	g.key("2", key.ModShortcut)
	g.key("W", key.ModShortcut)
	g.want("first close with text", "one", "[new A]")
	g.key("W", key.ModShortcut)
	g.want("second close", "[one]")
}

func TestPaneRoom(t *testing.T) {
	g := newPaneRig(t)
	for range 6 {
		g.key("\\", key.ModShortcut)
	}
	if len(g.u.panes) != maxPanes {
		t.Fatalf("%d panes, want %d", len(g.u.panes), maxPanes)
	}
	g.size.X = 1300 // room for two: only the focused one shows, none is lost
	g.frame()
	if n := len(g.u.shownPanes(g.gtx())); n != 1 || len(g.u.panes) != maxPanes {
		t.Fatalf("narrow: %d of %d panes shown", n, len(g.u.panes))
	}
	g.size.X = 2000
	g.frame()
	if n := len(g.u.shownPanes(g.gtx())); n != maxPanes {
		t.Fatalf("wide again: %d panes shown", n)
	}
}

func TestDragPaneEdge(t *testing.T) {
	g := newPaneRig(t)
	g.key("\\", key.ModShortcut)
	left := float32(g.u.sideW)
	edge := func() float32 { return left + float32(g.u.updateEdges(g.content(), g.u.panes)[1]) }
	mid := edge()
	g.now += time.Second
	g.pointer(pointer.Press, mid+2, 500)
	g.pointer(pointer.Move, mid+102, 500)
	g.pointer(pointer.Move, mid+202, 500)
	g.pointer(pointer.Release, mid+202, 500)
	if got := edge(); got != mid+200 {
		t.Fatalf("dragged to %v, want %v", got, mid+200)
	}
	g.now += time.Second
	g.pointer(pointer.Press, mid+200, 500)
	g.pointer(pointer.Move, 1990, 500)
	g.pointer(pointer.Release, 1990, 500)
	if got := edge(); got != 2000-paneMin {
		t.Fatalf("dragged to %v, want the right pane's minimum at %v", got, 2000-paneMin)
	}
	g.now += time.Second
	for range 2 {
		g.pointer(pointer.Press, 2000-paneMin, 500)
		g.pointer(pointer.Release, 2000-paneMin, 500)
	}
	if got := edge(); got != mid {
		t.Fatalf("double-click: %v, want %v", got, mid)
	}
}

// content is a context the size of the area beside the sidebar.
func (g *paneRig) content() C {
	gtx := g.gtx()
	gtx.Source = input.Source{}
	gtx.Constraints = layout.Exact(image.Pt(g.u.contentW, g.size.Y))
	return gtx
}

// TestReconnectViews: a login reconnects the account; its sessions reopen in
// their panes even when the focus moved meanwhile.
func TestReconnectViews(t *testing.T) {
	g := newPaneRig(t)
	g.u.openBeside(g.gtx(), g.rows[2]) // both on account A
	g.frame()
	old := g.a.active
	for _, v := range g.a.views() {
		v.reopen = &SessionInfo{ID: v.active.ID, CWD: "/tmp", Acct: v.active.Acct}
		delete(g.a.sessions, skey(v.active.Acct, v.active.ID))
		v.active, v.draftAcct = nil, g.a.accounts[0]
	}
	g.frame()
	g.key("1", key.ModShortcut)
	g.a.reopenViews(g.a.accounts[0], "Reconnected")
	g.frame()
	g.want("reopened", "[one]", "three")
	if g.a.others[0].active == old {
		t.Fatal("still showing the session of the old connection")
	}
}
