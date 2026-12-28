package main

import (
	"fmt"
	"image"
	"image/color"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

type UI struct {
	testPromptSent bool // CCDESK_PROMPT was sent
	app            *App
	shaper         *text.Shaper
	th             *material.Theme
	p              Palette // palette of the active account (set every frame)

	sans, mono font.Typeface
	size       float32

	sideList   widget.List
	search     widget.Editor
	filterIdx  int // -1 = all accounts
	filterAll  widget.Clickable
	refreshBtn widget.Clickable
	// In a narrow window the sidebar hides behind a menu button in the
	// header; sideOpen shows the list until a session is picked.
	narrow       bool
	sideBtn      widget.Clickable
	sideOpen     bool
	sideResize   sideResize       // dragging the sidebar's edge (sideresize.go)
	sideW        int              // the sidebar's width this frame (px)
	scrim        widget.Clickable // dimmed area beside the overlaid list; closes it
	sideBack     widget.Clickable // keeps clicks on the list's background off the conversation
	testSideOpen bool
	sideP        float32   // slide progress of the overlaid list: 0 hidden, 1 shown
	sideT        time.Time // frame time sideP was last advanced

	editor     widget.Editor
	dirEd      widget.Editor
	sendBtn    widget.Clickable
	stopBtn    widget.Clickable
	modeBtn    widget.Clickable
	pending    []*Attachment
	draft      *Session
	lastActive *Session

	// theme picker
	pickerAcct  *Account
	pickerList  widget.List
	pickerClose widget.Clickable
	themeNames  []string
	themeBtns   map[string]*widget.Clickable
	palCache    map[string]Palette

	welcomeList widget.List
	selOwner    *msgText
	find        findState // Ctrl+F (find.go)

	// slash-command popup
	slashIdx    int
	slashHidden string // editor text for which the popup was dismissed
	slashBtns   []*widget.Clickable

	// dropdown menus (model, mode, ...)
	ddOpen  string
	ddBtns  map[string]*widget.Clickable
	ddItems map[string]*widget.Clickable

	// drag and drop
	dragOver       bool
	editorH        int
	testCopied     bool
	liveItem       *Item // last item of a busy session (thinking shown expanded)
	transcriptH    int   // transcript height last frame (page size for PgUp/PgDn)
	promptOverflow bool  // the message box is full height and scrolls (last frame)
	// While a transcript item is laid out: the part of it that's on screen, in
	// the item's coordinates (cull is false elsewhere). Long messages only
	// paint their text near this range.
	cull           bool
	visTop, visBot int
	menuOwner      *msgText // message whose right-click menu is open
	menuPos        image.Point
	menu           textMenu
	rowMenu        *SessionInfo // session whose right-click menu is open
	rowMenuPos     image.Point
	rowMenuW       rowMenu
	renaming       *SessionInfo
	renameEd       widget.Editor
	testRowDone    bool
	recallIdx      int      // which earlier message ↑ brought back (0 = none)
	recallText     string   // its text, to tell whether the box was edited since
	atCur          []string // @-path completions for this frame
	atIdx          int
	atHidden       string // text+query for which Esc closed the @ popup
	atBtns         []*widget.Clickable
	accts          accountsScreen
	pickerDraft    *acctDraft // accounts-screen card that opened the theme picker
	accentBtns     []*widget.Clickable
	accentDefault  widget.Clickable
	accentHex      widget.Editor
	bgBtns         []*widget.Clickable
	bgDefault      widget.Clickable
	bgHex          widget.Editor
	testMenuStage  int
	testMenuAt     time.Time
	sideMargin     int      // empty space beside the centred column (text selection extends into it) // height of the editor box last frame (for anchoring the slash popup)
	fontWarn       []string // configured fonts that weren't found (warning card until closed)
	fontWarnClose  widget.Clickable
}

func newUI(app *App) *UI {
	u := &UI{app: app, filterIdx: -1, themeBtns: map[string]*widget.Clickable{}, palCache: map[string]Palette{},
		ddBtns: map[string]*widget.Clickable{}, ddItems: map[string]*widget.Clickable{}}
	u.fontWarn = warnMissingFonts(app.cfg.Font, app.cfg.MonoFont)
	u.shaper = text.NewShaper()
	u.th = material.NewTheme()
	u.th.Shaper = u.shaper
	u.sans = font.Typeface(app.cfg.Font + symbolFallback)
	u.mono = font.Typeface(app.cfg.MonoFont + symbolFallback)
	u.th.Face = u.sans
	u.size = app.cfg.FontSize
	u.sideList.Axis = layout.Vertical
	u.pickerList.Axis = layout.Vertical
	u.welcomeList.Axis = layout.Vertical
	u.search.SingleLine = true
	u.dirEd.SingleLine = true
	u.editor.Submit = true
	return u
}

// ---------------------------------------------------------------------------
// helpers

func sp(v float32) unit.Sp { return unit.Sp(v) }

func (u *UI) font(bold, italic, mono bool) font.Font {
	f := font.Font{Typeface: u.sans}
	if mono {
		f.Typeface = u.mono
	}
	if bold {
		f.Weight = font.Bold
	}
	if italic {
		f.Style = font.Italic
	}
	return f
}

func (u *UI) label(txt string, size float32, c color.NRGBA, bold bool) material.LabelStyle {
	l := material.Label(u.th, sp(size), txt)
	l.Color = c
	l.Font = u.font(bold, false, false)
	l.Shaper = u.shaper
	return l
}

func fillRect(gtx C, c color.NRGBA, sz image.Point, r int) {
	defer clip.UniformRRect(image.Rectangle{Max: sz}, r).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, c)
}

// bgBox draws w on a rounded background.
func bgBox(gtx C, c color.NRGBA, radius unit.Dp, w layout.Widget) D {
	m := op.Record(gtx.Ops)
	d := w(gtx)
	call := m.Stop()
	fillRect(gtx, c, d.Size, gtx.Dp(radius))
	call.Add(gtx.Ops)
	return d
}

// borderBox draws w with a rounded border.
func borderBox(gtx C, c color.NRGBA, radius, width unit.Dp, w layout.Widget) D {
	return widget.Border{Color: c, CornerRadius: radius, Width: width}.Layout(gtx, w)
}

func material_(gtx C, c color.NRGBA) op.CallOp {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	return m.Stop()
}

// button draws a small pill button.
func (u *UI) button(gtx C, btn *widget.Clickable, txt string, bg, fg color.NRGBA, outline bool) D {
	return btn.Layout(gtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		b := bg
		if btn.Hovered() && !outline {
			b = mix(bg, u.p.Fg, 0.12)
		}
		in := layout.Inset{Top: 5, Bottom: 5, Left: 12, Right: 12}
		content := func(gtx C) D {
			return in.Layout(gtx, u.label(txt, u.size*0.82, fg, true).Layout)
		}
		if outline {
			c := withAlpha(fg, 0x70)
			if btn.Hovered() {
				c = fg
			}
			return borderBox(gtx, c, 6, 1, content)
		}
		return bgBox(gtx, b, 6, content)
	})
}

// hoverRow wraps w in a clickable with hover highlight.
func (u *UI) hoverRow(gtx C, btn *widget.Clickable, selected bool, w layout.Widget) D {
	return btn.Layout(gtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		m := op.Record(gtx.Ops)
		d := w(gtx)
		call := m.Stop()
		if selected {
			fillRect(gtx, u.p.Sel, d.Size, gtx.Dp(6))
		} else if btn.Hovered() {
			fillRect(gtx, withAlpha(u.p.Sel, 0x90), d.Size, gtx.Dp(6))
		}
		call.Add(gtx.Ops)
		return d
	})
}

func relTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
	return t.Local().Format("Jan 2")
}

// ---------------------------------------------------------------------------
// Frame

func (u *UI) activeAccount() *Account {
	app := u.app
	if app.active != nil {
		return app.active.Acct
	}
	if app.draftAcct != nil {
		return app.draftAcct
	}
	return app.accounts[0]
}

func (u *UI) Layout(gtx C) D {
	app := u.app
	a := u.activeAccount()
	u.p = a.Pal
	u.th.Palette = material.Palette{Bg: u.p.Bg, Fg: u.p.Fg, ContrastBg: u.p.Accent, ContrastFg: u.p.OnAcc}
	u.th.TextSize = sp(u.size)

	paint.Fill(gtx.Ops, u.p.Bg)
	defer u.layoutDropOverlay(gtx)

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		// account color strip across the top
		layout.Rigid(func(gtx C) D {
			sz := image.Pt(gtx.Constraints.Max.X, gtx.Dp(4))
			fillRect(gtx, u.p.Accent, sz, 0)
			return D{Size: sz}
		}),
		layout.Flexed(1, func(gtx C) D {
			u.narrow = gtx.Constraints.Max.X < gtx.Dp(narrowWidth)
			if !u.narrow {
				u.sideOpen = false
			} else if u.testSideOpen {
				u.testSideOpen, u.sideOpen = false, true
			}
			u.updateSideWidth(gtx)
			side := u.layoutSidebar
			if u.narrow {
				side = func(gtx C) D { return D{} } // floats over the conversation instead
			}
			d := layout.Flex{}.Layout(gtx,
				layout.Rigid(side),
				layout.Flexed(1, u.withFontWarning(func(gtx C) D {
					s := app.active
					if s == nil && app.draftAcct != nil {
						s = u.draftFor(app.draftAcct)
					}
					if u.pickerAcct == nil && !u.accts.open && s != nil {
						return u.layoutSession(gtx, s) // its header has the menu button
					}
					screen := func(gtx C) D {
						switch {
						case u.pickerAcct != nil:
							return u.layoutPicker(gtx)
						case u.accts.open:
							return u.layoutAccounts(gtx)
						}
						return u.layoutWelcome(gtx)
					}
					if !u.narrow {
						return screen(gtx)
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							return layout.Inset{Top: 10, Left: 12}.Layout(gtx, u.menuButton)
						}),
						layout.Flexed(1, screen),
					)
				})),
			)
			if u.stepSide(gtx) > 0 {
				u.layoutSideOverlay(gtx)
			}
			if !u.narrow || u.sideP == 1 {
				u.layoutSideEdge(gtx)
			}
			return d
		}),
	)
}

// sideSlide is how long the narrow-window list takes to slide in or out.
const sideSlide = 250 * time.Millisecond

