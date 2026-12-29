package main

// Find in conversation (Ctrl+F): a small bar over the top-right corner of the
// transcript. It searches your messages and Claude's replies as displayed
// (case-insensitive), shows "3 of 12", and selects the current match, which
// is scrolled into view. Enter / Shift+Enter (or the arrows) step through the
// matches; Esc closes the bar.

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"unicode"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type findMatch struct {
	item       int // index in Session.Items
	start, end int // rune offsets in the item's msgText (as in a selection)
}

type findState struct {
	open    bool
	editor  widget.Editor
	matches []findMatch
	cur     int
	pending bool // scroll the current match into view once its item is laid out

	// what the matches were computed from
	query string
	sess  *Session
	items int
	sig   string

	prev, next, close widget.Clickable
}

// findText is how an item's text is shown, so match offsets line up with the
// on-screen selection. ok is false for items find doesn't search.
func findText(it *Item) (src string, raw, ok bool) {
	switch it.Kind {
	case KUser:
		return strings.TrimSpace(it.Text), true, true
	case KAgent:
		return it.Text, false, true
	}
	return "", false, false
}

// flatText is a msgText's plain text with its global rune offsets: blocks
// joined by "\n", the same numbering anchor and caret use.
func flatText(m *msgText) []rune {
	var out []rune
	for i, b := range m.blocks {
		if i > 0 {
			out = append(out, '\n')
		}
		out = append(out, b.plain...)
	}
	return out
}

// findIn lists the case-insensitive, non-overlapping matches of q in text.
func findIn(text, q []rune) [][2]int {
	if len(q) == 0 || len(q) > len(text) {
		return nil
	}
	lower := func(rs []rune) []rune {
		out := make([]rune, len(rs))
		for i, r := range rs {
			out[i] = unicode.ToLower(r)
		}
		return out
	}
	t, p := lower(text), lower(q)
	var out [][2]int
	for i := 0; i+len(p) <= len(t); {
		if slices.Equal(t[i:i+len(p)], p) {
			out = append(out, [2]int{i, i + len(p)})
			i += len(p)
			continue
		}
		i++
	}
	return out
}

// openFind shows the bar (or refocuses it) with its text selected.
func (u *UI) openFind(gtx C) {
	f := &u.find
	f.open = true
	f.editor.SingleLine = true
	f.editor.SetCaret(f.editor.Len(), 0)
	gtx.Execute(key.FocusCmd{Tag: &f.editor})
}

func (u *UI) closeFind(gtx C) {
	f := &u.find
	f.open = false
	f.matches, f.query, f.pending = nil, "", false
	if u.selOwner != nil {
		u.selOwner.clear()
		u.selOwner = nil
	}
	gtx.Execute(key.FocusCmd{Tag: &u.editor})
}

// findKeys handles Ctrl+F anywhere, and Enter, Shift+Enter and Esc in the bar.
func (u *UI) findKeys(gtx C, s *Session) {
	f := &u.find
	for {
		filters := []event.Filter{
			key.Filter{Focus: &u.editor, Name: "F", Required: key.ModShortcut},
			key.Filter{Focus: &f.editor, Name: "F", Required: key.ModShortcut},
			key.Filter{Focus: &f.editor, Name: key.NameReturn, Optional: key.ModShift},
			key.Filter{Focus: &f.editor, Name: key.NameEnter, Optional: key.ModShift},
			key.Filter{Focus: &f.editor, Name: key.NameEscape},
		}
		if u.pane == u.focus {
			filters = append(filters, key.Filter{Name: "F", Required: key.ModShortcut})
		}
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		switch e.Name {
		case "F":
			u.openFind(gtx)
		case key.NameReturn, key.NameEnter:
			u.stepFind(s, !e.Modifiers.Contain(key.ModShift))
		case key.NameEscape:
			u.closeFind(gtx)
		}
	}
	if !f.open {
		return
	}
	if f.next.Clicked(gtx) {
		u.stepFind(s, true)
	}
	if f.prev.Clicked(gtx) {
		u.stepFind(s, false)
	}
	if f.close.Clicked(gtx) {
		u.closeFind(gtx)
		return
	}
	u.updateFind(s)
}

