package main

// Accounts screen: add, rename, re-point and remove accounts, and log in.
// A Claude account is just a Claude config folder (CLAUDE_CONFIG_DIR); an
// Antigravity account is the agy CLI's login (one per machine). Removing one
// only takes it out of ccdesk, never deletes anything.

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

type acctDraft struct {
	acct       *Account    // nil for an account added on this screen
	agent      string      // one of agentIDs (chosen when adding)
	kind       widget.Enum // kindPersonal or kindEnterprise
	kindSet    bool        // the user picked the type, so stop suggesting one
	autoName   string      // the suggested name, replaced as the choices change until edited
	name       widget.Editor
	dir        widget.Editor
	defaultDir widget.Editor
	theme      string
	accent     string
	background string
	foreground string
	removed    bool

	themeBtn, loginBtn, removeBtn widget.Clickable
	agentBtns                     [len(agentIDs)]widget.Clickable // agent choice for a new account

	// color choice for a new account; an existing one has the theme picker
	color    *colorPicker
	wheelBtn widget.Clickable
	wheel    bool // the wheel is open
}

type accountsScreen struct {
	open    bool
	drafts  []*acctDraft
	err     string
	list    widget.List
	addBtn  widget.Clickable
	saveBtn widget.Clickable
	cancel  widget.Clickable
	gear    widget.Clickable
}

func newEditor(text string) widget.Editor {
	e := widget.Editor{SingleLine: true}
	e.SetText(text)
	return e
}

func (u *UI) openAccounts() {
	sc := &u.accts
	sc.open = true
	sc.err = ""
	sc.drafts = nil
	sc.list.Axis = layout.Vertical
	for _, a := range u.app.accounts {
		d := &acctDraft{acct: a, agent: a.Cfg.agent(), theme: a.Cfg.Theme, accent: a.Cfg.Accent, background: a.Cfg.Background, foreground: a.Cfg.Foreground}
		d.kind.Value = a.Cfg.kind()
		d.name = newEditor(a.Cfg.Name)
		d.dir = newEditor(a.Cfg.ConfigDir)
		d.defaultDir = newEditor(a.Cfg.DefaultDir)
		sc.drafts = append(sc.drafts, d)
	}
}

func (u *UI) addAccountDraft() {
	sc := &u.accts
	var used []AccountConfig
	for _, d := range sc.drafts {
		used = append(used, AccountConfig{Theme: d.theme, Accent: d.accent, Background: d.background})
	}
	d := &acctDraft{agent: agentClaude, theme: defaultTheme(), accent: suggestAccent(used), color: newColorPicker(accentPresets)}
	sc.suggestKind(d)
	d.name = newEditor("")
	sc.suggestName(d)
	d.dir = newEditor("")
	d.defaultDir = newEditor("~")
	sc.drafts = append(sc.drafts, d)
	sc.list.Position.First = len(sc.drafts) // scroll to it
}

// suggestKind preselects a new account's type: Personal, or Enterprise when the
// agent has only Personal accounts so far. A type the user picked stays.
func (sc *accountsScreen) suggestKind(d *acctDraft) {
	if d.acct != nil || d.kindSet {
		return
	}
	has := map[string]bool{}
	for _, x := range sc.drafts {
		if x != d && !x.removed && x.agent == d.agent {
			has[x.kind.Value] = true
		}
	}
	d.kind.Value = kindPersonal
	if has[kindPersonal] && !has[kindEnterprise] {
		d.kind.Value = kindEnterprise
	}
}

// agyTaken reports whether another account already uses agy's only login.
func (sc *accountsScreen) agyTaken(d *acctDraft) bool {
	for _, x := range sc.drafts {
		if x != d && !x.removed && x.agent == agentAntigravity {
			return true
		}
	}
	return false
}