// stepSide moves the list's slide toward open or closed and returns the
// progress; while it moves it asks for another frame.
func (u *UI) stepSide(gtx C) float32 {
	if !u.narrow {
		u.sideP, u.sideT = 0, time.Time{}
		return 0
	}
	var target float32
	if u.sideOpen {
		target = 1
	}
	if u.sideP != target {
		// after an idle spell the last frame is long ago: start from one frame's step
		dt := gtx.Now.Sub(u.sideT)
		if u.sideT.IsZero() || dt > 33*time.Millisecond {
			dt = 16 * time.Millisecond
		}
		step := float32(dt) / float32(sideSlide)
		if u.sideP < target {
			u.sideP = min(u.sideP+step, target)
		} else {
			u.sideP = max(u.sideP-step, target)
		}
		gtx.Execute(op.InvalidateCmd{})
	}
	u.sideT = gtx.Now
	return u.sideP
}

// layoutSideOverlay draws the session list over the conversation (narrow
// window), sliding in from the left, with a dimmed area beside it that
// closes it when clicked.
func (u *UI) layoutSideOverlay(gtx C) {
	// stepSide already ran this frame: a close from here (dimmed area, or a
	// pick in the list) must ask for the next frame or the slide waits for input
	was := u.sideOpen
	defer func() {
		if u.sideOpen != was {
			gtx.Execute(op.InvalidateCmd{})
		}
	}()
	if u.scrim.Clicked(gtx) {
		u.sideOpen = false
	}
	t := 1 - u.sideP
	e := 1 - t*t*t // ease out: fast start, gentle stop
	gtx.Constraints.Min = gtx.Constraints.Max
	u.scrim.Layout(gtx, func(gtx C) D {
		fillRect(gtx, withAlpha(u.p.Bg, uint8(0x90*e)), gtx.Constraints.Max, 0)
		return D{Size: gtx.Constraints.Max}
	})
	g := gtx
	g.Constraints.Min = image.Point{}
	off := op.Offset(image.Pt(-int(float32(u.sideW)*(1-e)), 0)).Push(gtx.Ops)
	u.sideBack.Layout(g, func(gtx C) D { return u.layoutSidebar(gtx) })
	off.Pop()
}

func (u *UI) draftFor(a *Account) *Session {
	if u.draft == nil || u.draft.Acct != a || u.draft.ID != "" {
		u.draft = newSession(a, "", expandHome(a.Cfg.DefaultDir), "New session")
		u.draft.list.Axis = layout.Vertical
		u.draft.Commands = a.Commands
		u.dirEd.SetText(shortenHome(u.draft.CWD))
	}
	u.app.fillDraft(u.draft)
	return u.draft
}

// ---------------------------------------------------------------------------
// Sidebar

// narrowWidth is the window width (dp) below which the sidebar collapses.
const narrowWidth = 900

// menuButton is the hamburger that shows/hides the session list in a narrow window.
func (u *UI) menuButton(gtx C) D {
	if u.sideBtn.Clicked(gtx) {
		u.sideOpen = !u.sideOpen
	}
	return u.sideBtn.Layout(gtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		c := u.p.Dim
		if u.sideBtn.Hovered() || u.sideOpen {
			c = u.p.Fg
		}
		bw, bh, gap := gtx.Dp(20), gtx.Dp(2), gtx.Dp(5)
		pad := gtx.Dp(4)
		for i := range 3 {
			off := op.Offset(image.Pt(pad, pad+i*(bh+gap))).Push(gtx.Ops)
			fillRect(gtx, c, image.Pt(bw, bh), 1)
			off.Pop()
		}
		return D{Size: image.Pt(bw+2*pad, 3*bh+2*gap+2*pad)}
	})
}

func (u *UI) layoutSidebar(gtx C) D {
	app := u.app
	w := u.sideW
	gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))
	fillRect(gtx, u.p.Side, gtx.Constraints.Max, 0)

	multi := len(app.accounts) > 1
	if u.refreshBtn.Clicked(gtx) {
		for _, a := range app.accounts {
			go app.refreshSessions(a)
		}
	}
	if u.accts.gear.Clicked(gtx) {
		u.sideOpen = false
		u.pickerAcct = nil
		if u.accts.open {
			u.accts.open = false
		} else {
			u.openAccounts()
		}
	}
	if u.filterAll.Clicked(gtx) {
		u.filterIdx = -1
	}
	for _, a := range app.accounts {
		if a.newBtn.Clicked(gtx) {
			u.sideOpen = false
			app.active = nil
			app.draftAcct = a
			u.pickerAcct = nil
			u.accts.open = false
			u.draft = nil
			gtx.Execute(key.FocusCmd{Tag: &u.editor})
		}
		if a.filter.Clicked(gtx) {
			if u.filterIdx == a.Idx {
				u.filterIdx = -1
			} else {
				u.filterIdx = a.Idx
			}
		}
	}

	rows := app.allSessions(u.filterIdx, u.search.Text())
	if v := os.Getenv("CCDESK_TESTROWMENU"); v != "" && !u.testRowDone && len(rows) > 1 { // debug
		u.testRowDone = true
		if v == "rename" {
			u.startRename(gtx, rows[1])
		} else {
			u.rowMenu, u.rowMenuPos = rows[1], image.Pt(gtx.Dp(90), gtx.Dp(20))
		}
	}
	for _, r := range rows {
		if r.click.Clicked(gtx) {
			u.sideOpen = false
			u.pickerAcct = nil
			u.accts.open = false
			app.openSession(r)
		}
	}

	return layout.UniformInset(10).Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			// New-session buttons, one per account, in the account's own color
			layout.Rigid(func(gtx C) D {
				// the agent, with the account's name smaller under it
				text := func(a *Account) layout.Widget {
					line := func(txt string, size float32, c color.NRGBA, bold bool) layout.FlexChild {
						l := u.label(txt, size, c, bold)
						l.MaxLines = 1
						return layout.Rigid(l.Layout)
					}
					kids := []layout.FlexChild{line("+ New session", u.size*0.9, a.Pal.OnAcc, true)}
					if multi {
						kids[0] = line("+ "+a.agentName(), u.size*0.9, a.Pal.OnAcc, true)
						kids = append(kids, line(app.subName(a), u.size*0.72, a.Pal.OnAcc, false))
					}
					return func(gtx C) D {
						return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, kids...)
					}
				}
				var natural []int
				textH := 0 // every button is as tall as the tallest
				for _, a := range app.accounts {
					g := gtx
					g.Constraints.Min = image.Point{}
					m := op.Record(gtx.Ops) // only measured, not drawn
					d := text(a)(g)
					textH = max(textH, d.Size.Y)
					m.Stop()
					natural = append(natural, d.Size.X+gtx.Dp(16))
				}
				gap := gtx.Dp(8)
				x, y, i := 0, 0, 0
				for _, row := range fillRows(natural, gtx.Constraints.Max.X, gap) {
					rowH := 0
					x = 0
					for _, w := range row {
						a := app.accounts[i]
						i++
						g := gtx
						g.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
						off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
						d := a.newBtn.Layout(g, func(gtx C) D {
							pointer.CursorPointer.Add(gtx.Ops)
							bg := a.Pal.Accent
							if a.newBtn.Hovered() {
								bg = mix(bg, a.Pal.OnAcc, 0.15)
							}
							return bgBox(gtx, bg, 8, func(gtx C) D {
								return layout.Inset{Top: 7, Bottom: 7, Left: 6, Right: 6}.Layout(gtx, func(gtx C) D {
									gtx.Constraints.Min.Y = textH
									return layout.Center.Layout(gtx, text(a))
								})
							})
						})
						off.Pop()
						x += w + gap
						rowH = max(rowH, d.Size.Y)
					}
					y += rowH + gap
				}
				return D{Size: image.Pt(gtx.Constraints.Max.X, max(0, y-gap))}
			}),
			layout.Rigid(func(gtx C) D {
				if !multi {
					return D{}
				}
				return layout.Spacer{Height: 10}.Layout(gtx)
			}),
			// account filter chips (only with several accounts)
			layout.Rigid(func(gtx C) D {
				if !multi {
					return D{}
				}
				// "All", or an account's pill: just its color, the same as its button above
				chip := func(btn *widget.Clickable, txt string, on bool, acc color.NRGBA) layout.Widget {
					return func(gtx C) D {
						return btn.Layout(gtx, func(gtx C) D {
							pointer.CursorPointer.Add(gtx.Ops)
							fg := u.p.Dim
							in := func(gtx C) D {
								return layout.Inset{Top: 3, Bottom: 3, Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
									l := u.label("All", u.size*0.78, fg, on)
									if txt == "" { // as tall as "All"
										m := op.Record(gtx.Ops)
										d := l.Layout(gtx)
										m.Stop()
										s := gtx.Dp(12)
										d.Size.X = s + gtx.Dp(8)
										off := op.Offset(image.Pt(gtx.Dp(4), (d.Size.Y-s)/2)).Push(gtx.Ops)
										fillRect(gtx, acc, image.Pt(s, s), s/2)
										off.Pop()
										return D{Size: d.Size}
									}
									return l.Layout(gtx)
								})
							}
							if on {
								fg = u.p.Fg
								line := u.p.Fg
								if acc.A != 0 {
									line = acc
								}
								return borderBox(gtx, line, 12, 1.5, func(gtx C) D { return bgBox(gtx, u.p.Sel, 12, in) })
							}
							c := withAlpha(u.p.Dim, 0x50)
							if btn.Hovered() {
								c = u.p.Dim
							}
							return borderBox(gtx, c, 12, 1, in)
						})
					}
				}
				filter := func(gtx C) D {
					return layout.Inset{Top: 3, Bottom: 3, Right: 3}.Layout(gtx, u.label("Filter:", u.size*0.78, u.p.Dim, false).Layout)
				}
				chips := []layout.Widget{filter, chip(&u.filterAll, "All", u.filterIdx == -1, color.NRGBA{})}
				for _, a := range app.accounts {
					chips = append(chips, chip(&a.filter, "", u.filterIdx == a.Idx, a.Pal.Accent))
				}
				return flow(gtx, gtx.Dp(5), chips)
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			// search, with the refresh button beside it
			layout.Rigid(func(gtx C) D {
				top := unit.Dp(10)
				if multi {
					top = 0
				}
				return layout.Inset{Top: top}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, u.searchBox),
						layout.Rigid(layout.Spacer{Width: 6}.Layout),
						layout.Rigid(func(gtx C) D { return u.button(gtx, &u.refreshBtn, "↻", u.p.Side, u.p.Dim, true) }),
					)
				})
			}),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			// session list
			layout.Flexed(1, func(gtx C) D {
				l := material.List(u.th, &u.sideList)
				l.AnchorStrategy = material.Overlay
				return l.Layout(gtx, len(rows), func(gtx C, i int) D {
					return u.sessionRow(gtx, rows[i])
				})
			}),
			// connector status
			layout.Rigid(func(gtx C) D {
				var parts []string
				for _, a := range app.accounts {
					switch {
					case a.Status == "starting":
						parts = append(parts, app.who(a)+": connecting…")
					case a.Status != "":
						parts = append(parts, app.who(a)+": "+a.Status)
					}
				}
				if len(parts) == 0 {
					n := 0
					for _, a := range app.accounts {
						n += len(a.Sessions)
					}
					parts = append(parts, fmt.Sprintf("%d sessions", n))
				}
				return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, u.label(strings.Join(parts, " · "), u.size*0.72, u.p.Dim, false).Layout),
						// the running version, small and faint, beside Accounts
						layout.Rigid(u.label(shortVersion(), u.size*0.62, withAlpha(u.p.Dim, 0xa0), false).Layout),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Rigid(func(gtx C) D {
							fg := u.p.Dim
							if u.accts.open {
								fg = u.p.Accent
							}
							return u.button(gtx, &u.accts.gear, "⚙ Accounts", u.p.Side, fg, true)
						}),
					)
				})
			}),
		)
	})
}

