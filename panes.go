package main

// Side-by-side conversations: up to maxPanes panes, each with its own message
// box, selection, find bar and popups. One pane has the focus: the sidebar,
// dropped files and the shortcuts act on it. The rest of the UI code works on
// "the current pane" (UI embeds *pane, App embeds its view); within switches
// it while another pane is laid out.

import (
	"image"
	"slices"
	"strings"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

const (
	maxPanes = 4
	paneMin  = 360 // dp; with less room than this each, only the focused pane shows
)

// view is what a pane shows. The focused pane's is App's own; the others' are
// listed in App.others. Guarded by the app lock.
type view struct {
	active *Session
	// account used for the "new session" draft when no session is active
	draftAcct *Account
	reopen    *SessionInfo // to open again once its account has reconnected (auth.go)
}

// views lists every pane's view, the focused one first.
func (app *App) views() []*view {
	return append([]*view{&app.view}, app.others...)
}

// pane is the UI state each conversation on screen has for itself.
type pane struct {
	view             // up to date only while the pane isn't the current one
	weight   float32 // its share of the width, relative to the others'
	hadFocus bool    // its message box had the keyboard last frame
	discard  time.Time

	splitBtn, closeBtn, nextBtn widget.Clickable
	edge                        paneEdge // the divider on its right

	themeBtn   widget.Clickable
	quotaBtn   widget.Clickable // the usage ring (hover shows details)
	editor     widget.Editor
	dirEd      widget.Editor
	sendBtn    widget.Clickable
	stopBtn    widget.Clickable
	modeBtn    widget.Clickable
	pending    []*Attachment
	draft      *Session
	lastActive *Session

	selOwner  *msgText
	menuOwner *msgText // message whose right-click menu is open
	menuPos   image.Point
	menu      textMenu
	find      findState // Ctrl+F (find.go)

	// slash-command popup
	slashIdx    int
	slashHidden string // editor text for which the popup was dismissed
	slashBtns   []*widget.Clickable

	// @-path popup
	atCur    []string // completions for this frame
	atIdx    int
	atHidden string // text+query for which Esc closed the popup
	atBtns   []*widget.Clickable

	// dropdown menus (model, mode, ...)
	ddOpen  string
	ddStart widget.Clickable // "Use ... for new sessions" in the open menu
	ddBtns  map[string]*widget.Clickable
	ddItems map[string]*widget.Clickable

	recallIdx  int    // which earlier message ↑ brought back (0 = none)
	recallText string // its text, to tell whether the box was edited since

	editorH        int   // height of the editor box last frame (for anchoring the slash popup)
	composerW      int   // width of the message box's column (px)
	liveItem       *Item // last item of a busy session (thinking shown expanded)
	transcriptH    int   // transcript height last frame (page size for PgUp/PgDn)
	promptOverflow bool  // the message box is full height and scrolls (last frame)
	sideMargin     int   // empty space beside the centred column (text selection extends into it)
	// While a transcript item is laid out: the part of it that's on screen, in
	// the item's coordinates (cull is false elsewhere). Long messages only
	// paint their text near this range.
	cull           bool
	visTop, visBot int
}

type paneEdge struct {
	hovered, dragging bool
	grab              float32 // pointer's distance from the edge when the drag began (px)
	pressAt           time.Duration
}

func newPane() *pane {
	p := &pane{weight: 1, ddBtns: map[string]*widget.Clickable{}, ddItems: map[string]*widget.Clickable{}}
	p.dirEd.SingleLine = true
	p.editor.Submit = true
	return p
}

// within runs f with p as the current pane.
func (u *UI) within(p *pane, f func()) {
	if p == u.pane {
		f()
		return
	}
	cur := u.pane
	cur.view, u.app.view, u.pane = u.app.view, p.view, p
	f()
	p.view, u.app.view, u.pane = u.app.view, cur.view, cur
}

// focusPane makes p the focused pane and gives its message box the keyboard.
func (u *UI) focusPane(gtx C, p *pane) {
	if p != u.focus {
		u.ddOpen, u.menuOwner = "", nil
		u.focus.view, u.app.view = u.app.view, p.view
		u.pane, u.focus = p, p
		u.syncViews()
	}
	gtx.Execute(key.FocusCmd{Tag: &p.editor})
}

// syncViews tells the app what the unfocused panes show.
func (u *UI) syncViews() {
	u.app.others = nil
	for _, p := range u.panes {
		if p != u.focus {
			u.app.others = append(u.app.others, &p.view)
		}
	}
}

// paneShowing returns the pane that has r open, or nil.
func (u *UI) paneShowing(r *SessionInfo) *pane {
	for _, p := range u.panes {
		s := p.active
		if p == u.pane {
			s = u.app.active
		}
		if s != nil && s.Acct == r.Acct && s.ID == r.ID {
			return p
		}
	}
	return nil
}

// openRow opens r in the focused pane, or goes to the pane that already has it:
// a session's scroll position and buttons exist only once.
func (u *UI) openRow(gtx C, r *SessionInfo) {
	if p := u.paneShowing(r); p != nil {
		u.focusPane(gtx, p)
		return
	}
	u.app.openSession(r)
}

// openBeside opens r in a new pane.
func (u *UI) openBeside(gtx C, r *SessionInfo) {
	blank := u.app.active == nil && u.app.draftAcct == nil
	if u.paneShowing(r) == nil && !blank && !u.addPane(gtx) {
		return
	}
	u.openRow(gtx, r)
}

func (u *UI) canSplit(gtx C) bool {
	return len(u.panes) < maxPanes && u.contentW >= (len(u.panes)+1)*gtx.Dp(paneMin)
}

// addPane adds an empty pane right of the focused one and focuses it. It
// reports false when there's no room.
func (u *UI) addPane(gtx C) bool {
	if !u.canSplit(gtx) {
		if len(u.panes) >= maxPanes {
			u.app.setToast("That's all the panes there are room for")
		} else {
			u.app.setToast("The window is too narrow for another pane")
		}
		return false
	}
	p := newPane()
	p.weight = 0
	for _, o := range u.panes {
		p.weight += o.weight / float32(len(u.panes)) // an average share
	}
	u.panes = slices.Insert(u.panes, slices.Index(u.panes, u.focus)+1, p)
	u.focusPane(gtx, p)
	return true
}

// splitPane adds a pane with a new session, on the new-session button's account.
func (u *UI) splitPane(gtx C) {
	if u.app.active == nil && u.app.draftAcct == nil {
		return // nothing to put a second one beside
	}
	if u.addPane(gtx) {
		u.app.draftAcct = u.app.newAccount()
	}
}

func (p *pane) unsent() bool {
	return strings.TrimSpace(p.editor.Text()) != "" || len(p.pending) > 0
}

// closePane removes p from the window. Its session stays open and keeps
// working. An unsent message takes a second close, since it would be lost.
func (u *UI) closePane(gtx C, p *pane) {
	i := slices.Index(u.panes, p)
	if i < 0 || len(u.panes) < 2 {
		return
	}
	if p.unsent() && gtx.Now.Sub(p.discard) > 5*time.Second {
		p.discard = gtx.Now
		u.app.setToast("Unsent message: close the pane again to discard it")
		return
	}
	u.panes = slices.Delete(u.panes, i, i+1)
	if p == u.focus {
		u.focusPane(gtx, u.panes[min(i, len(u.panes)-1)])
	}
	u.syncViews()
}

// updatePanes handles the panes' focus, buttons and shortcuts. Called at the
// start of a frame, before anything is laid out.
func (u *UI) updatePanes(gtx C) {
	covered := u.pickerAcct != nil || u.accts.open // a full-page screen hides the panes
	for _, p := range slices.Clone(u.panes) {
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: p, Kinds: pointer.Press})
			if !ok {
				break
			}
			if e, ok := ev.(pointer.Event); ok && e.Kind == pointer.Press && p != u.focus {
				u.focusPane(gtx, p) // what was pressed may still take the keyboard for itself
			}
		}
		has := gtx.Focused(&p.editor)
		if has && !p.hadFocus && p != u.focus { // reached with the keyboard
			u.focusPane(gtx, p)
		}
		p.hadFocus = has
		if p.splitBtn.Clicked(gtx) {
			u.splitPane(gtx)
		}
		if p.nextBtn.Clicked(gtx) {
			u.focusPane(gtx, u.panes[(slices.Index(u.panes, u.focus)+1)%len(u.panes)])
		}
		if p.closeBtn.Clicked(gtx) {
			u.closePane(gtx, p)
		}
	}
	filters := []event.Filter{
		key.Filter{Name: "\\", Required: key.ModShortcut},
		key.Filter{Name: "W", Required: key.ModShortcut},
	}
	for i := range maxPanes {
		filters = append(filters, key.Filter{Name: key.Name(rune('1' + i)), Required: key.ModShortcut})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press || covered {
			continue
		}
		switch e.Name {
		case "\\":
			u.splitPane(gtx)
		case "W":
			u.closePane(gtx, u.focus)
		default:
			if i := int(e.Name[0] - '1'); i < len(u.panes) {
				u.focusPane(gtx, u.panes[i])
			}
		}
	}
	// a pane whose session or account was removed closes, unless it's the last
	// one or has an unsent message
	for _, p := range slices.Clone(u.panes) {
		v := &p.view
		if p == u.focus {
			v = &u.app.view
		}
		if len(u.panes) < 2 || v.active != nil || v.draftAcct != nil {
			continue
		}
		if p.unsent() {
			v.draftAcct = u.app.newAccount()
		} else {
			u.closePane(gtx, p)
		}
	}
}