// suggestName names a new account after its agent and type, unless the user
// has typed a name.
func (sc *accountsScreen) suggestName(d *acctDraft) {
	if d.acct != nil || d.name.Text() != d.autoName {
		return
	}
	name := "Personal"
	if d.kind.Value == kindEnterprise {
		name = "Work"
	}
	switch d.agent {
	case agentCodex:
		name = "Codex"
	case agentAntigravity:
		name = "Antigravity"
	case agentGrok:
		name = "Grok"
	}
	taken := func(n string) bool {
		for _, x := range sc.drafts {
			if x != d && strings.EqualFold(strings.TrimSpace(x.name.Text()), n) {
				return true
			}
		}
		return false
	}
	base := name
	for i := 2; taken(name); i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	d.autoName = name
	d.name.SetText(name)
}

// newDir is the folder a new account gets when none is typed: ~/.claude-<name>.
// The first Codex or Grok account takes the folder its CLI already uses.
func (sc *accountsScreen) newDir(d *acctDraft) string {
	base := "~/.claude"
	if d.agent == agentCodex || d.agent == agentGrok {
		base = "~/." + d.agent
		first := true
		for _, x := range sc.drafts {
			if x == d {
				break
			}
			if !x.removed && x.agent == d.agent && (AccountConfig{Agent: d.agent, ConfigDir: strings.TrimSpace(x.dir.Text())}).configHome() == expandHome(base) {
				first = false
			}
		}
		if first {
			return base
		}
	}
	return base + "-" + firstNonEmpty(slug(d.name.Text()), "account")
}

// config turns a draft into a config entry. newDir is the folder for a new
// account that has none typed.
func (d *acctDraft) config(newDir string) AccountConfig {
	c := AccountConfig{
		Name:       strings.TrimSpace(d.name.Text()),
		Agent:      d.agent,
		Type:       d.kind.Value,
		ConfigDir:  strings.TrimSpace(d.dir.Text()),
		DefaultDir: strings.TrimSpace(d.defaultDir.Text()),
		Theme:      d.theme,
		Accent:     d.accent,
		Background: d.background,
		Foreground: d.foreground,
	}
	if d.acct != nil {
		c.Defaults = d.acct.Cfg.Defaults // set in the menus under the message box
	}
	if c.Agent == agentClaude {
		c.Agent = "" // the default; keeps existing configs unchanged
	}
	if c.isAgy() {
		c.ConfigDir = "" // agy keeps its login in the keyring
	} else if c.ConfigDir == "" && d.acct == nil {
		c.ConfigDir = newDir
	}
	// The default folder must stay "unset": with CLAUDE_CONFIG_DIR set, Claude
	// also moves ~/.claude.json inside the folder and would look logged out.
	if _, def := c.homeVar(); filepath.Clean(expandHome(c.ConfigDir)) == def {
		c.ConfigDir = ""
	}
	if c.DefaultDir == "" {
		c.DefaultDir = "~"
	}
	if c.Theme == "" {
		c.Theme = defaultTheme()
	}
	return c
}

func (u *UI) saveAccounts() {
	sc := &u.accts
	var keep []*acctDraft
	var cfgs []AccountConfig
	names := map[string]bool{}
	dirs := map[string]string{}
	agy := ""
	for _, d := range sc.drafts {
		if d.removed {
			continue
		}
		c := d.config(sc.newDir(d))
		if c.Name == "" {
			sc.err = "Every account needs a name."
			return
		}
		if names[strings.ToLower(c.Name)] {
			sc.err = "Two accounts are called \"" + c.Name + "\"."
			return
		}
		names[strings.ToLower(c.Name)] = true
		if c.isAgy() {
			if agy != "" {
				sc.err = c.Name + " and " + agy + " are both Antigravity accounts, but Google's Antigravity CLI keeps a single login per computer."
				return
			}
			agy = c.Name
		} else {
			if other, ok := dirs[c.configHome()]; ok {
				sc.err = c.Name + " and " + other + " use the same folder."
				return
			}
			dirs[c.configHome()] = c.Name
		}
		keep = append(keep, d)
		cfgs = append(cfgs, c)
	}
	if len(keep) == 0 {
		sc.err = "Keep at least one account."
		return
	}
	u.app.applyAccounts(keep, cfgs)
	u.filterIdx = -1
	for _, p := range u.panes {
		p.draft = nil
	}
	sc.open = false
}