func (u *UI) sessionRow(gtx C, r *SessionInfo) D {
	app := u.app
	selected := app.active != nil && app.active.Acct == r.Acct && app.active.ID == r.ID
	u.rowMenuEvents(gtx, r)
	if u.renaming == r {
		return u.renameRow(gtx, r)
	}
	return layout.Inset{Bottom: 2}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		// record the row so a right-click area can enclose it (keeping the row clickable)
		m := op.Record(gtx.Ops)
		d := u.hoverRow(gtx, &r.click, selected, func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				// account stripe
				layout.Rigid(func(gtx C) D {
					m := op.Record(gtx.Ops)
					d := layout.Spacer{Width: 4}.Layout(gtx)
					m.Stop()
					return d
				}),
				layout.Flexed(1, func(gtx C) D {
					m := op.Record(gtx.Ops)
					d := layout.Inset{Top: 7, Bottom: 7, Left: 12, Right: 8}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx C) D {
								l := u.label(r.Title, u.size*0.88, u.p.Fg, selected)
								l.MaxLines = 1
								return l.Layout(gtx)
							}),
							layout.Rigid(func(gtx C) D {
								meta := fmt.Sprintf("%s · %s", shortenHome(r.CWD), relTime(r.Updated))
								if len(app.accounts) > 1 {
									meta = r.Acct.agentName() + " " + app.subName(r.Acct) + " · " + meta
								}
								l := u.label(meta, u.size*0.7, u.p.Dim, false)
								l.MaxLines = 1
								return l.Layout(gtx)
							}),
						)
					})
					call := m.Stop()
					// stripe in the session's account color, full row height
					if len(app.accounts) > 1 {
						fillRect(gtx, r.Acct.Pal.Accent, image.Pt(gtx.Dp(4), d.Size.Y), gtx.Dp(2))
					}
					call.Add(gtx.Ops)
					return d
				}),
			)
		})
		call := m.Stop()
		area := clip.Rect{Max: d.Size}.Push(gtx.Ops)
		event.Op(gtx.Ops, r)
		call.Add(gtx.Ops)
		area.Pop()
		if u.rowMenu == r {
			u.layoutRowMenu(gtx, r)
		}
		return d
	})
}

// ---------------------------------------------------------------------------
// Welcome

func (u *UI) layoutWelcome(gtx C) D {
	return layout.Center.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(u.label("Pick a session on the left, or start a new one.", u.size, u.p.Dim, false).Layout),
		)
	})
}

// ---------------------------------------------------------------------------
// Session view

func (u *UI) layoutSession(gtx C, s *Session) D {
	app := u.app
	a := s.Acct
	if a.themeBtn.Clicked(gtx) {
		u.openPicker(a)
	}
	// before the composer: Flex lays out the (rigid) editor first, and it would eat PgUp/PgDn
	u.scrollKeys(gtx, s)
	u.findKeys(gtx, s)
	if s != u.lastActive {
		u.lastActive = s
		gtx.Execute(key.FocusCmd{Tag: &u.editor})
	}
	_ = app
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return u.layoutHeader(gtx, s) }),
		layout.Flexed(1, func(gtx C) D { return u.layoutTranscript(gtx, s) }),
		layout.Rigid(func(gtx C) D { return u.layoutComposer(gtx, s) }),
	)
}

func (u *UI) layoutHeader(gtx C, s *Session) D {
	a := s.Acct
	pill := func(gtx C) D {
		multi := len(u.app.accounts) > 1
		if !multi && a.Plan == "" {
			return D{}
		}
		return bgBox(gtx, u.p.Accent, 6, func(gtx C) D {
			// the agent, then the account and plan smaller: "Claude  Personal · Pro"
			var rest []string
			if multi {
				rest = append(rest, u.app.subName(a))
			}
			if p := strings.TrimPrefix(a.Plan, "Claude "); p != "" && !(multi && strings.EqualFold(p, rest[0])) { // not "Enterprise · Enterprise"
				rest = append(rest, p)
			}
			return layout.Inset{Top: 3, Bottom: 3, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
					layout.Rigid(u.label(a.agentName(), u.size*0.82, u.p.OnAcc, true).Layout),
					layout.Rigid(func(gtx C) D {
						if len(rest) == 0 {
							return D{}
						}
						return layout.Inset{Left: 7}.Layout(gtx,
							u.label(strings.Join(rest, " · "), u.size*0.72, u.p.OnAcc, false).Layout)
					}),
				)
			})
		})
	}
	title := func(lines int) layout.Widget {
		return func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					l := u.label(s.Title, u.size*1.0, u.p.Bright, true)
					l.MaxLines = lines
					return l.Layout(gtx)
				}),
				layout.Rigid(func(gtx C) D {
					l := u.label(shortenHome(s.CWD), u.size*0.72, u.p.Dim, false)
					l.MaxLines = 1
					return l.Layout(gtx)
				}),
			)
		}
	}
	return layout.Inset{Top: 10, Bottom: 10, Left: 18, Right: 14}.Layout(gtx, func(gtx C) D {
		// narrow header: the title gets its own full-width line under the pill
		if gtx.Constraints.Max.X < gtx.Dp(700) {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							if !u.narrow {
								return D{}
							}
							return layout.Inset{Right: 10}.Layout(gtx, u.menuButton)
						}),
						layout.Rigid(pill),
						layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Min.X, 0)} }),
						layout.Rigid(func(gtx C) D {
							return u.button(gtx, &a.themeBtn, "Theme", u.p.Bg, u.p.Dim, true)
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: 8}.Layout),
				layout.Rigid(title(2)),
			)
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if !u.narrow {
					return D{}
				}
				return layout.Inset{Right: 10}.Layout(gtx, u.menuButton)
			}),
			layout.Rigid(pill),
			layout.Rigid(layout.Spacer{Width: 12}.Layout),
			layout.Flexed(1, title(1)),
			layout.Rigid(func(gtx C) D {
				return u.button(gtx, &a.themeBtn, "Theme: "+themeLabel(*a.Cfg), u.p.Bg, u.p.Dim, true)
			}),
		)
	})
}

func (u *UI) layoutTranscript(gtx C, s *Session) D {
	if s.Loading {
		return layout.Center.Layout(gtx, u.label("Loading conversation…", u.size, u.p.Dim, false).Layout)
	}
	u.transcriptH = gtx.Constraints.Max.Y
	if len(s.Items) == 0 && s.ID == "" {
		return layout.Center.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(u.label("New "+s.Acct.agentName()+" session", u.size*1.2, u.p.Bright, true).Layout),
				layout.Rigid(layout.Spacer{Height: 6}.Layout),
				layout.Rigid(u.label("Choose the folder below, then type your first message.", u.size*0.85, u.p.Dim, false).Layout),
			)
		})
	}
	// debug: CCDESK_TESTCOPY=1 copies the last reply once, as the Copy link would
	if os.Getenv("CCDESK_TESTCOPY") != "" && !u.testCopied && !s.Loading {
		for _, it := range slices.Backward(s.Items) {
			if it.Kind == KAgent {
				it.copyBtn.Click()
				u.testCopied = true
				break
			}
		}
	}
	// debug: CCDESK_TESTMENU=open|reply opens the context menu on the last reply
	if tm := os.Getenv("CCDESK_TESTMENU"); tm != "" && u.testMenuStage < 2 && !s.Loading {
		for _, it := range slices.Backward(s.Items) {
			if it.Kind != KAgent || len(it.mt.blocks) == 0 || it.mt.blocks[0].layKey == [3]int{} {
				continue
			}
			if u.testMenuStage == 0 {
				b := it.mt.blocks[0]
				it.mt.anchor, it.mt.caret = b.base, b.base+len(b.plain)
				u.selOwner, u.menuOwner, u.menuPos = &it.mt, &it.mt, b.org.Add(image.Pt(gtx.Dp(120), gtx.Dp(8)))
				u.testMenuStage = 1
			} else if tm == "reply" && time.Since(u.testMenuAt) > 2*time.Second {
				u.menu.reply.Click()
				u.testMenuStage = 2
			}
			if u.testMenuAt.IsZero() {
				u.testMenuAt = time.Now()
				go func() { time.Sleep(2500 * time.Millisecond); u.app.invalidate() }()
			}
			break
		}
	}
	// handle item interactions
	for _, it := range s.Items {
		if it.toggle.Clicked(gtx) {
			it.expanded = !it.expanded
		}
		if it.copyBtn.Clicked(gtx) {
			// HTML for rich editors (Teams, mail); Markdown source as the plain-text version
			it.mt.setSource(it.Text, it.Kind == KUser)
			gtx.Execute(richCopy(it.mt.rangeHTML(0, it.mt.total()), it.Text))
			u.app.setToast("Copied message")
		}
		for _, im := range it.Imgs {
			if im.copy.Clicked(gtx) {
				go copyImage(im.Mime, im.Data)
				u.app.setToast("Copied image")
			}
		}
		if it.Kind == KMissingDir {
			if it.actA.Clicked(gtx) {
				if err := os.MkdirAll(it.Text, 0o755); err != nil {
					u.app.setToast("Could not create the folder: " + err.Error())
				} else {
					u.app.reopenSession(s)
					return D{}
				}
			}
			if it.actB.Clicked(gtx) {
				u.app.removeSession(s)
				return D{}
			}
		}
		for _, o := range it.PermOpts {
			if o.btn.Clicked(gtx) && it.PermDone == "" {
				it.PermDone = o.Name
				select {
				case it.permCh <- o.ID:
				default:
				}
			}
		}
	}
	n := len(s.Items)
	extra := 0
	u.liveItem = nil
	if s.Busy {
		extra = 1
		u.liveItem = s.last()
	}
	u.scrollToMatch(gtx, s)
	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx C) D {
			l := material.List(u.th, &s.list)
			l.AnchorStrategy = material.Overlay
			return l.Layout(gtx, n+extra, func(gtx C, i int) D {
				return u.centered(gtx, func(gtx C) D {
					if i >= n {
						return u.layoutWorking(gtx, s)
					}
					// The first visible item is scrolled up by Offset; later ones
					// start inside the view, so their visible part is within [0, H).
					u.cull, u.visTop = true, 0
					if i == s.list.Position.First {
						u.visTop = s.list.Position.Offset
					}
					u.visBot = u.visTop + u.transcriptH
					defer func() { u.cull = false }()
					return u.layoutItem(gtx, s.Items[i])
				})
			})
		}),
		layout.Stacked(func(gtx C) D {
			if u.app.toast == "" || time.Now().After(u.app.toastUntil) {
				return D{}
			}
			return layout.Inset{Top: 10, Left: 22}.Layout(gtx, func(gtx C) D {
				return bgBox(gtx, u.p.Accent, 6, func(gtx C) D {
					return layout.Inset{Top: 4, Bottom: 4, Left: 10, Right: 10}.Layout(gtx, u.label(u.app.toast, u.size*0.8, u.p.OnAcc, true).Layout)
				})
			})
		}),
		layout.Expanded(u.layoutFindBar),
	)
}

