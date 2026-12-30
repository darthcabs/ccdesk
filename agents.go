package main

// Agents: an account drives Claude Code (through claude-agent-acp), OpenAI Codex
// (through codex-acp, see codex.go), Grok Build (see grok.go) or Google
// Antigravity (through `agy acp`, the CLI's built-in ACP server). All speak ACP, so sessions, prompts, tool calls and permissions share one code
// path; this file holds what differs.
//
// Antigravity differences handled here:
//   - no quota API over ACP: usage comes from `agy usage --json` (weekly limit);
//   - no session/delete or session/set_title: "Remove from list" and "Rename"
//     are kept by ccdesk (agystate), the conversation itself stays in agy;
//   - login is `agy login` in a terminal (credentials live in the keyring, so
//     there is no config folder and only one Antigravity account).

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

const (
	agentClaude      = "claude"
	agentAntigravity = "antigravity"
	agentCodex       = "codex"
	agentGrok        = "grok"
)

// agentIDs lists the agents in the order the Accounts screen offers them.
var agentIDs = [...]string{agentClaude, agentCodex, agentGrok, agentAntigravity}

// productName is an agent's full name, for the Accounts screen.
func productName(agent string) string {
	switch agent {
	case agentCodex:
		return "ChatGPT Codex"
	case agentAntigravity:
		return "Google Antigravity"
	case agentGrok:
		return "Grok Build"
	}
	return "Claude Code"
}

// agent is the account's agent id, defaulting to Claude.
func (c AccountConfig) agent() string {
	switch t := strings.ToLower(strings.TrimSpace(c.Agent)); t {
	case agentAntigravity, agentCodex, agentGrok:
		return t
	}
	return agentClaude
}

func (c AccountConfig) isAgy() bool   { return c.agent() == agentAntigravity }
func (c AccountConfig) isCodex() bool { return c.agent() == agentCodex }
func (c AccountConfig) isGrok() bool  { return c.agent() == agentGrok }

// agentName is the agent's display name ("Claude", "Codex", "Grok", "Antigravity").
func (a *Account) agentName() string {
	switch a.Cfg.agent() {
	case agentCodex:
		return "Codex"
	case agentAntigravity:
		return "Antigravity"
	case agentGrok:
		return "Grok"
	}
	return "Claude"
}

const (
	kindPersonal   = "personal"
	kindEnterprise = "enterprise"
)

// kind is the account's type, chosen on the Accounts screen.
func (c AccountConfig) kind() string {
	switch t := strings.ToLower(strings.TrimSpace(c.Type)); t {
	case kindPersonal, kindEnterprise:
		return t
	}
	switch strings.ToLower(strings.TrimSpace(c.Name)) {
	case "work", "enterprise", "company", "business":
		return kindEnterprise
	}
	return kindPersonal
}

func kindLabel(kind string) string {
	if kind == kindEnterprise {
		return "Enterprise"
	}
	return "Personal"
}

// subName goes smaller under the agent's name: the account's type, or its own
// name when another account has the same agent and type.
func (app *App) subName(a *Account) string {
	for _, o := range app.accounts {
		if o != a && o.Cfg.agent() == a.Cfg.agent() && o.Cfg.kind() == a.Cfg.kind() {
			return strings.TrimSpace(a.Cfg.Name)
		}
	}
	return kindLabel(a.Cfg.kind())
}

// who names an account in running text: "Claude (Personal)", or just "Claude"
// when it's the only account.
func (app *App) who(a *Account) string {
	if len(app.accounts) > 1 {
		return a.agentName() + " (" + app.subName(a) + ")"
	}
	return a.agentName()
}

// cliName names the agent's own CLI, for "Open in … CLI".
func (a *Account) cliName() string {
	switch a.Cfg.agent() {
	case agentCodex:
		return "Codex CLI"
	case agentAntigravity:
		return "Antigravity CLI"
	case agentGrok:
		return "Grok CLI"
	}
	return "Claude Code CLI"
}

