package main

// Grok Build accounts: `grok agent stdio` is the CLI's own ACP server, the
// config folder is GROK_HOME and login is `grok login`. What ACP doesn't cover
// goes through xAI's own methods (x.ai/..., "_x.ai/..." on the wire): usage,
// rename, messages sent mid-turn, questions and plan approval.
//
// Grok has no menu for its permission mode, so ccdesk adds one (grokModes).

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
)

// grokBinary finds the Grok CLI: the configured path, else grok on PATH.
func (app *App) grokBinary() (string, error) {
	if app.cfg.Grok != "" {
		p := expandHome(app.cfg.Grok)
		if _, err := os.Stat(p); err != nil {
			return "", errors.New("the configured grok (" + p + ") doesn't exist")
		}
		return p, nil
	}
	if p := cliOnPath("grok"); p != "" {
		return p, nil
	}
	return "", errors.New("the Grok CLI (grok) isn't installed or not on PATH")
}

// ---------------------------------------------------------------------------
// Permission mode

const (
	grokDefault = "default"
	grokAuto    = "auto"
	grokAlways  = "always-approve"
	grokPlan    = "plan"
)

var grokModes = []ConfigChoice{
	{Value: grokDefault, Name: "Default", Description: "Ask before edits and commands"},
	{Value: grokAuto, Name: "Auto", Description: "Grok decides what's safe and asks about the rest"},
	{Value: grokPlan, Name: "Plan", Description: "Plan first, change nothing until you approve"},
	{Value: grokAlways, Name: "Always approve", Description: "Never ask, whatever the command"},
}

func (s *Session) isGrok() bool { return s.Acct != nil && s.Acct.Cfg.isGrok() }

// setOptions stores the settings an agent reported, for Grok with the mode menu added.
func (s *Session) setOptions(opts []ConfigOption) {
	if s.isGrok() {
		if s.ModeID == "" {
			s.ModeID = grokDefault
		}
		opts = append([]ConfigOption{{ID: "mode", Name: "Mode", Category: "mode", Type: "select", CurrentValue: s.ModeID, Options: grokModes}}, opts...)
	}
	s.Config = opts
}

// showMode makes id the session's current mode on screen.
func (s *Session) showMode(id string) {
	s.ModeID = id
	for i := range s.Config {
		if s.Config[i].ID == "mode" {
			s.Config[i].CurrentValue = id
		}
	}
}

// setGrokMode changes a session's mode. Plan is an ACP mode; the permission
// modes aren't. Grok takes one when a session is loaded, also if it's open
// already, but that can only loosen it. Going back to asking is a notification
// that reaches every session of the process, so the others get theirs again.
func (app *App) setGrokMode(s *Session, id string) error {
	a := s.Acct
	a.grokMode.Lock()
	defer a.grokMode.Unlock()
	app.mu.Lock()
	c, old := a.client, s.grokPerm
	perm := old // plan keeps it, for when the plan is approved
	if id != grokPlan {
		if perm = id; id == grokDefault {
			perm = ""
		}
	}
	s.grokPerm = perm // before set_mode, whose update shows it
	s.showMode(id)
	app.mu.Unlock()
	if c == nil {
		return errors.New("not connected")
	}
	mode := grokDefault
	if id == grokPlan {
		mode = grokPlan
	}
	err := c.Call("session/set_mode", map[string]any{"sessionId": s.ID, "modeId": mode}, nil)
	if err == nil && perm != old {
		if perm != "" {
			err = app.grokAttach(c, s, perm)
		} else if err = c.Notify("_x.ai/yolo_mode_changed", map[string]any{"yolo_mode": false, "auto_mode": false, "permission_mode": "default"}); err == nil {
			app.mu.Lock()
			others := map[*Session]string{}
			for _, o := range app.sessions {
				if o != s && o.Acct == a && o.grokPerm != "" {
					others[o] = o.grokPerm
				}
			}
			app.mu.Unlock()
			for o, p := range others {
				if e := app.grokAttach(c, o, p); e != nil {
					app.mu.Lock()
					o.grokPerm = ""
					o.showMode(grokDefault)
					o.add(&Item{Kind: KError, Text: "Grok went back to asking for permission: " + e.Error()})
					app.mu.Unlock()
				}
			}
		}
	}
	app.mu.Lock()
	if err != nil {
		s.grokPerm = old
		s.showMode(firstNonEmpty(old, grokDefault))
	} else {
		s.showMode(id)
	}
	app.mu.Unlock()
	return err
}