// ---------------------------------------------------------------------------
// Items

func (u *UI) layoutItem(gtx C, it *Item) D {
	switch it.Kind {
	case KUser:
		return u.layoutUser(gtx, it)
	case KAgent:
		return u.layoutAgent(gtx, it)
	case KThought:
		return u.layoutThought(gtx, it)
	case KTool:
		return u.layoutTool(gtx, it)
	case KPlan:
		return u.layoutPlan(gtx, it)
	case KPerm:
		return u.layoutPerm(gtx, it)
	case KMissingDir:
		return u.layoutMissingDir(gtx, it)
	case KError:
		return u.label(it.Text, u.size*0.85, u.p.Red, false).Layout(gtx)
	case KLimit:
		return u.label(it.Text, u.size*0.85, u.p.Yellow, false).Layout(gtx)
	default:
		return u.label(it.Text, u.size*0.8, u.p.Dim, false).Layout(gtx)
	}
}

func (u *UI) selectable(gtx C, sel *widget.Selectable, txt string, f font.Font, size float32, c color.NRGBA) D {
	sel.SetText(txt)
	return sel.Layout(gtx, u.shaper, f, sp(size), material_(gtx, c), material_(gtx, withAlpha(u.p.Accent, 0x55)))
}

func (u *UI) layoutUser(gtx C, it *Item) D {
	return layout.Inset{Top: 10}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		m := op.Record(gtx.Ops)
		d := layout.Inset{Top: 10, Bottom: 10, Left: 16, Right: 14}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return u.layoutImages(gtx, it.Imgs) }),
				layout.Rigid(func(gtx C) D {
					if strings.TrimSpace(it.Text) == "" {
						return D{}
					}
					it.mt.setSource(strings.TrimSpace(it.Text), true)
					return u.layoutMsgText(gtx, &it.mt)
				}),
			)
		})
		call := m.Stop()
		fillRect(gtx, u.p.Card, d.Size, gtx.Dp(8))
		fillRect(gtx, u.p.Accent, image.Pt(gtx.Dp(3), d.Size.Y), gtx.Dp(1))
		call.Add(gtx.Ops)
		return d
	})
}

func (u *UI) layoutImages(gtx C, imgs []*Attachment) D {
	if len(imgs) == 0 {
		return D{}
	}
	var kids []layout.FlexChild
	for _, im := range imgs {
		kids = append(kids, layout.Rigid(func(gtx C) D {
			return layout.Inset{Right: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
				return u.thumb(gtx, im, 320, 220)
			})
		}))
	}
	return layout.Flex{}.Layout(gtx, kids...)
}

// thumb draws an image thumbnail; clicking copies the image to the clipboard.
func (u *UI) thumb(gtx C, im *Attachment, maxW, maxH unit.Dp) D {
	if !im.Decode() {
		return u.label("[image: "+im.Mime+"]", u.size*0.8, u.p.Dim, false).Layout(gtx)
	}
	return im.copy.Layout(gtx, func(gtx C) D {
		pointer.CursorPointer.Add(gtx.Ops)
		b := im.img.Bounds()
		w, h := float32(b.Dx()), float32(b.Dy())
		mw, mh := float32(gtx.Dp(maxW)), float32(gtx.Dp(maxH))
		scale := min(mw/w, mh/h, 1)
		sz := image.Pt(int(w*scale), int(h*scale))
		gtx.Constraints = layout.Exact(sz)
		d := widget.Image{Src: im.op, Fit: widget.Contain}.Layout(gtx)
		if im.copy.Hovered() {
			fillRect(gtx, withAlpha(u.p.Accent, 0x30), d.Size, 0)
			layout.SE.Layout(gtx, func(gtx C) D {
				return layout.UniformInset(4).Layout(gtx, func(gtx C) D {
					return bgBox(gtx, u.p.Accent, 4, func(gtx C) D {
						return layout.Inset{Left: 6, Right: 6, Top: 2, Bottom: 2}.Layout(gtx, u.label("Copy", u.size*0.7, u.p.OnAcc, true).Layout)
					})
				})
			})
		}
		return d
	})
}

func (u *UI) layoutAgent(gtx C, it *Item) D {
	it.mt.setSource(it.Text, false)
	return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return u.layoutImages(gtx, it.Imgs) }),
			layout.Rigid(func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return u.layoutMsgText(gtx, &it.mt)
			}),
			layout.Rigid(func(gtx C) D {
				if strings.TrimSpace(it.Text) == "" {
					return D{}
				}
				return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D {
					return it.copyBtn.Layout(gtx, func(gtx C) D {
						pointer.CursorPointer.Add(gtx.Ops)
						c := withAlpha(u.p.Dim, 0x90)
						if it.copyBtn.Hovered() {
							c = u.p.Accent
						}
						return u.label("Copy", u.size*0.7, c, false).Layout(gtx)
					})
				})
			}),
		)
	})
}

func (u *UI) layoutThought(gtx C, it *Item) D {
	live := it == u.liveItem
	// Thoughts are shown open by default; for them, the shared toggle flag means "folded".
	open := live || !it.expanded
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return it.toggle.Layout(gtx, func(gtx C) D {
				pointer.CursorPointer.Add(gtx.Ops)
				arrow := "▸"
				if open {
					arrow = "▾"
				}
				txt := arrow + " Thinking"
				if live {
					txt = "✻ Thinking…"
				} else if !it.Started.IsZero() && !it.Ended.IsZero() {
					txt = arrow + " Thought for " + fmtDur(it.Ended.Sub(it.Started))
				}
				l := u.label(txt, u.size*0.8, u.p.Dim, live)
				l.Font.Style = font.Italic
				return l.Layout(gtx)
			})
		}),
		layout.Rigid(func(gtx C) D {
			if !open || strings.TrimSpace(it.Text) == "" {
				return D{}
			}
			return layout.Inset{Left: 16, Top: 4}.Layout(gtx, func(gtx C) D {
				return u.selectable(gtx, &it.outSel, strings.TrimSpace(it.Text), u.font(false, true, false), u.size*0.85, u.p.Dim)
			})
		}),
	)
}

func (u *UI) toolStatus(it *Item) (string, color.NRGBA) {
	switch it.Status {
	case "completed":
		return "✓", u.p.Green
	case "failed":
		return "✗", u.p.Red
	case "in_progress":
		return "●", u.p.Yellow
	default:
		return "○", u.p.Dim
	}
}

func truncLines(s string, maxLines int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) <= maxLines {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:maxLines], "\n") + fmt.Sprintf("\n… %d more lines", len(lines)-maxLines)
}

func (u *UI) layoutTool(gtx C, it *Item) D {
	icon, ic := u.toolStatus(it)
	title := it.Title
	if title == "" {
		title = it.ToolKind
	}
	title = strings.ReplaceAll(title, "\n", " ")
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return bgBox(gtx, withAlpha(u.p.Card, 0xb0), 6, func(gtx C) D {
		return layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return it.toggle.Layout(gtx, func(gtx C) D {
						pointer.CursorPointer.Add(gtx.Ops)
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(u.label(icon+" ", u.size*0.85, ic, true).Layout),
							layout.Rigid(func(gtx C) D {
								k := it.ToolKind
								if k == "" {
									k = "tool"
								}
								return layout.Inset{Right: 8}.Layout(gtx, u.label(k, u.size*0.72, u.p.Accent, true).Layout)
							}),
							layout.Flexed(1, func(gtx C) D {
								l := u.label(title, u.size*0.85, u.p.Fg, false)
								l.Font = u.font(false, false, true)
								l.MaxLines = 1
								if it.expanded {
									l.MaxLines = 0
								}
								return l.Layout(gtx)
							}),
						)
					})
				}),
				layout.Rigid(func(gtx C) D {
					if !it.expanded {
						return D{}
					}
					return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx C) D {
								if it.Input == "" || it.Input == it.Title {
									return D{}
								}
								return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
									return u.selectable(gtx, &it.inSel, truncLines(it.Input, 40), u.font(false, false, true), u.size*0.85, u.p.Dim)
								})
							}),
							layout.Rigid(func(gtx C) D { return u.layoutDiff(gtx, it.Diff) }),
							layout.Rigid(func(gtx C) D {
								if it.Output == "" {
									return D{}
								}
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return bgBox(gtx, u.p.Deep, 4, func(gtx C) D {
									return layout.UniformInset(8).Layout(gtx, func(gtx C) D {
										return u.selectable(gtx, &it.outSel, truncLines(it.Output, 80), u.font(false, false, true), u.size*0.85, u.p.Fg)
									})
								})
							}),
						)
					})
				}),
			)
		})
	})
}

func (u *UI) layoutDiff(gtx C, diff string) D {
	if diff == "" {
		return D{}
	}
	lines := strings.Split(truncLines(diff, 200), "\n")
	var kids []layout.FlexChild
	for i, ln := range lines {
		c := u.p.Dim
		if i == 0 {
			c = u.p.Accent
		} else if strings.HasPrefix(ln, "+") {
			c = u.p.Green
		} else if strings.HasPrefix(ln, "-") {
			c = u.p.Red
		}
		ln := ln
		kids = append(kids, layout.Rigid(func(gtx C) D {
			l := u.label(ln, u.size*0.85, c, false)
			l.Font = u.font(false, false, true)
			return l.Layout(gtx)
		}))
	}
	return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return bgBox(gtx, u.p.Deep, 4, func(gtx C) D {
			return layout.UniformInset(8).Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
			})
		})
	})
}