// shownPanes are the panes on screen: all of them, or only the focused one
// when the window is too narrow.
func (u *UI) shownPanes(gtx C) []*pane {
	if len(u.panes) > 1 && u.contentW < len(u.panes)*gtx.Dp(paneMin) {
		return []*pane{u.focus}
	}
	return u.panes
}

// paneEdges places the panes in width w: pane i spans edges[i] to edges[i+1].
// None is narrower than least (as long as they all fit).
func paneEdges(weights []float32, w, least int) []int {
	n := len(weights)
	small := make([]bool, n)
	widths := make([]float32, n)
	for again := true; again; {
		again = false
		room, sum := float32(w), float32(0)
		for i, v := range weights {
			if small[i] {
				room -= float32(least)
			} else {
				sum += v
			}
		}
		for i, v := range weights {
			widths[i] = float32(least)
			if !small[i] {
				widths[i] = room * v / sum
				if widths[i] < float32(least) && w >= n*least {
					small[i], again = true, true
				}
			}
		}
	}
	edges := make([]int, n+1)
	at := float32(0)
	for i, v := range widths {
		at += v
		edges[i+1] = int(at + 0.5)
	}
	edges[n] = w
	return edges
}

// layoutPanes draws the conversations side by side.
func (u *UI) layoutPanes(gtx C) D {
	size := gtx.Constraints.Max
	panes := u.shownPanes(gtx)
	edges := u.updateEdges(gtx, panes)
	for i, p := range panes {
		area := image.Rect(edges[i], 0, edges[i+1], size.Y)
		off := op.Offset(area.Min).Push(gtx.Ops)
		cl := clip.Rect{Max: area.Size()}.Push(gtx.Ops)
		event.Op(gtx.Ops, p) // encloses the pane, so it hears of every press in it
		g := gtx
		g.Constraints.Min.X, g.Constraints.Max.X = area.Dx(), area.Dx()
		u.within(p, func() {
			was := u.app.view
			u.usePalette(u.activeAccount())
			fillRect(g, u.p.Bg, area.Size(), 0)
			s := u.app.active
			if s == nil && u.app.draftAcct != nil {
				s = u.draftFor(u.app.draftAcct)
			}
			if s == nil {
				u.layoutWelcome(g)
			} else {
				u.layoutSession(g, s)
			}
			if p == u.focus && len(panes) > 1 {
				u.layoutDropOverlay(g)
			}
			if u.app.view != was {
				gtx.Execute(op.InvalidateCmd{})
			}
		})
		cl.Pop()
		off.Pop()
	}
	u.usePalette(u.activeAccount())
	u.layoutEdges(gtx, panes, edges)
	return D{Size: size}
}