// applyAccounts swaps in the edited account list (called with the app lock held).
func (app *App) applyAccounts(drafts []*acctDraft, cfgs []AccountConfig) {
	kept := map[*Account]bool{}
	for _, d := range drafts {
		if d.acct != nil {
			kept[d.acct] = true
		}
	}
	// drop removed accounts
	for _, a := range app.accounts {
		if kept[a] {
			continue
		}
		for k, s := range app.sessions {
			if s.Acct == a {
				delete(app.sessions, k)
			}
		}
		for _, v := range app.views() {
			if v.active != nil && v.active.Acct == a {
				v.active = nil
			}
			if v.draftAcct == a {
				v.draftAcct = nil
			}
		}
		if a.client != nil {
			go a.client.Close()
		}
	}
	picked := app.newAccount() // before names change
	app.cfg.Accounts = cfgs
	var accts []*Account
	var restart, start []*Account
	for i, d := range drafts {
		c := &app.cfg.Accounts[i]
		a := d.acct
		if a == nil {
			a = &Account{}
			start = append(start, a)
			if !c.isAgy() {
				os.MkdirAll(c.configHome(), 0o700)
			}
		} else if !c.isAgy() && a.Cfg.configHome() != c.configHome() {
			restart = append(restart, a)
		}
		if a == picked && app.cfg.NewSessionAccount != "" {
			app.cfg.NewSessionAccount = c.Name // follows a rename
		}
		a.Pal = paletteFor(*c)
		a.Idx = i
		a.Cfg = c
		accts = append(accts, a)
	}
	app.accounts = accts
	saveConfig(app.cfg)
	for _, a := range restart {
		go app.reconnect(a, "Reconnected "+a.Cfg.Name+" with its new folder.")
	}
	for _, a := range start {
		go func() {
			app.startAccount(a)
			// Not signed in yet: open the login right away. Antigravity has no
			// credentials file to look for, but listing its sessions told.
			var missing bool
			if a.Cfg.isAgy() {
				app.mu.Lock()
				missing = a.Status == signedOutStatus
				app.mu.Unlock()
			} else {
				_, err := os.Stat(a.Cfg.credentials())
				missing = err != nil
			}
			if missing {
				app.mu.Lock()
				if a.Ready {
					app.login(a, "claude-ai-login", func(text string, isErr bool) { a.LoginNote = text })
				}
				app.mu.Unlock()
				app.invalidate()
			}
		}()
	}
}

// ---------------------------------------------------------------------------
// Layout