// updateFind recomputes the matches when the query or the conversation changed,
// keeping the current match when it still exists.
func (u *UI) updateFind(s *Session) {
	f := &u.find
	q := f.editor.Text()
	sig := ""
	if n := len(s.Items); n > 0 {
		sig = s.Items[n-1].Text // the last reply grows while Claude writes
	}
	if q == f.query && s == f.sess && len(s.Items) == f.items && sig == f.sig {
		return
	}
	queryChanged := q != f.query || s != f.sess
	var keep *findMatch
	if !queryChanged && f.cur < len(f.matches) {
		m := f.matches[f.cur]
		keep = &m
	}
	f.query, f.sess, f.items, f.sig = q, s, len(s.Items), sig
	f.matches = f.matches[:0]
	f.cur = 0
	if q == "" {
		if queryChanged {
			u.showMatch(s)
		}
		return
	}
	qr := []rune(q)
	for i, it := range s.Items {
		src, raw, ok := findText(it)
		if !ok {
			continue
		}
		it.mt.setSource(src, raw)
		for _, m := range findIn(flatText(&it.mt), qr) {
			f.matches = append(f.matches, findMatch{item: i, start: m[0], end: m[1]})
		}
	}
	switch {
	case keep != nil:
		for i, m := range f.matches {
			if m == *keep {
				f.cur = i
			}
		}
		return // same match: don't move the view while Claude writes
	case len(f.matches) > 0:
		// start from where you are reading
		first := s.list.Position.First
		for i, m := range f.matches {
			if m.item >= first {
				f.cur = i
				break
			}
		}
	}
	u.showMatch(s)
}

// stepFind moves to the next (or previous) match, wrapping around.
func (u *UI) stepFind(s *Session, forward bool) {
	f := &u.find
	u.updateFind(s)
	if len(f.matches) == 0 {
		return
	}
	if forward {
		f.cur = (f.cur + 1) % len(f.matches)
	} else {
		f.cur = (f.cur + len(f.matches) - 1) % len(f.matches)
	}
	u.showMatch(s)
}

// showMatch selects the current match and asks for it to be scrolled into view.
func (u *UI) showMatch(s *Session) {
	f := &u.find
	if u.selOwner != nil {
		u.selOwner.clear()
		u.selOwner = nil
	}
	if f.cur >= len(f.matches) {
		return
	}
	m := f.matches[f.cur]
	mt := &s.Items[m.item].mt
	mt.anchor, mt.caret = m.start, m.end
	u.selOwner = mt
	f.pending = true
}

// scrollToMatch puts the current match about a third of the way down the
// transcript. The block's position inside its message is only known once the
// message has been laid out, so the first frame scrolls to the message and the
// next one refines it. Called before the transcript list is laid out.
func (u *UI) scrollToMatch(gtx C, s *Session) {
	f := &u.find
	if !f.open || !f.pending || f.cur >= len(f.matches) {
		return
	}
	m := f.matches[f.cur]
	pos := &s.list.Position
	pos.First, pos.Offset, pos.BeforeEnd = m.item, 0, true
	for _, b := range s.Items[m.item].mt.blocks {
		if m.start >= b.base && m.start <= b.base+len(b.plain) {
			if b.layKey == ([3]int{}) {
				gtx.Execute(op.InvalidateCmd{}) // not laid out yet: try again next frame
				return
			}
			pos.Offset = max(b.org.Y-u.transcriptH/3, 0)
			break
		}
	}
	f.pending = false
}

// layoutFindBar draws the bar in the transcript's top-right corner.
func (u *UI) layoutFindBar(gtx C) D {
	f := &u.find
	if !f.open {
		return D{}
	}
	return layout.NE.Layout(gtx, func(gtx C) D {
		return layout.Inset{Top: 8, Right: 14}.Layout(gtx, func(gtx C) D {
			return u.popupBox(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						gtx.Constraints.Min.X = gtx.Dp(220)
						gtx.Constraints.Max.X = gtx.Dp(220)
						return layout.Inset{Left: 4, Right: 8}.Layout(gtx, func(gtx C) D {
							e := material.Editor(u.th, &f.editor, "Find in conversation")
							e.Font = u.font(false, false, false)
							e.TextSize = sp(u.size * 0.85)
							e.Color, e.HintColor = u.p.Fg, u.p.Dim
							e.SelectionColor = withAlpha(u.p.Accent, 0x55)
							return e.Layout(gtx)
						})
					}),
					layout.Rigid(func(gtx C) D {
						txt := ""
						switch {
						case f.editor.Len() == 0:
						case len(f.matches) == 0:
							txt = "No matches"
						default:
							txt = fmt.Sprintf("%d of %d", f.cur+1, len(f.matches))
						}
						gtx.Constraints.Min.X = gtx.Dp(76)
						return u.label(txt, u.size*0.72, u.p.Dim, false).Layout(gtx)
					}),
					layout.Rigid(func(gtx C) D { return u.findButton(gtx, &f.prev, "↑") }),
					layout.Rigid(func(gtx C) D { return u.findButton(gtx, &f.next, "↓") }),
					layout.Rigid(func(gtx C) D { return u.findButton(gtx, &f.close, "✕") }),
				)
			})
		})
	})
}

func (u *UI) findButton(gtx C, btn *widget.Clickable, txt string) D {
	return btn.Layout(gtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		col := u.p.Dim
		if btn.Hovered() {
			col = u.p.Accent
		}
		gtx.Constraints.Min = image.Pt(gtx.Dp(26), gtx.Dp(26))
		return layout.Center.Layout(gtx, u.label(txt, u.size*0.85, col, true).Layout)
	})
}