// updateEdges handles dragging the dividers and returns where the panes go.
// Double-clicking one makes all panes equally wide.
func (u *UI) updateEdges(gtx C, panes []*pane) []int {
	w, least := gtx.Constraints.Max.X, gtx.Dp(paneMin)
	place := func() []int {
		var ws []float32
		for _, p := range panes {
			ws = append(ws, p.weight)
		}
		return paneEdges(ws, w, least)
	}
	edges := place()
	for i, p := range panes[:len(panes)-1] {
		r := &p.edge
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: r,
				Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Enter | pointer.Leave})
			if !ok {
				break
			}
			e, ok := ev.(pointer.Event)
			if !ok {
				continue
			}
			switch e.Kind {
			case pointer.Enter:
				r.hovered = true
			case pointer.Leave:
				r.hovered = false
			case pointer.Press:
				if e.Source == pointer.Mouse && e.Buttons != pointer.ButtonPrimary {
					continue
				}
				if r.pressAt > 0 && e.Time-r.pressAt < 400*time.Millisecond { // double-click
					r.pressAt, r.dragging = 0, false
					for _, p := range u.panes {
						p.weight = 1
					}
					edges = place()
					continue
				}
				r.pressAt, r.dragging = e.Time, true
				r.grab = e.Position.X - float32(edges[i+1])
			case pointer.Drag:
				at := int(e.Position.X - r.grab)
				if !r.dragging || at == edges[i+1] {
					continue
				}
				r.pressAt = 0 // a drag isn't the first half of a double-click
				at = max(min(at, edges[i+2]-least), edges[i]+least)
				for j, p := range panes { // from here on, weights are the widths on screen
					p.weight = float32(edges[j+1] - edges[j])
				}
				p.weight = float32(at - edges[i])
				panes[i+1].weight = float32(edges[i+2] - at)
				edges = place()
			case pointer.Release, pointer.Cancel:
				r.dragging = false
			}
		}
	}
	return edges
}

