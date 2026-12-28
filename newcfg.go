package main

// Settings for a new session. Agents only report their menus (model, effort,
// mode) and defaults for an existing session, so the first time the new-session
// page opens for an account, ccdesk creates a session just to read them, and
// closes it. Later session/new answers keep them current. Codex and Antigravity
// also report the subscription then, so for them this happens on connecting.

import (
	"log"
	"os"
	"os/exec"
	"time"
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
		return
	}
	app.askNewCfg(s.Acct)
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
	if err := c.Call("session/new", params, &res); err != nil {
		log.Printf("%s: reading new-session settings: %v", a.Cfg.Name, err)
		return
	}
	app.mu.Lock()
	if a.client == c && len(a.NewCfg) == 0 {
		a.NewCfg = cloneConfig(res.ConfigOptions)
	}
	if p := res.Meta.plan(); p != "" && a.client == c {
		a.tier, a.Plan = p, p
	}
	app.mu.Unlock()
	app.invalidate()
	if res.SessionID == "" {
		return
	}
	if err := c.Call("session/close", map[string]any{"sessionId": res.SessionID}, nil); err != nil {
		log.Printf("%s: closing the settings session: %v", a.Cfg.Name, err)
	}
	if a.Cfg.isAgy() {
		app.agyDropEmpty(a, res.SessionID)
	}
}

// agyDropEmpty deletes the empty conversation agy saves for a session that was
// only opened to read its settings. id must be one ccdesk just created.
func (app *App) agyDropEmpty(a *Account, id string) {
	bin, err := app.agyBinary()
	if err != nil {
		return
	}
	time.Sleep(time.Second) // let agy finish writing it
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