func (u *UI) layoutPlan(gtx C, it *Item) D {
	var kids []layout.FlexChild
	kids = append(kids, layout.Rigid(u.label("Plan", u.size*0.8, u.p.Accent, true).Layout))
	for _, e := range it.Plan {
		mark, c := "☐", u.p.Fg
		switch e.Status {
		case "completed":
			mark, c = "☑", u.p.Dim
		case "in_progress":
			mark, c = "◐", u.p.Yellow
		}
		txt := mark + "  " + e.Content
		kids = append(kids, layout.Rigid(u.label(txt, u.size*0.88, c, false).Layout))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
}

func (u *UI) layoutPerm(gtx C, it *Item) D {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return borderBox(gtx, u.p.Accent, 8, 2, func(gtx C) D {
		return layout.UniformInset(12).Layout(gtx, func(gtx C) D {
			kids := []layout.FlexChild{
				layout.Rigid(u.label("Permission needed", u.size*0.8, u.p.Accent, true).Layout),
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: 4, Bottom: 8}.Layout(gtx, func(gtx C) D {
						l := u.label(it.PermTitle, u.size, u.p.Bright, false)
						l.Font = u.font(false, false, true)
						return l.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx C) D {
					if it.Input == "" || it.Input == it.PermTitle {
						return D{}
					}
					return layout.Inset{Bottom: 8}.Layout(gtx, func(gtx C) D {
						return u.selectable(gtx, &it.inSel, truncLines(it.Input, 30), u.font(false, false, true), u.size*0.85, u.p.Dim)
					})
				}),
			}
			if it.PermDone != "" {
				kids = append(kids, layout.Rigid(u.label("→ "+it.PermDone, u.size*0.85, u.p.Dim, false).Layout))
			} else {
				kids = append(kids, layout.Rigid(func(gtx C) D {
					var bs []layout.FlexChild
					for _, o := range it.PermOpts {
						bs = append(bs, layout.Rigid(func(gtx C) D {
							return layout.Inset{Right: 8}.Layout(gtx, func(gtx C) D {
								if strings.HasPrefix(o.Kind, "allow") {
									return u.button(gtx, &o.btn, o.Name, u.p.Accent, u.p.OnAcc, false)
								}
								return u.button(gtx, &o.btn, o.Name, u.p.Bg, u.p.Fg, true)
							})
						}))
					}
					return layout.Flex{}.Layout(gtx, bs...)
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
		})
	})
}

// ---------------------------------------------------------------------------
// Composer

func (u *UI) layoutComposer(gtx C, s *Session) D {
	app := u.app
	// Ctrl+V: paste an image if the clipboard holds one, otherwise let the editor paste text.
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &u.editor, Name: "V", Required: key.ModShortcut})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			if mime, data, ok := clipboardImage(); ok {
				u.pending = append(u.pending, &Attachment{Mime: mime, Data: data})
			} else if files := clipboardFiles(); len(files) > 0 {
				u.insertText(mentionPaths(files))
			} else {
				gtx.Execute(clipboard.ReadCmd{Tag: &u.editor})
			}
		}
	}
	u.recallKeys(gtx, s)
	// → or Tab on an empty box takes Claude's suggested next prompt
	if u.editor.Len() == 0 && s.Suggestion != "" && !s.Busy {
		for {
			ev, ok := gtx.Event(
				key.Filter{Focus: &u.editor, Name: key.NameRightArrow},
				key.Filter{Focus: &u.editor, Name: key.NameTab},
			)
			if !ok {
				break
			}
			if e, ok := ev.(key.Event); ok && e.State == key.Press {
				u.editor.SetText(s.Suggestion)
				n := len([]rune(s.Suggestion))
				u.editor.SetCaret(n, n)
			}
		}
	}
	u.atCur = u.atMatches(s)
	u.atKeys(gtx, u.atCur)
	matches := u.slashMatches(s)
	if len(matches) > 0 {
		u.slashIdx = min(u.slashIdx, len(matches)-1)
		for i := range matches {
			for len(u.slashBtns) <= i {
				u.slashBtns = append(u.slashBtns, new(widget.Clickable))
			}
			if u.slashBtns[i].Clicked(gtx) {
				u.completeSlash(matches[i])
				gtx.Execute(key.FocusCmd{Tag: &u.editor})
				matches = nil
				break
			}
		}
	}
	if len(matches) > 0 {
		for {
			ev, ok := gtx.Event(
				key.Filter{Focus: &u.editor, Name: key.NameUpArrow},
				key.Filter{Focus: &u.editor, Name: key.NameDownArrow},
				key.Filter{Focus: &u.editor, Name: key.NameTab},
				key.Filter{Focus: &u.editor, Name: key.NameReturn},
				key.Filter{Focus: &u.editor, Name: key.NameEscape},
			)
			if !ok {
				break
			}
			e, ok := ev.(key.Event)
			if !ok || e.State != key.Press {
				continue
			}
			switch e.Name {
			case key.NameUpArrow:
				u.slashIdx = (u.slashIdx + len(matches) - 1) % len(matches)
			case key.NameDownArrow:
				u.slashIdx = (u.slashIdx + 1) % len(matches)
			case key.NameTab, key.NameReturn:
				u.completeSlash(matches[u.slashIdx])
			case key.NameEscape:
				u.slashHidden = u.editor.Text()
			}
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &u.editor, Name: key.NameEscape})
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			app.cancel(s)
		}
	}
	submit := false
	for {
		ev, ok := u.editor.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			submit = true
		}
	}
	if u.sendBtn.Clicked(gtx) {
		submit = true
	}
	// test: CCDESK_PROMPT=<text> sends one prompt from the first new-session draft
	// (pair with CCDESK_NEW=<account>) once the account is connected.
	if t := os.Getenv("CCDESK_PROMPT"); t != "" && !u.testPromptSent && s.ID == "" && s.Acct.Ready {
		u.testPromptSent = true
		u.editor.SetText(t)
		submit = true
	}
	if u.stopBtn.Clicked(gtx) {
		app.cancel(s)
	}
	if u.modeBtn.Clicked(gtx) && len(s.Modes) > 0 {
		next := 0
		for i, m := range s.Modes {
			if m.ID == s.ModeID {
				next = (i + 1) % len(s.Modes)
			}
		}
		app.setMode(s, s.Modes[next].ID)
	}
	var keep []*Attachment
	for _, p := range u.pending {
		if !p.del.Clicked(gtx) {
			keep = append(keep, p)
		}
	}
	u.pending = keep

	// While Claude works, a message joins the running turn (like typing in the CLI).
	// A brand-new session can't take one until it exists.
	canSend := !s.Busy || s.ID != ""
	if submit && canSend && s.Acct.Ready && (strings.TrimSpace(u.editor.Text()) != "" || len(u.pending) > 0) {
		if s.ID == "" {
			s.CWD = expandHome(strings.TrimSpace(u.dirEd.Text()))
			s.Title = "New session"
			app.active = s
			app.draftAcct = nil
			u.draft = nil
			u.lastActive = s
		}
		if len(u.pending) == 0 && app.handleLocalCommand(s, u.editor.Text()) {
			u.editor.SetText("")
		} else {
			app.sendPrompt(s, u.editor.Text(), u.pending)
			u.editor.SetText("")
			u.pending = nil
		}
	}

	return layout.Inset{Bottom: 14, Top: 4}.Layout(gtx, func(gtx C) D {
		return u.centered(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				// folder field for new sessions
				layout.Rigid(func(gtx C) D {
					if s.ID != "" {
						return D{}
					}
					return layout.Inset{Bottom: 8}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(u.label("Folder  ", u.size*0.8, u.p.Dim, true).Layout),
							layout.Flexed(1, func(gtx C) D {
								return bgBox(gtx, u.p.Deep, 6, func(gtx C) D {
									gtx.Constraints.Min.X = gtx.Constraints.Max.X
									return layout.Inset{Top: 5, Bottom: 5, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
										e := material.Editor(u.th, &u.dirEd, "~/Work")
										e.Font = u.font(false, false, true)
										e.TextSize = sp(u.size * 0.9)
										e.Color = u.p.Fg
										e.HintColor = u.p.Dim
										e.SelectionColor = withAlpha(u.p.Accent, 0x60)
										return e.Layout(gtx)
									})
								})
							}),
						)
					})
				}),
				// pending image attachments
				layout.Rigid(func(gtx C) D {
					if len(u.pending) == 0 {
						return D{}
					}
					var kids []layout.FlexChild
					for _, p := range u.pending {
						kids = append(kids, layout.Rigid(func(gtx C) D {
							return layout.Inset{Right: 8, Bottom: 8}.Layout(gtx, func(gtx C) D {
								return layout.Stack{Alignment: layout.NE}.Layout(gtx,
									layout.Stacked(func(gtx C) D { return u.thumb(gtx, p, 140, 100) }),
									layout.Stacked(func(gtx C) D {
										return u.button(gtx, &p.del, "✕", u.p.Red, onColor(u.p.Red), false)
									}),
								)
							})
						}))
					}
					return layout.Flex{}.Layout(gtx, kids...)
				}),
				// editor
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					border := withAlpha(u.p.Accent, 0x60)
					if gtx.Focused(&u.editor) {
						border = u.p.Accent
					}
					d := widget.Border{Color: border, CornerRadius: 8, Width: 1.5}.Layout(gtx, func(gtx C) D {
						return bgBox(gtx, u.p.Card, 8, func(gtx C) D {
							return layout.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx C) D {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								gtx.Constraints.Max.Y = gtx.Dp(260)
								hint := "Message " + app.who(s.Acct) + " — Enter to send, Shift+Enter for a new line, Ctrl+V pastes images"
								if !s.Acct.Ready {
									hint = "Connecting to " + app.who(s.Acct) + "…"
								} else if s.Busy && s.ID != "" {
									hint = s.Acct.agentName() + " is working — type to add to the current task, Esc to stop"
								} else if s.Suggestion != "" && !s.Busy {
									hint = s.Suggestion + "   →"
								}
								e := material.Editor(u.th, &u.editor, hint)
								e.TextSize = sp(u.promptSize())
								e.Color = u.p.Bright
								e.HintColor = u.p.Dim
								e.SelectionColor = withAlpha(u.p.Accent, 0x60)
								d := e.Layout(gtx)
								// at its full height the box scrolls: the prompt is longer than it shows
								u.promptOverflow = d.Size.Y >= gtx.Constraints.Max.Y
								return d
							})
						})
					})
					u.editorH = d.Size.Y
					return d
				}),
				layout.Rigid(func(gtx C) D {
					// slash popup, anchored to the top of the editor (drawn on top of everything)
					u.layoutSlashPopup(gtx, u.slashMatches(s))
					u.layoutAtPopup(gtx, u.atCur)
					return D{}
				}),
				// controls: option menus wrap onto more lines in a narrow window,
				// and the Send/Stop button always keeps its room on the right
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: 8}.Layout(gtx, func(gtx C) D {
						max := gtx.Constraints.Max.X
						bg := gtx
						bg.Constraints.Min = image.Point{}
						m := op.Record(gtx.Ops)
						var bd D
						if s.Busy && u.editor.Len() == 0 && len(u.pending) == 0 {
							bd = u.button(bg, &u.stopBtn, "Stop", u.p.Red, onColor(u.p.Red), false)
						} else {
							bd = u.button(bg, &u.sendBtn, "Send", u.p.Accent, u.p.OnAcc, false)
						}
						send := m.Stop()

						// the plan-usage ring, just left of Send/Stop
						m = op.Record(gtx.Ops)
						rd := u.quotaRing(bg, s.Acct)
						ring := m.Stop()
						ringW := 0
						if rd.Size.X > 0 {
							ringW = rd.Size.X + gtx.Dp(12)
						}

						mg := gtx
						mg.Constraints.Min = image.Point{}
						mg.Constraints.Max.X = max - bd.Size.X - ringW - gtx.Dp(8)
						var md D
						if len(s.Config) > 0 {
							md = u.layoutConfigMenus(mg, s)
						} else if len(s.Modes) > 0 {
							name := s.ModeID
							for _, mo := range s.Modes {
								if mo.ID == s.ModeID {
									name = mo.Name
								}
							}
							md = u.button(mg, &u.modeBtn, "Mode: "+name, u.p.Bg, u.p.Dim, true)
						}

						h := md.Size.Y
						if bd.Size.Y > h {
							h = bd.Size.Y
						}
						off := op.Offset(image.Pt(max-bd.Size.X, 0)).Push(gtx.Ops)
						send.Add(gtx.Ops)
						off.Pop()
						if ringW > 0 {
							off := op.Offset(image.Pt(max-bd.Size.X-ringW, (bd.Size.Y-rd.Size.Y)/2)).Push(gtx.Ops)
							ring.Add(gtx.Ops)
							off.Pop()
						}
						return D{Size: image.Pt(max, h)}
					})
				}),
			)
		})
	})
}

