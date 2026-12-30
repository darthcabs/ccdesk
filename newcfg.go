package main

// Settings for a new session. Agents only report their menus (model, effort,
// mode) and defaults for an existing session, so the first time the new-session
// page opens for an account, ccdesk creates a session just to read them, and
// closes it. Later session/new answers keep them current. Codex and Antigravity
// also report the subscription then, so for them this happens on connecting.

import (
	"log"
	"maps"
	"os"
	"os/exec"
	"slices"
)

// cloneConfig copies options, so changing one session's values can't alter another's.
func cloneConfig(in []ConfigOption) []ConfigOption {
	out := make([]ConfigOption, len(in))
	for i, o := range in {
		o.Options = append([]ConfigChoice(nil), o.Options...)
		out[i] = o
	}
	return out
}

// fillDraft gives a new-session draft the account's default settings, asking
// the agent for them if they aren't known yet. Called every frame the draft is
// shown, with the app lock held.
func (app *App) fillDraft(s *Session) {
	if len(s.Config) > 0 {
		return
	}
	if len(s.Acct.NewCfg) > 0 {
		s.Config = cloneConfig(s.Acct.NewCfg)
		for i := range s.Config { // shown now, sent once the session exists (applyDefaults)
			if o := &s.Config[i]; o.has(s.Acct.Cfg.Defaults[o.ID]) {
				o.CurrentValue = s.Acct.Cfg.Defaults[o.ID]
			}
		}
		return
	}
	app.askNewCfg(s.Acct)
}

// has reports whether v is one of o's choices.
func (o *ConfigOption) has(v string) bool {
	return slices.ContainsFunc(o.Options, func(c ConfigChoice) bool { return c.Value == v })
}

// startsWith reports whether a's new sessions start with o's current value.
func (a *Account) startsWith(o *ConfigOption) bool {
	if v := a.Cfg.Defaults[o.ID]; v != "" {
		return v == o.CurrentValue
	}
	for i := range a.NewCfg {
		if a.NewCfg[i].ID == o.ID {
			return a.NewCfg[i].CurrentValue == o.CurrentValue
		}
	}
	return false
}

// toggleDefault makes o's current value the one a's new sessions start with
// or, if it already is, goes back to the agent's own default.
func (app *App) toggleDefault(a *Account, o *ConfigOption) {
	d := maps.Clone(a.Cfg.Defaults) // an open Accounts screen may hold the old one
	if d == nil {
		d = map[string]string{}
	}
	if !a.startsWith(o) {
		d[o.ID] = o.CurrentValue
		app.setToast("New " + app.who(a) + " sessions will use " + o.Name + ": " + o.currentName())
	} else if d[o.ID] != "" {
		delete(d, o.ID)
		app.setToast("New " + app.who(a) + " sessions will use the agent's own " + o.Name)
	}
	a.Cfg.Defaults = d
	saveConfig(app.cfg)
}

// applyDefaults sets the account's defaults and the choices made on the draft
// (which win) on a session that just started or was reopened. One at a time,
// the model first: which efforts there are can depend on it.
func (app *App) applyDefaults(s *Session, picked map[string]string) {
	done := map[string]bool{}
	next := func() (id, value string) {
		app.mu.Lock()
		defer app.mu.Unlock()
		for _, model := range []bool{true, false} {
			for i := range s.Config {
				o := &s.Config[i]
				if (o.ID == "model") != model || done[o.ID] {
					continue
				}
				if v, ok := picked[o.ID]; ok {
					return o.ID, v
				}
				if v := s.Acct.Cfg.Defaults[o.ID]; v != o.CurrentValue && o.has(v) {
					return o.ID, v
				}
			}
		}
		return "", ""
	}
	for {
		id, value := next()
		if id == "" {
			return
		}
		done[id] = true
		app.setConfigSync(s, id, value)
	}
}

// askNewCfg reads the account's new-session settings in the background, once
// per connection. Called with the app lock held.
func (app *App) askNewCfg(a *Account) {
	if !a.Ready || a.client == nil || a.newCfgFrom == a.client {
		return
	}
	a.newCfgFrom = a.client
	go app.readNewCfg(a, a.client, expandHome(a.Cfg.DefaultDir))
}

func (app *App) readNewCfg(a *Account, c *ACPClient, cwd string) {
	if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		cwd = home()
	}
	var res struct {
		SessionID     string         `json:"sessionId"`
		ConfigOptions []ConfigOption `json:"configOptions"`
		Meta          agyTier        `json:"_meta"`
	}
	params := map[string]any{"cwd": cwd, "mcpServers": []any{}}
	if a.Cfg.isCodex() { // keeps it out of Codex's history
		params["_meta"] = map[string]any{"codex": map[string]any{"ephemeral": true}}
	}
	agent := c
	if a.Cfg.isAgy() {
		var err error
		if agent, err = app.startSpareAgy(a); err != nil {
			log.Printf("%s: reading new-session settings: %v", a.Cfg.Name, err)
			return
		}
		defer func() {
			agent.finish()
			if res.SessionID != "" {
				app.agyDropEmpty(a, res.SessionID)
			}
		}()
	}
	if err := agent.Call("session/new", params, &res); err != nil {
		log.Printf("%s: reading new-session settings: %v", a.Cfg.Name, err)
		return
	}
	app.mu.Lock()
	if a.client == c && len(a.NewCfg) == 0 {
		draft := &Session{Acct: a}
		draft.setOptions(res.ConfigOptions)
		a.NewCfg = cloneConfig(draft.Config)
	}
	if p := res.Meta.plan(); p != "" && a.client == c {
		a.tier, a.Plan = p, p
	}
	app.mu.Unlock()
	app.invalidate()
	if res.SessionID == "" {
		return
	}
	if err := agent.Call("session/close", map[string]any{"sessionId": res.SessionID}, nil); err != nil {
		log.Printf("%s: closing the settings session: %v", a.Cfg.Name, err)
	}
	if a.Cfg.isGrok() {
		grokDropEmpty(a, c, res.SessionID)
	}
}

// startSpareAgy starts a second agy just for reading the settings. agy keeps a
// closed session's file open until it exits, and Windows can't delete an open
// file, so the account's own agy would leave an "(untitled)" conversation behind.
func (app *App) startSpareAgy(a *Account) (*ACPClient, error) {
	bin, args, err := app.connectorCommand(a)
	if err != nil {
		return nil, err
	}
	app.mu.Lock()
	env := a.env
	app.mu.Unlock()
	c, err := StartACP(bin, args, env, "")
	if err != nil {
		return nil, err
	}
	if err := c.Call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}, nil); err != nil {
		c.finish()
		return nil, err
	}
	return c, nil
}

// agyDropEmpty deletes the empty conversation agy saves for a session that was
// only opened to read its settings, once the agy that made it has exited.
// id must be one ccdesk just created.
func (app *App) agyDropEmpty(a *Account, id string) {
	bin, err := app.agyBinary()
	if err != nil {
		return
	}
	app.mu.Lock()
	env := a.env
	app.mu.Unlock()
	cmd := exec.Command(bin, "conversations", "clean", "--yes", id)
	cmd.Env = env
	noConsole(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("%s: removing the settings session: %v: %s", a.Cfg.Name, err, out)
	}
}
