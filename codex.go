package main

// OpenAI Codex accounts. Codex has no ACP server of its own; codex-acp (a
// Node.js adapter from the same project as claude-agent-acp) runs the installed
// Codex CLI and translates. It covers quota, titles, archiving and the plan
// name, so little differs from Claude: the config folder is CODEX_HOME, login
// is `codex login`, and a message sent mid-turn goes through "steering".

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// codexBinary finds the Codex CLI on PATH.
func codexBinary() (string, error) {
	if p := cliOnPath("codex"); p != "" {
		return p, nil
	}
	return "", errors.New("the Codex CLI (codex) isn't installed or not on PATH")
}

// cliOnPath finds an agent's CLI ("" if it isn't there). Omarchy's dispatcher of
// the same name is skipped: it picks an account itself, and here the account decides.
func cliOnPath(name string) string {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" || strings.Contains(filepath.ToSlash(dir), "/omarchy/agent-accounts/bin") {
			continue
		}
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return p
		}
	}
	return ""
}

// codexConnector is the command that runs codex-acp: the configured or default
// script (with node) or program, else codex-acp on PATH.
func (app *App) codexConnector() (string, []string, error) {
	p := connectorPath(firstNonEmpty(app.cfg.CodexConnector, defaultCodexConnector))
	if _, err := os.Stat(p); err != nil {
		if app.cfg.CodexConnector == "" {
			if found, err := exec.LookPath("codex-acp"); err == nil {
				return found, nil, nil
			}
		}
		return "", nil, errors.New("the Codex connector isn't installed (" + shortenHome(p) + "); see the README")
	}
	if strings.EqualFold(filepath.Ext(p), ".js") {
		node, err := exec.LookPath("node")
		if err != nil {
			return "", nil, errors.New("the Codex connector needs Node.js (node), which isn't on PATH")
		}
		return node, []string{p}, nil
	}
	return p, nil, nil
}

var dayLimitRe = regexp.MustCompile(`^(\d+)d limit$`)

// tidyCodexPools makes codex-acp's quota read like the others': its "codex"
// pool is the plan's, and "30d limit" is a "30-day limit".
func tidyCodexPools(pools []QuotaPool) {
	for i := range pools {
		p := &pools[i]
		if p.PoolID == "codex" {
			p.PoolID, p.Label = "plan", firstNonEmpty(p.Label, "Plan usage")
		}
		for j := range p.Meters {
			p.Meters[j].Label = dayLimitRe.ReplaceAllString(p.Meters[j].Label, "$1-day limit")
		}
	}
}

// steer adds a message to the running turn. Codex queues an ordinary prompt
// until the turn ends, where Claude and Antigravity take it in. If no turn can
// take it any more, it's sent as a normal prompt.
func (app *App) steer(s *Session, blocks []map[string]any) {
	app.mu.Lock()
	c := s.Acct.client
	app.mu.Unlock()
	if c != nil {
		var res struct {
			Outcome string `json:"outcome"`
		}
		err := c.Call("_session/steering", map[string]any{"sessionId": s.ID, "prompt": blocks,
			"_meta": map[string]any{"steering": map[string]any{"idleBehavior": "promptRequired"}}}, &res)
		if err == nil && res.Outcome == "injected" {
			return
		}
	}
	app.mu.Lock()
	app.startPrompt(s, blocks)
	app.mu.Unlock()
	app.invalidate()
}