// agyBinary finds the Antigravity CLI: the configured path, else agy on PATH.
func (app *App) agyBinary() (string, error) {
	if app.cfg.Agy != "" {
		p := expandHome(app.cfg.Agy)
		if _, err := os.Stat(p); err != nil {
			return "", errors.New("the configured agy (" + p + ") doesn't exist")
		}
		return p, nil
	}
	p, err := exec.LookPath("agy" + exeSuffix)
	if err != nil {
		return "", errors.New("the Antigravity CLI (agy) isn't installed or not on PATH")
	}
	return p, nil
}

// connectorCommand is the program (and arguments) that serves ACP for the account.
func (app *App) connectorCommand(a *Account) (string, []string, error) {
	if a.Cfg.isAgy() {
		bin, err := app.agyBinary()
		return bin, []string{"acp"}, err
	}
	if a.Cfg.isCodex() {
		return app.codexConnector()
	}
	if a.Cfg.isGrok() {
		bin, err := app.grokBinary()
		return bin, []string{"agent", "stdio"}, err
	}
	return connectorPath(app.cfg.Connector), nil, nil
}

// cliBinary is the agent's CLI, used for "Open in … CLI".
func (app *App) cliBinary(a *Account) (string, error) {
	switch a.Cfg.agent() {
	case agentCodex:
		return codexBinary()
	case agentGrok:
		return app.grokBinary()
	case agentAntigravity:
		return app.agyBinary()
	}
	return app.claudeBinary()
}

// ---------------------------------------------------------------------------
// Quota: `agy usage --json`

type agyUsage struct {
	Status  string `json:"status"`
	Command struct {
		Data struct {
			Groups []struct {
				Name    string `json:"name"`
				Buckets []struct {
					ID                string   `json:"id"`
					Name              string   `json:"name"`
					Window            string   `json:"window"`
					RemainingFraction *float64 `json:"remaining_fraction"`
					ResetTime         string   `json:"reset_time"`
				} `json:"buckets"`
			} `json:"groups"`
		} `json:"data"`
	} `json:"command"`
}

// agyPools converts `agy usage --json` output into quota pools: one pool per
// model group, one meter per limit bucket.
func agyPools(out []byte) ([]QuotaPool, error) {
	var u agyUsage
	if err := json.Unmarshal(out, &u); err != nil {
		return nil, err
	}
	if u.Status != "" && u.Status != "SUCCESS" {
		return nil, errors.New("agy usage: " + u.Status)
	}
	var pools []QuotaPool
	for _, g := range u.Command.Data.Groups {
		p := QuotaPool{PoolID: "plan", Label: g.Name, State: "available"}
		for _, b := range g.Buckets {
			if b.RemainingFraction == nil {
				continue
			}
			used := (1 - *b.RemainingFraction) * 100
			used = max(0, min(100, used))
			label := b.Name
			switch b.Window {
			case "weekly":
				label = "Weekly limit"
			case "daily":
				label = "Daily limit"
			}
			status := "ok"
			if *b.RemainingFraction <= 0 {
				status = "exceeded"
				p.State = "exhausted"
			}
			p.Meters = append(p.Meters, QuotaMeter{MeterID: b.ID, Label: label, UsedPercent: &used, ResetsAt: b.ResetTime, Status: status})
		}
		if len(p.Meters) > 0 {
			pools = append(pools, p)
		}
	}
	return pools, nil
}

// fetchAgyQuota runs `agy usage --json` for the ring (on its own goroutine,
// called with the app lock held, like fetchQuotaLocked). A failure that looks
// like a missing login marks the account signed out.
func (app *App) fetchAgyQuota(a *Account) {
	bin, err := app.agyBinary()
	if err != nil {
		return
	}
	a.quotaFetching = true
	c := a.client
	env := a.env
	go func() {
		cmd := exec.Command(bin, "usage", "--json")
		cmd.Env = env
		noConsole(cmd)
		out, err := cmd.Output()
		var pools []QuotaPool
		if err == nil {
			pools, err = agyPools(out)
		}
		quotaDebug(a, "agy usage -> %s, err=%v", meterSummary(pools), err)
		app.mu.Lock()
		a.quotaFetching = false
		if a.client == c {
			if err == nil {
				a.setQuota(pools)
				a.Plan = firstNonEmpty(a.tier, "Google Antigravity")
			} else if looksLoggedOut(string(out) + errOutput(err)) {
				a.Plan = "Not logged in"
			}
		}
		app.mu.Unlock()
		app.invalidate()
	}()
}