// centered lays w out in a readable column centred in the available width.
func (u *UI) centered(gtx C, w layout.Widget) D {
	maxW := gtx.Dp(1100)
	pad := gtx.Dp(22)
	avail := gtx.Constraints.Max.X
	cw := min(avail-2*pad, maxW)
	left := (avail - cw) / 2
	u.sideMargin = left
	c := gtx
	c.Constraints.Min.X = 0
	c.Constraints.Max.X = cw
	m := op.Record(gtx.Ops)
	d := layout.Inset{Top: 6, Bottom: 6}.Layout(c, w)
	call := m.Stop()
	off := op.Offset(image.Pt(left, 0)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	return D{Size: image.Pt(avail, d.Size.Y), Baseline: d.Baseline}
}

// ---------------------------------------------------------------------------
// Theme picker

func (u *UI) openPicker(a *Account) {
	u.pickerAcct = a
	u.themeNames = []string{"auto", "light", "dark"}
	if hasOmarchy() {
		u.themeNames = append(u.themeNames, "current")
		u.themeNames = append(u.themeNames, ListThemes()...)
	}
	for _, n := range u.themeNames {
		if u.themeBtns[n] == nil {
			u.themeBtns[n] = new(widget.Clickable)
		}
		if _, ok := u.palCache[n]; !ok || n == "current" {
			u.palCache[n] = LoadPalette(n)
		}
	}
	u.accentHex.SingleLine = true
	u.accentHex.SetText(a.Cfg.Accent)
	u.bgHex.SingleLine = true
	u.bgHex.SetText(a.Cfg.Background)
}

// setBackground changes an account's background ("" = the theme's own).
func (u *UI) setBackground(a *Account, bg string) {
	a.Cfg.Background = bg
	a.Pal = paletteFor(*a.Cfg)
	saveConfig(u.app.cfg)
}

func (u *UI) setAppearance(a *Account, theme, accent string) {
	a.Cfg.Theme, a.Cfg.Accent = theme, accent
	a.Pal = paletteFor(*a.Cfg)
	saveConfig(u.app.cfg)
}

// pickTheme switches an account to a theme, with the theme's own background: a
// custom one was chosen for the look before. The accent stays, since it's what
// tells accounts apart.
func (u *UI) pickTheme(a *Account, theme string) {
	a.Cfg.Background = ""
	u.bgHex.SetText("")
	u.setAppearance(a, theme, a.Cfg.Accent)
}

func (u *UI) layoutPicker(gtx C) D {
	a := u.pickerAcct
	if u.pickerClose.Clicked(gtx) {
		if u.pickerDraft != nil {
			u.pickerDraft.theme = a.Cfg.Theme
			u.pickerDraft.accent = a.Cfg.Accent
			u.pickerDraft.background = a.Cfg.Background
			u.pickerDraft = nil
		}
		u.pickerAcct = nil
		return D{}
	}
	for _, n := range u.themeNames {
		if u.themeBtns[n].Clicked(gtx) {
			u.pickTheme(a, n)
		}
	}
	for len(u.accentBtns) < len(accentPresets) {
		u.accentBtns = append(u.accentBtns, new(widget.Clickable))
	}
	for i, c := range accentPresets {
		if u.accentBtns[i].Clicked(gtx) {
			u.setAppearance(a, a.Cfg.Theme, c)
			u.accentHex.SetText(c)
		}
	}
	if u.accentDefault.Clicked(gtx) {
		u.setAppearance(a, a.Cfg.Theme, "")
		u.accentHex.SetText("")
	}
	for len(u.bgBtns) < len(backgroundPresets) {
		u.bgBtns = append(u.bgBtns, new(widget.Clickable))
	}
	for i, c := range backgroundPresets {
		if u.bgBtns[i].Clicked(gtx) {
			u.setBackground(a, c)
			u.bgHex.SetText(c)
		}
	}
	if u.bgDefault.Clicked(gtx) {
		u.setBackground(a, "")
		u.bgHex.SetText("")
	}
	for {
		ev, ok := u.bgHex.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			t := strings.TrimSpace(u.bgHex.Text())
			if !strings.HasPrefix(t, "#") {
				t = "#" + t
			}
			if _, ok := parseHex(t); ok && len(t) == 7 && !strings.EqualFold(t, a.Cfg.Background) {
				u.setBackground(a, strings.ToLower(t))
			}
		}
	}
	for {
		ev, ok := u.accentHex.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); ok {
			t := strings.TrimSpace(u.accentHex.Text())
			if !strings.HasPrefix(t, "#") {
				t = "#" + t
			}
			if _, ok := parseHex(t); ok && len(t) == 7 && !strings.EqualFold(t, a.Cfg.Accent) {
				u.setAppearance(a, a.Cfg.Theme, strings.ToLower(t))
			}
		}
	}

	p := a.Pal
	heading := func(t string) layout.Widget {
		return func(gtx C) D {
			return layout.Inset{Top: 14, Bottom: 6}.Layout(gtx, u.label(t, u.size*0.8, u.p.Dim, true).Layout)
		}
	}
	themeRow := func(n string) layout.Widget {
		return func(gtx C) D {
			tp := u.palCache[n]
			if isBuiltinTheme(n) {
				tp = paletteFor(AccountConfig{Theme: n, Accent: a.Cfg.Accent})
			}
			label := n
			switch n {
			case "auto":
				mode := "light"
				if systemDark() {
					mode = "dark"
				}
				label = "Auto — follow the system (" + mode + " now)"
			case "light":
				label = "Light"
			case "dark":
				label = "Dark"
			case "current":
				label = "Omarchy — current theme (" + currentThemeName() + ")"
			}
			return layout.Inset{Bottom: 4}.Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return u.hoverRow(gtx, u.themeBtns[n], a.Cfg.Theme == n, func(gtx C) D {
					return layout.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return u.swatch(gtx, tp) }),
							layout.Rigid(layout.Spacer{Width: 14}.Layout),
							layout.Rigid(u.label(label, u.size*0.95, u.p.Fg, a.Cfg.Theme == n).Layout),
						)
					})
				})
			})
		}
	}
	dot := func(btn *widget.Clickable, c color.NRGBA, selected bool) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return layout.Inset{Right: 10}.Layout(gtx, func(gtx C) D {
				return btn.Layout(gtx, func(gtx C) D {
					pointer.CursorPointer.Add(gtx.Ops)
					sz := gtx.Dp(30)
					if selected {
						fillRect(gtx, u.p.Fg, image.Pt(sz, sz), sz/2)
						in := gtx.Dp(3)
						off := op.Offset(image.Pt(in, in)).Push(gtx.Ops)
						fillRect(gtx, u.p.Bg, image.Pt(sz-2*in, sz-2*in), (sz-2*in)/2)
						off.Pop()
						in = gtx.Dp(5)
						off = op.Offset(image.Pt(in, in)).Push(gtx.Ops)
						fillRect(gtx, c, image.Pt(sz-2*in, sz-2*in), (sz-2*in)/2)
						off.Pop()
					} else {
						fillRect(gtx, u.p.Muted, image.Pt(sz, sz), sz/2) // outline: shows a dot as dark or light as the panel
						in := gtx.Dp(1)
						off := op.Offset(image.Pt(in, in)).Push(gtx.Ops)
						fillRect(gtx, c, image.Pt(sz-2*in, sz-2*in), (sz-2*in)/2)
						off.Pop()
					}
					return D{Size: image.Pt(sz, sz)}
				})
			})
		})
	}
	colorRow := func(presets []string, btns []*widget.Clickable, current string, def *widget.Clickable, hexEd *widget.Editor) layout.Widget {
		return func(gtx C) D {
			var kids []layout.FlexChild
			for i, c := range presets {
				kids = append(kids, dot(btns[i], hex(c), strings.EqualFold(current, c)))
			}
			kids = append(kids,
				layout.Rigid(func(gtx C) D {
					fg := u.p.Dim
					if current == "" {
						fg = u.p.Fg
					}
					return layout.Inset{Right: 12}.Layout(gtx, func(gtx C) D {
						return u.button(gtx, def, "Theme's own", u.p.Bg, fg, true)
					})
				}),
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Max.X = gtx.Dp(130)
					return u.field(gtx, hexEd, "#rrggbb", u.size*0.85, true, false)
				}),
			)
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
		}
	}
	accentRow := colorRow(accentPresets, u.accentBtns, a.Cfg.Accent, &u.accentDefault, &u.accentHex)
	bgRow := colorRow(backgroundPresets, u.bgBtns, a.Cfg.Background, &u.bgDefault, &u.bgHex)

	var rows []layout.Widget
	rows = append(rows, heading("MODE"))
	for _, n := range u.themeNames[:3] {
		rows = append(rows, themeRow(n))
	}
	rows = append(rows, heading("ACCENT COLOR"), accentRow, heading("BACKGROUND"), bgRow)
	if len(u.themeNames) > 3 {
		rows = append(rows, heading("OMARCHY THEMES"))
		for _, n := range u.themeNames[3:] {
			rows = append(rows, themeRow(n))
		}
	}
	return layout.Inset{Top: 16, Left: 22, Right: 22, Bottom: 16}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, u.label("Appearance for "+u.app.who(a)+" sessions", u.size*1.2, p.Bright, true).Layout),
					layout.Rigid(func(gtx C) D { return u.button(gtx, &u.pickerClose, "Done", p.Accent, p.OnAcc, false) }),
				)
			}),
			layout.Flexed(1, func(gtx C) D {
				l := material.List(u.th, &u.pickerList)
				return l.Layout(gtx, len(rows), func(gtx C, i int) D { return rows[i](gtx) })
			}),
		)
	})
}