func (u *UI) layoutAccounts(gtx C) D {
	app := u.app
	sc := &u.accts
	if sc.cancel.Clicked(gtx) {
		sc.open = false
		return D{}
	}
	if sc.addBtn.Clicked(gtx) {
		u.addAccountDraft()
	}
	if sc.saveBtn.Clicked(gtx) {
		u.saveAccounts()
		if !sc.open {
			return D{}
		}
	}
	live := 0
	for _, d := range sc.drafts {
		if !d.removed {
			live++
		}
	}
	for _, d := range sc.drafts {
		for i, id := range agentIDs {
			if d.agentBtns[i].Clicked(gtx) && d.acct == nil && !(id == agentAntigravity && sc.agyTaken(d)) {
				d.agent = id
				sc.suggestKind(d)
				sc.suggestName(d)
			}
		}
		if d.acct == nil {
			if c, ok := d.color.update(gtx); ok {
				d.accent = c
			}
			if d.wheelBtn.Clicked(gtx) {
				d.wheel = !d.wheel
			}
		}
		if d.kind.Update(gtx) {
			d.kindSet = true
			sc.suggestName(d)
		}
		if d.removeBtn.Clicked(gtx) {
			if d.removed || live > 1 {
				d.removed = !d.removed
			}
		}
		if d.themeBtn.Clicked(gtx) && d.acct != nil {
			u.openPicker(d.acct)
			u.pickerDraft = d
		}
		if d.loginBtn.Clicked(gtx) && d.acct != nil {
			a := d.acct
			app.login(a, "claude-ai-login", func(text string, isErr bool) { a.LoginNote = text })
		}
	}

	return layout.Inset{Top: 16, Left: 22, Right: 22, Bottom: 16}.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, u.label("Accounts", u.size*1.3, u.p.Bright, true).Layout),
					layout.Rigid(func(gtx C) D { return u.button(gtx, &sc.cancel, "Cancel", u.p.Bg, u.p.Dim, true) }),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(func(gtx C) D { return u.button(gtx, &sc.saveBtn, "Save", u.p.Accent, u.p.OnAcc, false) }),
				)
			}),
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Top: 4, Bottom: 12}.Layout(gtx, u.label(
					"Each Claude Code or Codex account is a config folder with its own login and history; "+
						"an Antigravity account uses the agy CLI's login. "+
						"Removing an account only removes it from ccdesk; nothing is deleted.",
					u.size*0.8, u.p.Dim, false).Layout)
			}),
			layout.Rigid(func(gtx C) D {
				if sc.err == "" {
					return D{}
				}
				return layout.Inset{Bottom: 10}.Layout(gtx, u.label(sc.err, u.size*0.85, u.p.Red, true).Layout)
			}),
			layout.Flexed(1, func(gtx C) D {
				l := u.scrollList(&sc.list)
				return l.Layout(gtx, len(sc.drafts)+1, func(gtx C, i int) D {
					return u.centered(gtx, func(gtx C) D {
						if i == len(sc.drafts) {
							return layout.Inset{Top: 4}.Layout(gtx, func(gtx C) D {
								return u.button(gtx, &sc.addBtn, "+ Add account", u.p.Bg, u.p.Fg, true)
							})
						}
						return u.accountCard(gtx, sc.drafts[i])
					})
				})
			}),
		)
	})
}