// agyTier is the subscription, which agy reports in session/new's _meta.
type agyTier struct {
	Antigravity struct {
		Tier struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"tier"`
	} `json:"antigravity"`
}

// plan names the subscription. For personal accounts agy's tier name describes
// the quota ("Antigravity Starter Quota" for both Free and Google AI Plus), so
// the id decides; other tiers (Workspace, Cloud) keep agy's name.
func (t agyTier) plan() string {
	id := t.Antigravity.Tier.ID
	switch {
	case id == "free-tier":
		return "Free"
	case strings.HasPrefix(id, "g1-plus"):
		return "Google AI Plus"
	case strings.HasPrefix(id, "g1-pro"):
		return "Google AI Pro"
	case strings.HasPrefix(id, "g1-ultra"):
		return "Google AI Ultra"
	}
	return t.Antigravity.Tier.Name
}

// errOutput is a failed command's error and what it wrote to stderr, where agy
// says that it isn't signed in.
func errOutput(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return err.Error() + "\n" + string(ee.Stderr)
	}
	return err.Error()
}

func looksLoggedOut(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "not logged in") || strings.Contains(s, "sign in") ||
		strings.Contains(s, "login") || strings.Contains(s, "unauthenticated")
}

// ---------------------------------------------------------------------------
// agystate: sessions removed from the list and renamed titles, which agy's
// ACP server can't store. Grok accounts use it for removed sessions. Kept per
// account in the config folder.

type agyState struct {
	Hidden []string          `json:"hidden,omitempty"`
	Titles map[string]string `json:"titles,omitempty"`
}

var agyStateMu sync.Mutex

func agyStatePath(a *Account) string {
	return filepath.Join(configDir(), a.Cfg.agent()+"-"+firstNonEmpty(slug(a.Cfg.Name), "account")+".json")
}

func loadAgyState(a *Account) agyState {
	agyStateMu.Lock()
	defer agyStateMu.Unlock()
	var st agyState
	if b, err := os.ReadFile(agyStatePath(a)); err == nil {
		json.Unmarshal(b, &st)
	}
	return st
}

// updateAgyState changes the account's state file under a lock.
func updateAgyState(a *Account, f func(*agyState)) error {
	agyStateMu.Lock()
	defer agyStateMu.Unlock()
	var st agyState
	p := agyStatePath(a)
	if b, err := os.ReadFile(p); err == nil {
		json.Unmarshal(b, &st)
	}
	f(&st)
	b, _ := json.MarshalIndent(st, "", "  ")
	os.MkdirAll(filepath.Dir(p), 0o755)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// applyAgyState drops hidden sessions and applies renamed titles to a fresh list.
func applyAgyState(a *Account, list []*SessionInfo) []*SessionInfo {
	st := loadAgyState(a)
	if len(st.Hidden) == 0 && len(st.Titles) == 0 {
		return list
	}
	hidden := map[string]bool{}
	for _, id := range st.Hidden {
		hidden[id] = true
	}
	out := list[:0]
	for _, s := range list {
		if hidden[s.ID] {
			continue
		}
		if t := st.Titles[s.ID]; t != "" {
			s.Title = t
			s.searchKey = strings.ToLower(t + " " + s.CWD)
		}
		out = append(out, s)
	}
	return out
}

// agyHide removes a session from the list for good (the conversation stays in agy).
func agyHide(a *Account, id string) error {
	return updateAgyState(a, func(st *agyState) {
		for _, h := range st.Hidden {
			if h == id {
				return
			}
		}
		st.Hidden = append(st.Hidden, id)
	})
}

// agyRename keeps a session title chosen in ccdesk.
func agyRename(a *Account, id, title string) error {
	return updateAgyState(a, func(st *agyState) {
		if st.Titles == nil {
			st.Titles = map[string]string{}
		}
		st.Titles[id] = title
	})
}