func (u *UI) swatch(gtx C, p Palette) D {
	w, h := gtx.Dp(150), gtx.Dp(30)
	fillRect(gtx, p.Bg, image.Pt(w, h), gtx.Dp(5))
	cols := []color.NRGBA{p.Accent, p.Fg, p.Red, p.Green, p.Yellow, p.Magenta}
	s := gtx.Dp(14)
	for i, c := range cols {
		off := op.Offset(image.Pt(gtx.Dp(8)+i*(s+gtx.Dp(8)), (h-s)/2)).Push(gtx.Ops)
		fillRect(gtx, c, image.Pt(s, s), s/2)
		off.Pop()
	}
	return D{Size: image.Pt(w, h)}
}

// ---------------------------------------------------------------------------
// Slash commands

func (u *UI) slashMatches(s *Session) []Command {
	t := u.editor.Text()
	if !strings.HasPrefix(t, "/") || strings.ContainsAny(t, " \n") || t == u.slashHidden {
		return nil
	}
	cmds := s.Commands
	if len(cmds) == 0 {
		cmds = s.Acct.Commands
	}
	cmds = append([]Command{
		{Name: "login", Description: "Log in to this account (opens a terminal; add \"console\" for API billing)"},
		{Name: "logout", Description: "Log out of this account"},
	}, cmds...)
	q := strings.ToLower(t[1:])
	var pre, sub []Command
	for _, c := range cmds {
		n := strings.ToLower(c.Name)
		if strings.HasPrefix(n, q) {
			pre = append(pre, c)
		} else if q != "" && strings.Contains(n, q) {
			sub = append(sub, c)
		}
	}
	out := append(pre, sub...)
	if len(out) == 1 && "/"+out[0].Name == t {
		return nil
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

func (u *UI) completeSlash(c Command) {
	t := "/" + c.Name + " "
	u.editor.SetText(t)
	n := len([]rune(t))
	u.editor.SetCaret(n, n)
	u.slashIdx = 0
}

// floatAbove records w and draws it on top of everything, with its bottom edge
// `gap` above the current origin.
func floatAbove(gtx C, gap int, w layout.Widget) {
	m := op.Record(gtx.Ops)
	d := w(gtx)
	call := m.Stop()
	m2 := op.Record(gtx.Ops)
	off := op.Offset(image.Pt(0, -d.Size.Y-gap)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	off.Pop()
	op.Defer(gtx.Ops, m2.Stop())
}

func (u *UI) popupBox(gtx C, w layout.Widget) D {
	return bgBox(gtx, u.p.Side, 8, func(gtx C) D {
		return widget.Border{Color: withAlpha(u.p.Accent, 0x90), CornerRadius: 8, Width: 1}.Layout(gtx, func(gtx C) D {
			return layout.UniformInset(6).Layout(gtx, w)
		})
	})
}

// layoutSlashPopup is laid out right below the editor box and floats above it.
func (u *UI) layoutSlashPopup(gtx C, matches []Command) {
	if len(matches) == 0 {
		return
	}
	for len(u.slashBtns) < len(matches) {
		u.slashBtns = append(u.slashBtns, new(widget.Clickable))
	}
	gtx.Constraints.Min = image.Point{}
	floatAbove(gtx, u.editorH+gtx.Dp(6), func(gtx C) D {
		return u.popupBox(gtx, func(gtx C) D {
			var kids []layout.FlexChild
			for i, c := range matches {
				kids = append(kids, layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return u.hoverRow(gtx, u.slashBtns[i], i == u.slashIdx, func(gtx C) D {
						return layout.Inset{Top: 4, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx C) D {
									gtx.Constraints.Min.X = gtx.Dp(220)
									l := u.label("/"+c.Name, u.size*0.9, u.p.Accent, true)
									l.Font = u.font(true, false, true)
									return l.Layout(gtx)
								}),
								layout.Flexed(1, func(gtx C) D {
									l := u.label(c.Description, u.size*0.8, u.p.Dim, false)
									l.MaxLines = 1
									return l.Layout(gtx)
								}),
							)
						})
					})
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
		})
	})
}

// ---------------------------------------------------------------------------
// Config dropdowns (model, mode, ...)

func (u *UI) layoutConfigMenus(gtx C, s *Session) D {
	var kids []layout.Widget
	for i := range s.Config {
		o := &s.Config[i]
		if o.Type != "select" || len(o.Options) == 0 || u.optionHidden(o) {
			continue
		}
		kids = append(kids, func(gtx C) D { return u.dropdown(gtx, s, o) })
	}
	return wrapRow(gtx, gtx.Dp(8), gtx.Dp(6), kids)
}

// wrapRow lays out widgets left to right, starting a new line when the next
// one doesn't fit in the available width.
func wrapRow(gtx C, hgap, vgap int, kids []layout.Widget) D {
	max := gtx.Constraints.Max.X
	x, y, lineH, w := 0, 0, 0, 0
	for _, k := range kids {
		g := gtx
		g.Constraints.Min = image.Point{}
		m := op.Record(gtx.Ops)
		d := k(g)
		call := m.Stop()
		if x > 0 && x+d.Size.X > max {
			x, y, lineH = 0, y+lineH+vgap, 0
		}
		off := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		off.Pop()
		x += d.Size.X + hgap
		if x-hgap > w {
			w = x - hgap
		}
		if d.Size.Y > lineH {
			lineH = d.Size.Y
		}
	}
	return D{Size: image.Pt(w, y+lineH)}
}

func (u *UI) optionHidden(o *ConfigOption) bool {
	for _, h := range u.app.cfg.HiddenOptions {
		if strings.EqualFold(h, o.ID) || strings.EqualFold(h, o.Name) {
			return true
		}
	}
	return false
}

func (u *UI) dropdown(gtx C, s *Session, o *ConfigOption) D {
	btn := u.ddBtns[o.ID]
	if btn == nil {
		btn = new(widget.Clickable)
		u.ddBtns[o.ID] = btn
	}
	if btn.Clicked(gtx) {
		if u.ddOpen == o.ID {
			u.ddOpen = ""
		} else {
			u.ddOpen = o.ID
		}
	}
	for _, c := range o.Options {
		if ib := u.ddItems[o.ID+"\x00"+c.Value]; ib != nil && ib.Clicked(gtx) {
			u.app.setConfig(s, o.ID, c.Value)
			u.ddOpen = ""
		}
	}
	d := u.button(gtx, btn, o.Name+": "+o.currentName()+"  ▾", u.p.Bg, u.p.Dim, true)
	if u.ddOpen != o.ID {
		return d
	}
	g2 := gtx
	g2.Constraints.Min = image.Point{}
	g2.Constraints.Max.X = gtx.Dp(460)
	floatAbove(g2, gtx.Dp(6), func(gtx C) D {
		return u.popupBox(gtx, func(gtx C) D {
			var kids []layout.FlexChild
			for _, c := range o.Options {
				k := o.ID + "\x00" + c.Value
				if u.ddItems[k] == nil {
					u.ddItems[k] = new(widget.Clickable)
				}
				kids = append(kids, layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					sel := c.Value == o.CurrentValue
					return u.hoverRow(gtx, u.ddItems[k], sel, func(gtx C) D {
						return layout.Inset{Top: 5, Bottom: 5, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(u.label(c.Name, u.size*0.88, u.p.Fg, sel).Layout),
								layout.Rigid(func(gtx C) D {
									if c.Description == "" {
										return D{}
									}
									return u.label(c.Description, u.size*0.72, u.p.Dim, false).Layout(gtx)
								}),
							)
						})
					})
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
		})
	})
	return d
}

// ---------------------------------------------------------------------------
// Drag and drop

func (u *UI) layoutDropOverlay(gtx C) {
	if !u.dragOver {
		return
	}
	fillRect(gtx, withAlpha(u.p.Accent, 0x30), gtx.Constraints.Max, 0)
	layout.Center.Layout(gtx, func(gtx C) D {
		return bgBox(gtx, u.p.Accent, 10, func(gtx C) D {
			return layout.Inset{Top: 14, Bottom: 14, Left: 24, Right: 24}.Layout(gtx,
				u.label("Drop to attach", u.size*1.2, u.p.OnAcc, true).Layout)
		})
	})
}

// handleDrop is called (under the app lock) with data dropped from another app.
func (u *UI) handleDrop(mime string, data []byte) {
	app := u.app
	if app.active == nil && app.draftAcct == nil {
		app.draftAcct = u.activeAccount()
	}
	if strings.HasPrefix(mime, "image/") {
		u.pending = append(u.pending, &Attachment{Mime: mime, Data: data})
		return
	}
	if mime != "text/uri-list" {
		u.insertText(string(data))
		return
	}
	var texts []string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pu, err := url.Parse(line)
		if err != nil || pu.Scheme != "file" {
			texts = append(texts, line)
			continue
		}
		p := fileURLPath(pu)
		if m, ok := imageExts[strings.ToLower(filepath.Ext(p))]; ok {
			if b, err := os.ReadFile(p); err == nil {
				u.pending = append(u.pending, &Attachment{Mime: m, Data: b})
				continue
			}
		}
		texts = append(texts, mentionPath(p))
	}
	if len(texts) > 0 {
		u.insertText(strings.Join(texts, " "))
	}
}

// quotePath quotes a path that contains spaces or quotes, for the message box.
func quotePath(p string) string {
	if strings.ContainsAny(p, " \t\"'") {
		return "\"" + p + "\""
	}
	return p
}

// mentionPath turns a dropped or pasted path into message text: a file becomes
// an @-mention (@"C:\a b.txt"), which Claude Code expands into the file's
// contents when the prompt is sent, as in the terminal; a folder stays a plain path.
func mentionPath(p string) string {
	if st, err := os.Stat(p); err == nil && st.IsDir() {
		return quotePath(p)
	}
	return "@" + quotePath(p)
}