// grokAttach loads an open session again, without its history, to give it a
// permission mode. A turn that is running carries on.
func (app *App) grokAttach(c *ACPClient, s *Session, perm string) error {
	return c.Call("session/load", map[string]any{"sessionId": s.ID, "cwd": s.CWD, "mcpServers": []any{},
		"_meta": map[string]any{"noReplay": true, "yoloMode": perm == grokAlways, "autoMode": perm == grokAuto}}, nil)
}

// ---------------------------------------------------------------------------
// Usage

type grokBilling struct {
	Config struct {
		UsedPercent *float64 `json:"creditUsagePercent"`
		Period      *struct {
			Type string `json:"type"`
			End  string `json:"end"`
		} `json:"currentPeriod"`
	} `json:"config"`
	Tier string `json:"subscription_tier"`
}

// pools converts Grok's billing answer. It leaves out the percentage while nothing is used.
func (b grokBilling) pools() []QuotaPool {
	p := b.Config.Period
	if p == nil {
		return nil
	}
	used := 0.0
	if b.Config.UsedPercent != nil {
		used = max(0, min(100, *b.Config.UsedPercent))
	}
	label := "Usage limit"
	switch p.Type {
	case "USAGE_PERIOD_TYPE_WEEKLY":
		label = "Weekly limit"
	case "USAGE_PERIOD_TYPE_MONTHLY":
		label = "Monthly limit"
	}
	pool := QuotaPool{PoolID: "plan", Label: "Plan usage", State: "available"}
	status := "ok"
	if used >= 100 {
		pool.State, status = "exhausted", "exceeded"
	}
	pool.Meters = []QuotaMeter{{MeterID: "grok", Label: label, UsedPercent: &used, ResetsAt: p.End, Status: status}}
	return []QuotaPool{pool}
}

// fetchGrokQuota is fetchQuotaLocked for Grok; the answer also names the plan.
func (app *App) fetchGrokQuota(a *Account) {
	a.quotaFetching = true
	c := a.client
	go func() {
		var res grokBilling
		err := c.Call("_x.ai/billing", map[string]any{}, &res)
		quotaDebug(a, "x.ai/billing -> %s, err=%v", meterSummary(res.pools()), err)
		app.mu.Lock()
		a.quotaFetching = false
		if a.client == c {
			if err == nil {
				a.setQuota(res.pools())
				a.Plan = firstNonEmpty(res.Tier, "Grok")
			} else if authRequired(err) {
				a.Plan = "Not logged in"
				if a.Status == "" {
					a.Status = signedOutStatus
				}
			}
		}
		app.mu.Unlock()
		app.invalidate()
	}()
}

// ---------------------------------------------------------------------------
// Sessions

// grokDropEmpty deletes the session ccdesk opened just to read its settings.
func grokDropEmpty(a *Account, c *ACPClient, id string) {
	if err := c.Call("_x.ai/session/delete", map[string]any{"sessionId": id}, nil); err != nil {
		log.Printf("%s: removing the settings session: %v", a.Cfg.Name, err)
	}
}

// interject gives the running turn a message; an ordinary prompt would wait for its end.
func (app *App) interject(s *Session, text string, blocks []map[string]any) {
	app.mu.Lock()
	c, busy := s.Acct.client, s.Busy
	app.mu.Unlock()
	if c != nil && busy && c.Call("_x.ai/interject", map[string]any{"sessionId": s.ID, "text": text, "content": blocks}, nil) == nil {
		return
	}
	app.mu.Lock()
	app.startPrompt(s, blocks)
	app.mu.Unlock()
	app.invalidate()
}

var (
	grokTitleRe     = regexp.MustCompile("(?s)^(Execute )?(.*?)`(.*)`$")
	grokInterjectRe = regexp.MustCompile(`(?s)^The user sent a message while you were working:\s*<user_query>\n?(.*?)\n?</user_query>.*$`)
)

// grokTitle writes a tool call's title like the other agents': a command by
// itself, a path without its quotes.
func grokTitle(t string) string {
	return grokTitleRe.ReplaceAllString(t, "$2$3")
}

// grokInput drops the tool's internal name from its arguments and gives the
// file the name other agents use.
func grokInput(raw json.RawMessage) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil || m == nil {
		return raw
	}
	delete(m, "variant")
	for _, k := range []string{"replace_all", "is_background"} {
		if m[k] == false {
			delete(m, k)
		}
	}
	if f, ok := m["target_file"]; ok {
		delete(m, "target_file")
		m["file_path"] = f
	}
	if len(m) == 0 {
		return nil
	}
	out, _ := json.Marshal(m)
	return out
}