// layoutEdges draws the dividers and their drag strips, over the panes. Like
// the sidebar's edge, they use the window's coordinates, which don't move.
func (u *UI) layoutEdges(gtx C, panes []*pane, edges []int) {
	size := gtx.Constraints.Max
	for i, p := range panes[:len(panes)-1] {
		r, x := &p.edge, edges[i+1]
		c, half := mix(u.p.Bg, u.p.Fg, 0.2), max(gtx.Dp(1)/2, 1)
		if r.hovered || r.dragging {
			c, half = withAlpha(u.p.Accent, 0xb0), gtx.Dp(1)
		}
		line := op.Offset(image.Pt(x-half, 0)).Push(gtx.Ops)
		fillRect(gtx, c, image.Pt(2*half, size.Y), 0)
		line.Pop()
		area := image.Rect(x-gtx.Dp(4), 0, x+gtx.Dp(4), size.Y)
		if r.dragging {
			area = image.Rectangle{Max: size} // keeps the resize cursor while dragging
		}
		cl := clip.Rect(area).Push(gtx.Ops)
		pointer.CursorColResize.Add(gtx.Ops)
		event.Op(gtx.Ops, r)
		cl.Pop()
	}
}

// usePalette sets the colors for what's laid out next.
func (u *UI) usePalette(a *Account) {
	u.p = a.Pal
	u.th.Palette = material.Palette{Bg: u.p.Bg, Fg: u.p.Fg, ContrastBg: u.p.Accent, ContrastFg: u.p.OnAcc}
}

// paneButtons are the header's buttons for splitting, switching and closing.
func (u *UI) paneButtons(gtx C) D {
	icon := func(btn *widget.Clickable, draw func(gtx C, s int)) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 6}.Layout(gtx, func(gtx C) D {
				return btn.Layout(gtx, func(gtx C) D {
					pointer.CursorPointer.Add(gtx.Ops)
					sz := gtx.Dp(28)
					if btn.Hovered() {
						fillRect(gtx, mix(u.p.Bg, u.p.Fg, 0.14), image.Pt(sz, sz), gtx.Dp(6))
					}
					draw(gtx, sz)
					return D{Size: image.Pt(sz, sz)}
				})
			})
		})
	}
	dim := mix(u.p.Bg, u.p.Fg, 0.72)
	var kids []layout.FlexChild
	if n := len(u.panes); n > 1 && len(u.shownPanes(gtx)) == 1 {
		txt := string(rune('1'+slices.Index(u.panes, u.pane))) + " of " + string(rune('0'+n))
		kids = append(kids, layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: 6}.Layout(gtx, func(gtx C) D {
				return u.button(gtx, &u.nextBtn, txt, u.p.Bg, dim, true)
			})
		}))
	}
	if u.canSplit(gtx) {
		kids = append(kids, icon(&u.splitBtn, func(gtx C, s int) { // a window split in two
			w, h, t := gtx.Dp(16), gtx.Dp(13), max(gtx.Dp(1.5), 1)
			defer op.Offset(image.Pt((s-w)/2, (s-h)/2)).Push(gtx.Ops).Pop()
			widget.Border{Color: dim, CornerRadius: 2, Width: 1.5}.Layout(gtx, func(gtx C) D { return D{Size: image.Pt(w, h)} })
			defer op.Offset(image.Pt((w-t)/2, 0)).Push(gtx.Ops).Pop()
			fillRect(gtx, dim, image.Pt(t, h), 0)
		}))
	}
	if len(u.panes) > 1 {
		kids = append(kids, icon(&u.closeBtn, func(gtx C, s int) {
			gtx.Constraints = layout.Exact(image.Pt(s, s))
			layout.Center.Layout(gtx, u.label("✕", u.size*0.85, dim, true).Layout)
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
}