// mentionPaths joins dropped or pasted paths for the message box (see mentionPath).
func mentionPaths(ps []string) string {
	q := make([]string, len(ps))
	for i, p := range ps {
		q[i] = mentionPath(p)
	}
	return strings.Join(q, " ")
}

func (u *UI) insertText(t string) {
	cur := u.editor.Text()
	if cur != "" && !strings.HasSuffix(cur, " ") && !strings.HasSuffix(cur, "\n") {
		t = " " + t
	}
	u.editor.Insert(t)
}

func fmtDur(d time.Duration) string {
	sec := int(d.Round(time.Second).Seconds())
	if sec < 60 {
		return fmt.Sprintf("%ds", max(sec, 1))
	}
	return fmt.Sprintf("%dm %02ds", sec/60, sec%60)
}

func fmtTokens(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

// layoutWorking is the status line under a busy session: current activity,
// elapsed time and context size, like the CLI's spinner line.
func (u *UI) layoutWorking(gtx C, s *Session) D {
	act := "Working"
	if l := s.last(); l != nil {
		switch l.Kind {
		case KThought:
			act = "Thinking"
		case KAgent:
			act = "Writing"
		case KPerm:
			if l.PermDone == "" {
				act = "Waiting for your permission"
			}
		case KTool:
			if l.Status == "pending" || l.Status == "in_progress" || l.Status == "" {
				t := strings.ReplaceAll(firstNonEmpty(l.Title, l.ToolKind, "tool"), "\n", " ")
				if r := []rune(t); len(r) > 70 {
					t = string(r[:70]) + "…"
				}
				act = "Running: " + t
			}
		}
	}
	frames := []string{"·", "✢", "✳", "✶", "✻", "✽"}
	el := time.Since(s.BusySince)
	spin := frames[int(el.Seconds())%len(frames)]
	parts := []string{act + "…", fmtDur(el)}
	if s.Used > 0 {
		parts = append(parts, fmtTokens(s.Used)+" tokens in context")
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(u.label(spin+"  ", u.size*0.85, u.p.Accent, true).Layout),
		layout.Rigid(u.label(strings.Join(parts, "  ·  "), u.size*0.8, u.p.Fg, false).Layout),
		layout.Rigid(u.label("    Esc to stop", u.size*0.75, u.p.Dim, false).Layout),
	)
}

func (u *UI) promptSize() float32 {
	if ps := u.app.cfg.PromptFontSize; ps > 0 {
		return ps
	}
	return u.size - 2
}

// scrollKeys: PgUp/PgDn scroll the conversation by most of a screen,
// Ctrl+Home/Ctrl+End jump to the top/bottom. They work while typing too.
func (u *UI) scrollKeys(gtx C, s *Session) {
	page := u.transcriptH * 85 / 100
	filters := []event.Filter{
		key.Filter{Focus: &u.editor, Name: key.NameHome, Required: key.ModCtrl},
		key.Filter{Focus: &u.editor, Name: key.NameEnd, Required: key.ModCtrl},
		key.Filter{Name: key.NameHome, Required: key.ModCtrl},
		key.Filter{Name: key.NameEnd, Required: key.ModCtrl},
	}
	// PgUp/PgDn scroll the conversation, also while typing, except when the
	// prompt is longer than the message box shows: then they page through it.
	if !(u.promptOverflow && gtx.Focused(&u.editor)) {
		filters = append(filters,
			key.Filter{Focus: &u.editor, Name: key.NamePageUp},
			key.Filter{Focus: &u.editor, Name: key.NamePageDown},
			key.Filter{Name: key.NamePageUp},
			key.Filter{Name: key.NamePageDown},
		)
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		switch e.Name {
		case key.NamePageUp:
			s.list.Position.Offset -= page
			s.list.Position.BeforeEnd = true
		case key.NamePageDown:
			s.list.Position.Offset += page
		case key.NameHome:
			s.list.ScrollTo(0)
			s.list.Position.BeforeEnd = true
		case key.NameEnd:
			s.list.Position.First = len(s.Items)
			s.list.Position.Offset = 0
			s.list.Position.BeforeEnd = false
		}
	}
}

func (u *UI) searchBox(gtx C) D {
	return bgBox(gtx, u.p.Deep, 6, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
			e := material.Editor(u.th, &u.search, "Search sessions")
			e.TextSize = sp(u.size * 0.85)
			e.Color = u.p.Fg
			e.HintColor = u.p.Dim
			e.SelectionColor = withAlpha(u.p.Accent, 0x60)
			return e.Layout(gtx)
		})
	})
}

// themeLabel is a short description of an account's appearance.
func themeLabel(c AccountConfig) string {
	n := c.Theme
	switch n {
	case "current":
		n = "Omarchy (" + currentThemeName() + ")"
	case "auto", "light", "dark":
		n = strings.ToUpper(n[:1]) + n[1:]
	}
	if c.Background != "" {
		n += " · custom background"
	}
	return n
}

// layoutMissingDir explains that a session's folder is gone and offers fixes.
func (u *UI) layoutMissingDir(gtx C, it *Item) D {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return borderBox(gtx, withAlpha(u.p.Dim, 0x90), 8, 1, func(gtx C) D {
		return layout.UniformInset(14).Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label("This conversation's project folder no longer exists", u.size, u.p.Bright, true).Layout),
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: 4, Bottom: 6}.Layout(gtx, func(gtx C) D {
						l := u.label(shortenHome(it.Text), u.size*0.9, u.p.Fg, false)
						l.Font = u.font(false, false, true)
						return l.Layout(gtx)
					})
				}),
				layout.Rigid(u.label("A session can only be opened inside its folder. Recreate the folder (empty) to open "+
					"and continue the conversation, or remove the session from the list. Removing keeps its file on disk.",
					u.size*0.82, u.p.Dim, false).Layout),
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: 12}.Layout(gtx, func(gtx C) D {
						return layout.Flex{}.Layout(gtx,
							layout.Rigid(func(gtx C) D {
								return u.button(gtx, &it.actA, "Recreate the folder and open", u.p.Accent, u.p.OnAcc, false)
							}),
							layout.Rigid(layout.Spacer{Width: 8}.Layout),
							layout.Rigid(func(gtx C) D { return u.button(gtx, &it.actB, "Remove from list", u.p.Bg, u.p.Fg, true) }),
						)
					})
				}),
			)
		})
	})
}

// recallKeys: ↑ in an empty message box brings back your previous message (with
// its images) to edit and resend; ↑/↓ again walk older/newer while it's unedited.
func (u *UI) recallKeys(gtx C, s *Session) {
	unedited := u.recallIdx > 0 && u.editor.Text() == u.recallText
	if !unedited {
		u.recallIdx = 0
	}
	if u.editor.Len() != 0 && !unedited {
		return
	}
	var mine []*Item
	for _, it := range s.Items {
		if it.Kind == KUser && (strings.TrimSpace(it.Text) != "" || len(it.Imgs) > 0) {
			mine = append(mine, it)
		}
	}
	if len(mine) == 0 {
		return
	}
	filters := []event.Filter{key.Filter{Focus: &u.editor, Name: key.NameUpArrow}}
	if unedited {
		filters = append(filters, key.Filter{Focus: &u.editor, Name: key.NameDownArrow})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		idx := u.recallIdx
		if e.Name == key.NameUpArrow {
			idx = min(idx+1, len(mine))
		} else {
			idx--
		}
		if idx <= 0 { // past the newest: back to an empty box
			u.recallIdx, u.recallText = 0, ""
			u.editor.SetText("")
			u.pending = nil
			continue
		}
		it := mine[len(mine)-idx]
		u.recallIdx, u.recallText = idx, it.Text
		u.editor.SetText(it.Text)
		n := len([]rune(it.Text))
		u.editor.SetCaret(n, n)
		u.pending = nil
		for _, im := range it.Imgs {
			u.pending = append(u.pending, &Attachment{Mime: im.Mime, Data: im.Data})
		}
	}
}

// quotaRing draws the plan usage as a small ring beside Send that fills up
// (the fullest limit, usually the 5-hour one): accent color, yellow from 80% or when
// Claude warns, red when a limit is reached. Hovering lists every limit with
// its reset time. Nothing is shown until the connector has reported usage.
func (u *UI) quotaRing(gtx C, a *Account) D {
	m, ok := ringMeter(a.Quota)
	if !ok {
		return D{}
	}
	if a.quotaBtn.Hovered() {
		u.app.fetchQuotaLocked(a, time.Minute) // refresh what the popup shows (layout holds the lock)
	}
	col := u.p.Accent
	switch m.level() {
	case 1:
		col = u.p.Yellow
	case 2:
		col = u.p.Red
	}
	frac := float32(min(max(*m.UsedPercent/100, 0), 1))
	d := a.quotaBtn.Layout(gtx, func(gtx C) D {
		diam := gtx.Dp(18)
		gtx.Constraints = layout.Exact(image.Pt(diam, diam))
		track := material.ProgressCircle(u.th, 1)
		track.Color = withAlpha(u.p.Dim, 0x55)
		track.Layout(gtx)
		if frac > 0 {
			fill := material.ProgressCircle(u.th, max(frac, 0.02)) // a sliver even at 1%
			fill.Color = col
			fill.Layout(gtx)
		}
		return D{Size: image.Pt(diam, diam)}
	})
	if a.quotaBtn.Hovered() || os.Getenv("CCDESK_TESTQUOTA") != "" { // debug: always show the details
		u.quotaPopup(gtx, a, d.Size.X)
	}
	return d
}

// quotaPopup floats the usage details above the ring (which sits beside Send),
// its right edge lined up with the ring's, drawn over everything else.
func (u *UI) quotaPopup(gtx C, a *Account, ringW int) {
	lines := quotaLines(a.Quota, time.Now())
	if len(lines) == 0 {
		return
	}
	gtx.Constraints.Min = image.Point{}
	gtx.Constraints.Max.X = gtx.Dp(520)
	pm := op.Record(gtx.Ops)
	pd := u.popupBox(gtx, func(gtx C) D {
		return layout.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx C) D {
			kids := []layout.FlexChild{layout.Rigid(u.label(quotaTitle(a.Quota), u.size*0.8, u.p.Bright, true).Layout)}
			for _, l := range lines {
				kids = append(kids, layout.Rigid(layout.Spacer{Height: 4}.Layout), layout.Rigid(u.label(l, u.size*0.75, u.p.Fg, false).Layout))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
		})
	})
	popup := pm.Stop()
	m := op.Record(gtx.Ops)
	off := op.Offset(image.Pt(ringW-pd.Size.X, -pd.Size.Y-gtx.Dp(8))).Push(gtx.Ops)
	popup.Add(gtx.Ops)
	off.Pop()
	op.Defer(gtx.Ops, m.Stop())
}
