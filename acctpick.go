package main

// The sidebar's new-session button. With several accounts, a color drop
// beside it shows which one the session will use. Clicking the
// drop lists the accounts; picking one only selects it, leaving the open
// conversation alone. The choice is saved as new_session_account.

import (
	"image"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/widget"
)

type acctPick struct {
	open       bool
	main, drop widget.Clickable
	catcher    int // event tag: a press outside the list closes it
}

// newAccount is the account the new-session button uses.
func (app *App) newAccount() *Account {
	for _, a := range app.accounts {
		if a.Cfg.Name == app.cfg.NewSessionAccount {
			return a
		}
	}
	return app.accounts[0]
}

// startNew opens a's new-session page.
func (u *UI) startNew(gtx C, a *Account) {
	app := u.app
	u.sideOpen = false
	app.active = nil
	app.draftAcct = a
	u.pickerAcct = nil
	u.accts.open = false
	u.draft = nil
	gtx.Execute(key.FocusCmd{Tag: &u.editor})
}

func (u *UI) updateAcctPick(gtx C) {
	p := &u.acctPick
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &p.catcher, Kinds: pointer.Press})
		if !ok {
			break
		}
		if _, ok := ev.(pointer.Event); ok {
			p.open = false
		}
	}
	if p.drop.Clicked(gtx) {
		p.open = !p.open
	}
	if p.main.Clicked(gtx) {
		p.open = false
		u.startNew(gtx, u.app.newAccount())
	}
	for _, a := range u.app.accounts {
		if a.newBtn.Clicked(gtx) {
			p.open = false
			if u.app.cfg.NewSessionAccount != a.Cfg.Name {
				u.app.cfg.NewSessionAccount = a.Cfg.Name
				saveConfig(u.app.cfg)
			}
		}
	}
}

// acctLines is the agent with the account's type (or name) smaller under it.
func (u *UI) acctLines(gtx C, a *Account, selected bool) D {
	dim := u.p.Dim
	if selected {
		dim = u.dimOn(u.acctHighlight(a))
	}
	name := u.label(a.agentName(), u.size*0.9, u.p.Fg, true)
	typ := u.label(u.app.subName(a), u.size*0.72, dim, false)
	name.MaxLines, typ.MaxLines = 1, 1
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(name.Layout), layout.Rigid(typ.Layout))
}

func (u *UI) layoutNewButton(gtx C) D {
	p := &u.acctPick
	a := u.app.newAccount()
	multi := len(u.app.accounts) > 1
	w := gtx.Constraints.Max.X
	bg, fg := a.Pal.Accent, a.Pal.OnAcc
	mainW, dropW := w, 0
	if multi { // neutral: only the drop has the account's color
		bg, fg = mix(u.p.Side, u.p.Fg, 0.1), u.p.Fg
		dropW = gtx.Dp(58)
		mainW = w - dropW - gtx.Dp(6)
	}
	fill := func(gtx C, btn *widget.Clickable, on bool) {
		c := bg
		if btn.Hovered() || on {
			c = mix(bg, fg, 0.15)
		}
		fillRect(gtx, c, gtx.Constraints.Min, gtx.Dp(8))
	}

	h := gtx.Dp(40)
	g := gtx
	g.Constraints = layout.Exact(image.Pt(mainW, h))
	p.main.Layout(g, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		fill(gtx, &p.main, false)
		return layout.Center.Layout(gtx, u.label("+ New session", u.size*0.9, fg, true).Layout)
	})
	if !multi {
		return D{Size: image.Pt(w, h)}
	}

	off := op.Offset(image.Pt(w-dropW, 0)).Push(gtx.Ops)
	g.Constraints = layout.Exact(image.Pt(dropW, h))
	p.drop.Layout(g, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		fill(gtx, &p.drop, p.open)
		return layout.Center.Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					s := gtx.Dp(18)
					fillRect(gtx, a.Pal.Accent, image.Pt(s, s), s/2)
					return D{Size: image.Pt(s+gtx.Dp(6), s)}
				}),
				layout.Rigid(u.label("▾", u.size*0.8, withAlpha(fg, 0xb0), true).Layout),
			)
		})
	})
	off.Pop()
	if p.open {
		u.layoutAcctList(gtx, a, h+gtx.Dp(4))
	}
	return D{Size: image.Pt(w, h)}
}

// layoutAcctList floats the accounts below the button, over the session list.
func (u *UI) layoutAcctList(gtx C, cur *Account, y int) {
	m := op.Record(gtx.Ops)
	big := clip.Rect{Min: image.Pt(-20000, -20000), Max: image.Pt(20000, 20000)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &u.acctPick.catcher)
	big.Pop()
	op.Defer(gtx.Ops, m.Stop())

	m = op.Record(gtx.Ops)
	off := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
	g := gtx
	g.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
	// a neutral border: the accent would be the open conversation's, not the next one's
	u.popupBoxIn(g, mix(u.p.Side, u.p.Fg, 0.3), func(gtx C) D {
		var kids []layout.FlexChild
		for _, a := range u.app.accounts {
			kids = append(kids, layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return hoverRowIn(gtx, &a.newBtn, a == cur, u.acctHighlight(a), func(gtx C) D {
					return layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D {
								s := gtx.Dp(14)
								fillRect(gtx, a.Pal.Accent, image.Pt(s, s), s/2)
								return D{Size: image.Pt(s+gtx.Dp(10), s)}
							}),
							layout.Flexed(1, func(gtx C) D {
								return u.acctLines(gtx, a, a == cur)
							}),
							layout.Rigid(func(gtx C) D {
								if a != cur {
									return D{}
								}
								return u.label("✓", u.size*0.9, u.p.Fg, true).Layout(gtx)
							}),
						)
					})
				})
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
	})
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}