func (u *UI) accountCard(gtx C, d *acctDraft) D {
	pal := paletteFor(AccountConfig{Theme: d.theme, Accent: d.accent, Background: d.background, Foreground: d.foreground})
	return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return widget.Border{Color: withAlpha(pal.Accent, 0xa0), CornerRadius: 8, Width: 1.5}.Layout(gtx, func(gtx C) D {
			return bgBox(gtx, u.p.Side, 8, func(gtx C) D {
				return layout.UniformInset(14).Layout(gtx, func(gtx C) D {
					if d.removed {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, u.label(d.name.Text()+" will be removed from ccdesk when you save.", u.size*0.9, u.p.Dim, false).Layout),
							layout.Rigid(func(gtx C) D { return u.button(gtx, &d.removeBtn, "Undo", u.p.Side, u.p.Fg, true) }),
						)
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						// name, status, actions
						layout.Rigid(func(gtx C) D {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx C) D {
									s := gtx.Dp(12)
									fillRect(gtx, pal.Accent, image.Pt(s, s), s/2)
									return D{Size: image.Pt(s+gtx.Dp(10), s)}
								}),
								layout.Flexed(1, func(gtx C) D {
									return u.field(gtx, &d.name, "Account name", u.size*1.05, false, true)
								}),
								layout.Rigid(layout.Spacer{Width: 12}.Layout),
								layout.Rigid(u.label(u.acctStatus(d), u.size*0.78, u.p.Dim, false).Layout),
							)
						}),
						layout.Rigid(layout.Spacer{Height: 10}.Layout),
						layout.Rigid(func(gtx C) D { return u.agentRow(gtx, d) }),
						layout.Rigid(func(gtx C) D {
							if d.acct != nil || !u.accts.agyTaken(d) {
								return D{}
							}
							return layout.Inset{Top: 6, Left: 150}.Layout(gtx, u.label(
								"Google's Antigravity CLI keeps a single login per computer, so it can't have a second account here.",
								u.size*0.78, u.p.Dim, false).Layout)
						}),
						layout.Rigid(layout.Spacer{Height: 6}.Layout),
						layout.Rigid(func(gtx C) D { return u.kindRow(gtx, d) }),
						layout.Rigid(layout.Spacer{Height: 6}.Layout),
						layout.Rigid(func(gtx C) D {
							if d.acct != nil {
								return D{}
							}
							return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D { return u.accentRow(gtx, d, pal.Accent) })
						}),
						layout.Rigid(func(gtx C) D {
							if d.agent == agentAntigravity {
								return D{}
							}
							label, hint := "Claude folder", "~/.claude (Claude's default)"
							if d.agent == agentCodex {
								label, hint = "Codex folder", "~/.codex (Codex's default)"
							} else if d.agent == agentGrok {
								label, hint = "Grok folder", "~/.grok (Grok's default)"
							}
							if dir := u.accts.newDir(d); d.acct == nil && dir != "~/."+d.agent {
								hint = dir + " (created for you)"
							}
							return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
								return u.labeledField(gtx, label, &d.dir, hint)
							})
						}),
						layout.Rigid(func(gtx C) D {
							return u.labeledField(gtx, "New sessions in", &d.defaultDir, "~")
						}),
						layout.Rigid(layout.Spacer{Height: 10}.Layout),
						layout.Rigid(func(gtx C) D {
							var kids []layout.FlexChild
							btn := func(b *widget.Clickable, txt string) layout.FlexChild {
								return layout.Rigid(func(gtx C) D {
									return layout.Inset{Right: 8}.Layout(gtx, func(gtx C) D { return u.button(gtx, b, txt, u.p.Side, u.p.Fg, true) })
								})
							}
							if d.acct != nil {
								kids = append(kids, btn(&d.themeBtn, "Colors…"), btn(&d.loginBtn, "Log in"))
							} else {
								kids = append(kids, layout.Rigid(u.label("Save, then log in", u.size*0.78, u.p.Dim, false).Layout))
							}
							kids = append(kids, layout.Flexed(1, func(gtx C) D { return D{Size: image.Pt(gtx.Constraints.Min.X, 0)} }))
							kids = append(kids, layout.Rigid(func(gtx C) D { return u.button(gtx, &d.removeBtn, "Remove", u.p.Side, u.p.Red, true) }))
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
						}),
						layout.Rigid(func(gtx C) D {
							if d.acct == nil || d.acct.LoginNote == "" {
								return D{}
							}
							return layout.Inset{Top: 8}.Layout(gtx, u.label(d.acct.LoginNote, u.size*0.78, u.p.Dim, false).Layout)
						}),
					)
				})
			})
		})
	})
}

func (u *UI) acctStatus(d *acctDraft) string {
	a := d.acct
	switch {
	case a == nil:
		return "new"
	case a.loggingIn:
		return "logging in…"
	case a.Status == "starting":
		return "connecting…"
	case a.Status != "" && a.Status != signedOutStatus:
		return a.Status
	case signedIn(a):
		return "signed in · " + a.Plan
	}
	return "not signed in"
}