// tidyGrok makes an update read like the other agents' before it's applied.
func tidyGrok(u *sessionUpdate) {
	if u.Title != nil && strings.HasPrefix(u.SessionUpdate, "tool_call") {
		t := grokTitle(*u.Title)
		u.Title = &t
	}
	u.RawInput = grokInput(u.RawInput)
	// The output is in the content too, as text; the raw one is Grok's own structure.
	if len(u.RawOutput) > 0 && len(u.Content) > 0 {
		var out struct {
			ExitCode int `json:"exit_code"`
		}
		json.Unmarshal(u.RawOutput, &out)
		u.RawOutput = nil
		var tcs []toolContent
		if out.ExitCode != 0 && json.Unmarshal(u.Content, &tcs) == nil {
			for _, tc := range tcs {
				if tc.Type == "content" && tc.Content != nil && tc.Content.Type == "text" {
					text := strings.TrimRight(tc.Content.Text, "\n")
					u.RawOutput, _ = json.Marshal(strings.TrimPrefix(fmt.Sprintf("%s\n(exit code %d)", text, out.ExitCode), "\n"))
					break
				}
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Questions and plan approval

// onGrokRequest answers x.ai requests; ok is false for one ccdesk doesn't know.
func (app *App) onGrokRequest(a *Account, method string, params json.RawMessage) (res any, ok bool) {
	var p struct {
		SessionID string  `json:"sessionId"`
		Plan      *string `json:"planContent"`
		Questions []struct {
			Question string `json:"question"`
			Multi    bool   `json:"multiSelect"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"questions"`
	}
	if method != "_x.ai/exit_plan_mode" && method != "_x.ai/ask_user_question" || json.Unmarshal(params, &p) != nil {
		return nil, false
	}
	cancelled := map[string]any{"outcome": "cancelled"}
	app.mu.Lock()
	s := app.findSession(a, p.SessionID)
	app.mu.Unlock()
	if s == nil {
		return cancelled, true
	}
	if method == "_x.ai/exit_plan_mode" {
		it := &Item{Kind: KPerm, PermHead: "Plan ready", PermTitle: "Go ahead with this plan?", PermOpts: []*PermOption{
			{ID: "approved", Name: "Yes, start", Kind: "allow_once"},
			{ID: "cancelled", Name: "Keep planning", Kind: "reject_once"},
			{ID: "abandoned", Name: "Drop the plan", Kind: "reject_once"},
		}}
		if p.Plan != nil && strings.TrimSpace(*p.Plan) != "" {
			app.mu.Lock()
			s.add(&Item{Kind: KAgent, Text: *p.Plan})
			app.mu.Unlock()
		}
		return map[string]any{"outcome": firstNonEmpty(app.ask(s, it, "plan ready"), "cancelled")}, true
	}
	const skip, done = "\x00skip", "\x00done"
	answers := map[string][]string{}
	for _, q := range p.Questions {
		picked := map[string]bool{}
		for {
			it := &Item{Kind: KPerm, PermHead: "Grok has a question", PermTitle: q.Question}
			var about []string
			for _, o := range q.Options {
				if picked[o.Label] {
					continue
				}
				it.PermOpts = append(it.PermOpts, &PermOption{ID: o.Label, Name: o.Label, Kind: "allow_once"})
				if o.Description != "" {
					about = append(about, o.Label+": "+o.Description)
				}
			}
			it.Input = strings.Join(about, "\n")
			if len(picked) == 0 {
				it.PermOpts = append(it.PermOpts, &PermOption{ID: skip, Name: "Answer in a message", Kind: "reject_once"})
			} else if len(it.PermOpts) == 0 {
				break
			} else {
				it.PermTitle += " (choose more, or Done)"
				it.PermOpts = append(it.PermOpts, &PermOption{ID: done, Name: "Done", Kind: "reject_once"})
			}
			choice := app.ask(s, it, "a question")
			if choice == "" || choice == skip {
				return cancelled, true
			}
			if choice == done {
				break
			}
			picked[choice] = true
			answers[q.Question] = append(answers[q.Question], choice)
			if !q.Multi {
				break
			}
		}
	}
	return map[string]any{"outcome": "accepted", "answers": answers}, true
}