// agentRow shows the account's agent; a new account can switch between them.
func (u *UI) agentRow(gtx C, d *acctDraft) D {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Dp(150)
			return u.label("Agent", u.size*0.8, u.p.Dim, true).Layout(gtx)
		}),
		layout.Rigid(func(gtx C) D {
			if d.acct != nil {
				return u.label(productName(d.agent), u.size*0.9, u.p.Fg, false).Layout(gtx)
			}
			choice := func(b *widget.Clickable, txt string, on bool) layout.FlexChild {
				return layout.Rigid(func(gtx C) D {
					return layout.Inset{Right: 8}.Layout(gtx, func(gtx C) D {
						if on {
							return u.button(gtx, b, txt, u.p.Accent, u.p.OnAcc, false)
						}
						return u.button(gtx, b, txt, u.p.Side, u.p.Fg, true)
					})
				})
			}
			var kids []layout.FlexChild
			for i, id := range agentIDs {
				if id == agentAntigravity && u.accts.agyTaken(d) {
					kids = append(kids, layout.Rigid(func(gtx C) D { // looks disabled; the card says why
						return borderBox(gtx, withAlpha(u.p.Dim, 0x40), 6, 1, func(gtx C) D {
							return layout.Inset{Top: 5, Bottom: 5, Left: 12, Right: 12}.Layout(gtx,
								u.label(productName(id), u.size*0.82, withAlpha(u.p.Dim, 0x80), true).Layout)
						})
					}))
					continue
				}
				kids = append(kids, choice(&d.agentBtns[i], productName(id), d.agent == id))
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, kids...)
		}),
	)
}

// kindRow is the Personal / Enterprise choice, shown under the agent's name in
// the sidebar and the header.
func (u *UI) kindRow(gtx C, d *acctDraft) D {
	option := func(kind string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			r := material.RadioButton(u.th, &d.kind, kind, kindLabel(kind))
			r.Font = u.font(false, false, false)
			r.TextSize = sp(u.size * 0.9)
			r.Size = 20
			r.Color, r.IconColor = u.p.Fg, u.p.Dim
			if d.kind.Value == kind {
				r.IconColor = u.p.Accent
			}
			return layout.Inset{Right: 12}.Layout(gtx, r.Layout)
		})
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Dp(150)
			return u.label("Type", u.size*0.8, u.p.Dim, true).Layout(gtx)
		}),
		option(kindPersonal), option(kindEnterprise),
	)
}

// accentRow is a new account's color choice.
func (u *UI) accentRow(gtx C, d *acctDraft, c color.NRGBA) D {
	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Dp(150)
			return layout.Inset{Top: 6}.Layout(gtx, u.label("Color", u.size*0.8, u.p.Dim, true).Layout)
		}),
		layout.Flexed(1, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return u.presetRow(gtx, d.color, d.accent, layout.Rigid(func(gtx C) D {
						return u.choiceButton(gtx, &d.wheelBtn, "Custom…", d.wheel)
					}))
				}),
				layout.Rigid(func(gtx C) D {
					if !d.wheel {
						return D{}
					}
					return u.layoutWheel(gtx, d.color, c)
				}),
			)
		}),
	)
}

func (u *UI) labeledField(gtx C, label string, ed *widget.Editor, hint string) D {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min.X = gtx.Dp(150)
			return u.label(label, u.size*0.8, u.p.Dim, true).Layout(gtx)
		}),
		layout.Flexed(1, func(gtx C) D { return u.field(gtx, ed, hint, u.size*0.9, true, false) }),
	)
}

func (u *UI) field(gtx C, ed *widget.Editor, hint string, size float32, mono, bold bool) D {
	border := withAlpha(u.p.Dim, 0x70)
	if gtx.Focused(ed) {
		border = u.p.Accent
	}
	return widget.Border{Color: border, CornerRadius: 6, Width: 1}.Layout(gtx, func(gtx C) D { return u.fieldInner(gtx, ed, hint, size, mono, bold) })
}

func (u *UI) fieldInner(gtx C, ed *widget.Editor, hint string, size float32, mono, bold bool) D {
	return bgBox(gtx, u.p.Deep, 6, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Top: 5, Bottom: 5, Left: 10, Right: 10}.Layout(gtx, func(gtx C) D {
			pointer.CursorText.Add(gtx.Ops)
			e := material.Editor(u.th, ed, hint)
			e.Font = u.font(bold, false, mono)
			e.TextSize = sp(size)
			e.Color = u.p.Fg
			e.HintColor = withAlpha(u.p.Dim, 0xb0)
			e.SelectionColor = withAlpha(u.p.Accent, 0x60)
			return e.Layout(gtx)
		})
	})
}
