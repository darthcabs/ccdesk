package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"
	"gioui.org/op/paint"
	"gioui.org/widget"
	_ "golang.org/x/image/webp"
)

// ---------------------------------------------------------------------------
// Accounts

type SessionInfo struct {
	ID        string
	CWD       string
	Title     string
	Updated   time.Time
	Acct      *Account
	click     widget.Clickable
	searchKey string
}

type Account struct {
	Idx    int
	Cfg    *AccountConfig
	Pal    Palette
	client *ACPClient
	env    []string // environment the connector (and Claude) runs with
	// AuthMethods are the connector's login commands (run in a terminal).
	AuthMethods []AuthMethod
	loggingIn   bool
	LoginNote   string // last login message, shown on the Accounts screen
	Status      string // "", "starting", error text
	Ready       bool

	Sessions   []*SessionInfo
	Plan       string         // e.g. "Claude Pro", from the connector's auth status
	Quota      []QuotaPool    // plan usage (5-hour and weekly limits), see quota.go
	Commands   []Command      // last known slash commands (for drafts)
	NewCfg     []ConfigOption // settings a new session starts with (newcfg.go)
	newCfgFrom *ACPClient     // the connection NewCfg was asked from
	tier       string         // Antigravity subscription ("Google AI Plus")

	newBtn widget.Clickable
	filter widget.Clickable

	grokMode sync.Mutex // one mode change at a time (grok.go)

	quotaAt       time.Time // when Quota last changed
	quotaFetching bool
}

// ---------------------------------------------------------------------------
// Conversation items

type ItemKind int

const (
	KUser ItemKind = iota
	KAgent
	KThought
	KTool
	KPlan
	KNotice
	KError
	KPerm
	KMissingDir // the session's project folder is gone (Text = path)
	KCompact    // the agent summarized the conversation to free context (Text = summary, see compact.go)
	KLimit      // a usage limit was hit (Text = readable explanation, see limits.go)
)

type Attachment struct {
	Mime string
	Data []byte
	img  image.Image
	op   paint.ImageOp
	ok   bool
	done bool
	copy widget.Clickable
	del  widget.Clickable
}

func (a *Attachment) Decode() bool {
	if a.done {
		return a.ok
	}
	a.done = true
	img, _, err := image.Decode(bytes.NewReader(a.Data))
	if err != nil {
		return false
	}
	a.img = img
	a.op = paint.NewImageOp(img)
	a.ok = true
	return true
}

type PlanEntry struct {
	Content string
	Status  string
}

type PermOption struct {
	ID   string
	Name string
	Kind string
	btn  widget.Clickable
}

type Item struct {
	Kind ItemKind
	// live timing (thoughts): when it started and when the next item replaced it
	Started, Ended time.Time
	MsgID          string
	Text           string
	Imgs           []*Attachment

	// tool calls
	ToolID   string
	Title    string
	ToolKind string
	Status   string
	Input    string
	Output   string
	Diff     string

	Plan []PlanEntry

	// permission request
	PermOpts  []*PermOption
	permCh    chan string
	PermDone  string
	PermTitle string
	PermHead  string // instead of "Permission needed"

	// UI state
	expanded   bool
	toggle     widget.Clickable
	copyBtn    widget.Clickable
	actA, actB widget.Clickable // buttons on KMissingDir
	mt         msgText
	outSel     widget.Selectable
	inSel      widget.Selectable
}

type Mode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ConfigChoice struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type ConfigOption struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Category     string         `json:"category"`
	Type         string         `json:"type"`
	CurrentValue string         `json:"currentValue"`
	Options      []ConfigChoice `json:"options"`
}

func (o *ConfigOption) currentName() string {
	for _, c := range o.Options {
		if c.Value == o.CurrentValue {
			name, _ := o.choiceText(c)
			return name
		}
	}
	return o.CurrentValue
}

// choiceText is how a choice reads in its dropdown. Claude's "Default
// (recommended)" model only says which model it is in the description
// ("Opus 5.6"), so that one is named after the model instead.
func (o *ConfigOption) choiceText(c ConfigChoice) (name, desc string) {
	if o.ID != "model" || c.Value != "default" {
		return c.Name, c.Description
	}
	model, _, _ := strings.Cut(c.Description, " · ")
	for _, m := range o.Options {
		if m.Value != c.Value && m.Name != "" && strings.HasPrefix(model, m.Name) {
			return model + " (recommended)", "Default: always the recommended model, even when that changes"
		}
	}
	return c.Name, c.Description // doesn't name a model
}

type Command struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type Session struct {
	Acct      *Account
	ID        string
	CWD       string
	Title     string
	Items     []*Item
	byTool    map[string]*Item
	Loading   bool
	Loaded    bool
	Busy      bool
	BusySince time.Time
	// inFlight counts prompts awaiting a result. Messages sent mid-turn are folded
	// into the running turn, so Claude is busy until the last one returns.
	inFlight    int
	Used        int    // context tokens in use (from usage_update)
	pendingNote string // notice shown once the session has (re)loaded
	// Suggestion is Claude's predicted next prompt (shown greyed in the composer).
	Suggestion string
	Err        string

	Modes    []Mode
	ModeID   string
	grokPerm string // Grok's permission mode, "" = ask (ModeID may be plan)
	Commands []Command
	Config   []ConfigOption
	// values chosen on a draft, applied right after the session is created
	pendingCfg map[string]string

	list widget.List
	// stick to bottom while streaming
	follow bool
}

func newSession(a *Account, id, cwd, title string) *Session {
	s := &Session{Acct: a, ID: id, CWD: cwd, Title: title, byTool: map[string]*Item{}, follow: true}
	s.list.Axis = layout.Vertical
	s.list.ScrollToEnd = true
	return s
}

func (s *Session) last() *Item {
	if len(s.Items) == 0 {
		return nil
	}
	return s.Items[len(s.Items)-1]
}

func (s *Session) add(it *Item) *Item {
	if l := s.last(); l != nil && l.Kind == KThought && !l.Started.IsZero() && l.Ended.IsZero() {
		l.Ended = time.Now()
	}
	if it.Kind == KThought && s.Busy {
		it.Started = time.Now()
	}
	s.Items = append(s.Items, it)
	return it
}

// ---------------------------------------------------------------------------
// ACP session/update handling

type contentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
	URI      string `json:"uri"`
	Name     string `json:"name"`
	Resource *struct {
		URI  string `json:"uri"`
		Text string `json:"text"`
	} `json:"resource"`
}

type toolContent struct {
	Type    string        `json:"type"`
	Content *contentBlock `json:"content"`
	Path    string        `json:"path"`
	OldText *string       `json:"oldText"`
	NewText string        `json:"newText"`
}

type sessionUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content"`
	MessageID     string          `json:"messageId"`

	ToolCallID string          `json:"toolCallId"`
	Title      *string         `json:"title"`
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	RawInput   json.RawMessage `json:"rawInput"`
	RawOutput  json.RawMessage `json:"rawOutput"`

	Entries []struct {
		Content string `json:"content"`
		Status  string `json:"status"`
	} `json:"entries"`

	Meta              json.RawMessage `json:"_meta"`
	Used              int             `json:"used"`
	AvailableCommands []Command       `json:"availableCommands"`
	CurrentModeID     string          `json:"currentModeId"`
	ConfigOptions     []ConfigOption  `json:"configOptions"`

	CompactionID string          `json:"compactionId"`
	Summary      json.RawMessage `json:"summary"` // []contentBlock
	Error        json.RawMessage `json:"error"`   // a string, for a failed compaction
}

func (s *Session) applyUpdate(u *sessionUpdate) {
	if s.isGrok() {
		tidyGrok(u)
	}
	switch u.SessionUpdate {
	case "user_message_chunk", "agent_message_chunk", "agent_thought_chunk":
		kind := KUser
		switch u.SessionUpdate {
		case "agent_message_chunk":
			kind = KAgent
		case "agent_thought_chunk":
			kind = KThought
		}
		if kind == KUser && s.Busy {
			// we already showed the prompt locally
			return
		}
		var cb contentBlock
		json.Unmarshal(u.Content, &cb)
		it := s.last()
		if it == nil || it.Kind != kind || (u.MessageID != "" && it.MsgID != "" && it.MsgID != u.MessageID) {
			it = s.add(&Item{Kind: kind, MsgID: u.MessageID})
		}
		switch cb.Type {
		case "text":
			if kind == KUser && s.isGrok() {
				cb.Text = grokInterjectRe.ReplaceAllString(cb.Text, "$1")
			}
			it.Text += cb.Text
		case "image":
			if data, err := base64.StdEncoding.DecodeString(cb.Data); err == nil {
				it.Imgs = append(it.Imgs, &Attachment{Mime: cb.MimeType, Data: data})
			}
		case "resource_link":
			it.Text += fmt.Sprintf("\n[%s]", firstNonEmpty(cb.Name, cb.URI))
		case "resource":
			if cb.Resource != nil {
				it.Text += fmt.Sprintf("\n[%s]", cb.Resource.URI)
			}
		}
	case "compaction_update":
		s.applyCompaction(u)
	case "tool_call", "tool_call_update":
		it := s.byTool[u.ToolCallID]
		if it == nil {
			it = s.add(&Item{Kind: KTool, ToolID: u.ToolCallID})
			s.byTool[u.ToolCallID] = it
		}
		if u.Title != nil {
			it.Title = *u.Title
		}
		if u.Kind != "" {
			it.ToolKind = u.Kind
		}
		if u.Status != "" {
			it.Status = u.Status
		}
		if len(u.RawInput) > 0 && string(u.RawInput) != "null" {
			it.Input = formatToolInput(u.RawInput)
		}
		if len(u.RawOutput) > 0 && string(u.RawOutput) != "null" {
			if out := formatRaw(u.RawOutput); out != "" {
				it.Output = out
			}
		}
		if len(u.Content) > 0 && string(u.Content) != "null" {
			var tcs []toolContent
			if json.Unmarshal(u.Content, &tcs) == nil {
				var txt []string
				for _, tc := range tcs {
					switch tc.Type {
					case "diff":
						old := ""
						if tc.OldText != nil {
							old = *tc.OldText
						}
						it.Diff = shortenHome(tc.Path) + "\n" + lineDiff(old, tc.NewText)
					case "content":
						if tc.Content != nil && tc.Content.Type == "text" {
							txt = append(txt, tc.Content.Text)
						}
					}
				}
				// Content that arrives with the tool input is its description;
				// later content is output (fenced as ```console in the connector's air mode).
				if len(txt) > 0 {
					joined := strings.Join(txt, "\n")
					hasInput := len(u.RawInput) > 0 && string(u.RawInput) != "null"
					if u.SessionUpdate == "tool_call" || hasInput {
						if it.Input == "" {
							it.Input = joined
						}
					} else if len(u.RawOutput) == 0 || string(u.RawOutput) == "null" {
						it.Output = stripFence(joined)
					}
				}
			}
		}
		// codex-acp streams command output here instead
		var meta struct {
			Output *struct {
				Data string `json:"data"`
			} `json:"terminal_output_delta"`
		}
		if len(u.Meta) > 0 && json.Unmarshal(u.Meta, &meta) == nil && meta.Output != nil {
			it.Output += meta.Output.Data
		}
	case "usage_update":
		if u.Used > 0 {
			s.Used = u.Used
		}
	case "session_info_update":
		var meta struct {
			PromptSuggestions *struct {
				Suggestions []struct {
					Text string `json:"text"`
				} `json:"suggestions"`
			} `json:"promptSuggestions"`
		}
		if len(u.Meta) > 0 && json.Unmarshal(u.Meta, &meta) == nil && meta.PromptSuggestions != nil {
			s.Suggestion = ""
			if len(meta.PromptSuggestions.Suggestions) > 0 {
				s.Suggestion = strings.TrimSpace(meta.PromptSuggestions.Suggestions[0].Text)
			}
		}
		if u.Title != nil && strings.TrimSpace(*u.Title) != "" {
			s.Title = strings.TrimSpace(*u.Title)
		}
	case "plan":
		it := s.last()
		if it == nil || it.Kind != KPlan {
			it = s.add(&Item{Kind: KPlan})
		}
		it.Plan = it.Plan[:0]
		for _, e := range u.Entries {
			it.Plan = append(it.Plan, PlanEntry{Content: e.Content, Status: e.Status})
		}
	case "available_commands_update":
		s.Commands = u.AvailableCommands
		s.Acct.Commands = u.AvailableCommands
	case "config_option_update":
		if len(u.ConfigOptions) > 0 {
			s.setOptions(u.ConfigOptions)
		}
	case "current_mode_update":
		if s.isGrok() && u.CurrentModeID != grokPlan {
			u.CurrentModeID = firstNonEmpty(s.grokPerm, grokDefault)
		}
		s.showMode(u.CurrentModeID)
	}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func formatRaw(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	// Codex and Antigravity: {"output": "...", "exit_code": 0}, or just the code
	var res map[string]json.RawMessage
	if json.Unmarshal(raw, &res) == nil && res["exit_code"] != nil {
		_, hasOut := res["output"]
		if len(res) == 1 || len(res) == 2 && hasOut && json.Unmarshal(res["output"], &s) == nil {
			return s
		}
	}
	// Arrays of content blocks ({type:text,text:...})
	var blocks []contentBlock
	if json.Unmarshal(raw, &blocks) == nil && len(blocks) > 0 && blocks[0].Type != "" {
		var parts []string
		for _, b := range blocks {
			if b.Type == "text" {
				parts = append(parts, b.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	var v any
	if json.Unmarshal(raw, &v) == nil {
		b, _ := json.MarshalIndent(v, "", "  ")
		return string(b)
	}
	return string(raw)
}

// lineDiff produces a compact +/- diff (LCS on lines, capped for size).
func lineDiff(a, b string) string {
	al := strings.Split(a, "\n")
	bl := strings.Split(b, "\n")
	if a == "" {
		al = nil
	}
	if len(al)*len(bl) > 4_000_000 {
		var sb strings.Builder
		for _, l := range al {
			sb.WriteString("- ")
			sb.WriteString(l)
			sb.WriteString("\n")
		}
		for _, l := range bl {
			sb.WriteString("+ ")
			sb.WriteString(l)
			sb.WriteString("\n")
		}
		return sb.String()
	}
	n, m := len(al), len(bl)
	stride := m + 1
	flat := make([]int32, (n+1)*stride)
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = flat[i*stride : (i+1)*stride]
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if al[i] == bl[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	type ln struct {
		op byte
		s  string
	}
	var out []ln
	i, j := 0, 0
	for i < n && j < m {
		if al[i] == bl[j] {
			out = append(out, ln{' ', al[i]})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			out = append(out, ln{'-', al[i]})
			i++
		} else {
			out = append(out, ln{'+', bl[j]})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, ln{'-', al[i]})
	}
	for ; j < m; j++ {
		out = append(out, ln{'+', bl[j]})
	}
	// keep 2 lines of context around changes
	keep := make([]bool, len(out))
	for k, l := range out {
		if l.op != ' ' {
			for d := -2; d <= 2; d++ {
				if k+d >= 0 && k+d < len(out) {
					keep[k+d] = true
				}
			}
		}
	}
	var sb strings.Builder
	gap := false
	for k, l := range out {
		if !keep[k] {
			gap = true
			continue
		}
		if gap && sb.Len() > 0 {
			sb.WriteString("  …\n")
		}
		gap = false
		sb.WriteByte(l.op)
		sb.WriteByte(' ')
		sb.WriteString(l.s)
		sb.WriteByte('\n')
	}
	return strings.TrimRight(sb.String(), "\n")
}

// ---------------------------------------------------------------------------
// App state shared between the UI and connector goroutines (guarded by mu).

type App struct {
	mu         sync.Mutex
	cfg        Config
	accounts   []*Account
	sessions   map[string]*Session // open sessions keyed by skey (account pointer + id)
	view                           // what the focused pane shows (panes.go)
	others     []*view             // what the other panes show
	invalidate func()
	focused    bool
	toast      string
	toastUntil time.Time
}

// skey keys open sessions by account identity (indexes change when accounts are edited).
func skey(a *Account, id string) string { return fmt.Sprintf("%p/%s", a, id) }

func (app *App) notifyUser(title, body string) {
	if app.focused {
		return
	}
	go desktopNotify(title, body)
}

func (app *App) setToast(s string) {
	app.toast = s
	app.toastUntil = time.Now().Add(2 * time.Second)
	go func() {
		time.Sleep(2100 * time.Millisecond)
		app.invalidate()
	}()
}

func (app *App) startAccount(a *Account) {
	app.mu.Lock()
	a.Status = "starting"
	a.Ready = false
	a.NewCfg = nil // read again: a new login or agent version may offer other models
	a.tier = ""
	app.mu.Unlock()
	app.invalidate()

	env := os.Environ()
	filtered := env[:0]
	for _, e := range env {
		if !strings.HasPrefix(e, "CLAUDE_CONFIG_DIR=") && !strings.HasPrefix(e, "CLAUDECODE=") && !strings.HasPrefix(e, "CLAUDE_CODE_ENTRYPOINT=") {
			filtered = append(filtered, e)
		}
	}
	env = filtered
	if a.Cfg.isCodex() {
		// the account decides the folder, not the environment ccdesk was started from
		env = slices.DeleteFunc(env, func(e string) bool {
			return strings.HasPrefix(e, "CODEX_HOME=") || strings.HasPrefix(e, "CODEX_PATH=")
		})
		if bin, err := codexBinary(); err == nil {
			env = append(env, "CODEX_PATH="+bin)
		}
	}
	if a.Cfg.isGrok() {
		env = slices.DeleteFunc(env, func(e string) bool { return strings.HasPrefix(e, "GROK_HOME=") })
	}
	if v, _ := a.Cfg.homeVar(); v != "" && a.Cfg.ConfigDir != "" {
		env = append(env, v+"="+expandHome(a.Cfg.ConfigDir))
	}
	// Without this, Claude's thinking text isn't sent at all (only the fact that it's thinking).
	if app.cfg.thinkingOn() && os.Getenv("CLAUDE_CODE_THINKING_DISPLAY") == "" {
		env = append(env, "CLAUDE_CODE_THINKING_DISPLAY=summarized")
	}
	logDir := cacheDir()
	os.MkdirAll(logDir, 0o755)
	app.mu.Lock()
	a.env = env
	app.mu.Unlock()
	bin, args, err := app.connectorCommand(a)
	var c *ACPClient
	if err == nil {
		logName := firstNonEmpty(slug(a.Cfg.Name), "account") + ".log"
		c, err = StartACP(bin, args, env, filepath.Join(logDir, logName))
	}
	if err != nil {
		app.mu.Lock()
		a.Status = "connector failed: " + err.Error()
		app.mu.Unlock()
		app.invalidate()
		return
	}
	c.OnNotify = func(method string, params json.RawMessage) { app.onNotify(a, method, params) }
	c.OnRequest = func(method string, params json.RawMessage) (any, *rpcError) { return app.onRequest(a, method, params) }
	app.mu.Lock()
	a.client = c
	app.mu.Unlock()
	var initRes struct {
		AuthMethods []AuthMethod `json:"authMethods"`
	}
	caps := map[string]any{
		"fs":       map[string]any{"readTextFile": false, "writeTextFile": false},
		"terminal": false,
		// report compactions as such, not as a tool call and a user message
		"session": map[string]any{"compaction": map[string]any{}},
	}
	if a.Cfg.agent() == agentClaude {
		// The connector only forwards prompt suggestions to clients using its
		// JetBrains "air" extension. Side effect: command output arrives fenced.
		// terminal-auth: the connector returns the exact login commands, which
		// ccdesk runs in a terminal for /login.
		caps["_meta"] = map[string]any{
			"jetbrains":     map[string]any{"air": map[string]any{"version": 1, "capabilities": []string{}}},
			"terminal-auth": true,
		}
	}
	err = c.Call("initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": caps,
		"clientInfo":         map[string]any{"name": "ccdesk", "version": firstNonEmpty(version, "dev")},
	}, &initRes)
	app.mu.Lock()
	if err != nil {
		a.Status = "initialize failed: " + err.Error()
	} else {
		a.Status = ""
		a.Ready = true
		a.AuthMethods = initRes.AuthMethods
		if a.Cfg.agent() != agentClaude { // these report the plan with a new session
			app.askNewCfg(a)
		}
	}
	app.mu.Unlock()
	app.invalidate()
	if err == nil {
		app.fetchQuota(a, 0)
		app.refreshSessions(a)
	}
}

func (app *App) refreshSessions(a *Account) {
	app.mu.Lock()
	c := a.client
	app.mu.Unlock()
	if c == nil {
		return
	}
	var all []*SessionInfo
	cursor := ""
	for range 50 {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var res struct {
			Sessions []struct {
				SessionID string `json:"sessionId"`
				CWD       string `json:"cwd"`
				Title     string `json:"title"`
				UpdatedAt string `json:"updatedAt"`
			} `json:"sessions"`
			NextCursor string `json:"nextCursor"`
		}
		if err := c.Call("session/list", params, &res); err != nil {
			app.mu.Lock()
			if a.client == c {
				if authRequired(err) {
					a.Status, a.Plan = signedOutStatus, "Not logged in"
				} else {
					a.Status = "listing failed: " + err.Error()
				}
			}
			app.mu.Unlock()
			break
		}
		for _, s := range res.Sessions {
			t, _ := time.Parse(time.RFC3339Nano, s.UpdatedAt)
			title := strings.TrimSpace(s.Title)
			if title == "" {
				title = "(untitled)"
			}
			all = append(all, &SessionInfo{ID: s.SessionID, CWD: s.CWD, Title: title, Updated: t, Acct: a,
				searchKey: strings.ToLower(title + " " + s.CWD)})
		}
		cursor = res.NextCursor
		if cursor == "" {
			break
		}
	}
	if a.Cfg.isAgy() || a.Cfg.isGrok() {
		all = applyAgyState(a, all)
	}
	app.mu.Lock()
	// keep click state for existing rows
	old := map[string]*SessionInfo{}
	for _, s := range a.Sessions {
		old[s.ID] = s
	}
	for i, s := range all {
		if o := old[s.ID]; o != nil {
			o.Title, o.CWD, o.Updated, o.searchKey = s.Title, s.CWD, s.Updated, s.searchKey
			all[i] = o
		}
	}
	a.Sessions = all
	if want := os.Getenv("CCDESK_OPEN"); want != "" && app.active == nil {
		for _, si := range all {
			if strings.Contains(si.Title, want) {
				app.openSession(si)
				break
			}
		}
	}
	app.mu.Unlock()
	app.invalidate()
}

func (app *App) findSession(a *Account, id string) *Session {
	return app.sessions[skey(a, id)]
}

func (app *App) onNotify(a *Account, method string, params json.RawMessage) {
	if method == "quota/status_update" {
		app.onQuotaUpdate(a, params)
		return
	}
	if method == "_auth/status_update" {
		var p struct {
			AuthStatus struct {
				Label string `json:"label"`
			} `json:"authStatus"`
		}
		if json.Unmarshal(params, &p) == nil && p.AuthStatus.Label != "" {
			app.mu.Lock()
			a.Plan = p.AuthStatus.Label
			app.mu.Unlock()
			app.invalidate()
		}
		return
	}
	if method != "session/update" {
		return
	}
	var p struct {
		SessionID string        `json:"sessionId"`
		Update    sessionUpdate `json:"update"`
		Meta      struct {
			TotalTokens int `json:"totalTokens"` // Grok
		} `json:"_meta"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	app.mu.Lock()
	if s := app.findSession(a, p.SessionID); s != nil {
		s.applyUpdate(&p.Update)
		if p.Meta.TotalTokens > 0 {
			s.Used = p.Meta.TotalTokens
		}
	}
	app.mu.Unlock()
	app.invalidate()
}

func (app *App) onRequest(a *Account, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "session/request_permission":
		var p struct {
			SessionID string `json:"sessionId"`
			ToolCall  struct {
				ToolCallID string          `json:"toolCallId"`
				Title      string          `json:"title"`
				RawInput   json.RawMessage `json:"rawInput"`
				Content    json.RawMessage `json:"content"`
			} `json:"toolCall"`
			Options []struct {
				OptionID string `json:"optionId"`
				Name     string `json:"name"`
				Kind     string `json:"kind"`
			} `json:"options"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &rpcError{Code: -32602, Message: err.Error()}
		}
		app.mu.Lock()
		s := app.findSession(a, p.SessionID)
		if s == nil {
			app.mu.Unlock()
			return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
		}
		app.mu.Unlock()
		title := p.ToolCall.Title
		if a.Cfg.isGrok() {
			title, p.ToolCall.RawInput = grokTitle(title), grokInput(p.ToolCall.RawInput)
		}
		app.mu.Lock()
		if t := s.byTool[p.ToolCall.ToolCallID]; t != nil && title == "" {
			title = t.Title
		}
		it := &Item{Kind: KPerm, PermTitle: title}
		if len(p.ToolCall.RawInput) > 0 && string(p.ToolCall.RawInput) != "null" {
			it.Input, it.Diff = permText(title, p.ToolCall.RawInput, p.ToolCall.Content)
		}
		for _, o := range p.Options {
			it.PermOpts = append(it.PermOpts, &PermOption{ID: o.OptionID, Name: o.Name, Kind: o.Kind})
		}
		app.mu.Unlock()
		choice := app.ask(s, it, "permission needed")
		if choice == "" {
			return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
		}
		return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": choice}}, nil
	}
	if res, ok := app.onGrokRequest(a, method, params); ok {
		return res, nil
	}
	return nil, &rpcError{Code: -32601, Message: "method not supported by ccdesk: " + method}
}

// ask shows a card with buttons and waits for the answer: the chosen option's
// ID, or "" if the turn ended first.
func (app *App) ask(s *Session, it *Item, what string) string {
	it.permCh = make(chan string, 1)
	app.mu.Lock()
	s.add(it)
	s.follow = true
	app.mu.Unlock()
	app.notifyUser(app.who(s.Acct)+": "+what, it.PermTitle)
	app.invalidate()
	return <-it.permCh
}

// openSession shows an existing session in the focused pane.
func (app *App) openSession(info *SessionInfo) {
	app.active = app.loadSession(info)
}

// loadSession returns an existing session, loading (replaying) it if it isn't open.
func (app *App) loadSession(info *SessionInfo) *Session {
	a := info.Acct
	k := skey(a, info.ID)
	if s := app.sessions[k]; s != nil {
		return s
	}
	s := newSession(a, info.ID, info.CWD, info.Title)
	app.sessions[k] = s
	// Claude Code refuses to open a session whose folder no longer exists.
	if st, err := os.Stat(info.CWD); err != nil || !st.IsDir() {
		s.add(&Item{Kind: KMissingDir, Text: info.CWD})
		return s
	}
	c := a.client
	if c == nil {
		s.add(&Item{Kind: KError, Text: "Not connected to " + app.who(a) + "."})
		return s
	}
	s.Loading = true
	go func() {
		var res struct {
			Modes *struct {
				CurrentModeID  string `json:"currentModeId"`
				AvailableModes []Mode `json:"availableModes"`
			} `json:"modes"`
			ConfigOptions []ConfigOption `json:"configOptions"`
		}
		err := c.Call("session/load", map[string]any{"sessionId": info.ID, "cwd": info.CWD, "mcpServers": []any{}, "_meta": app.sessionMeta(a)}, &res)
		if err == nil {
			app.fetchQuota(a, 30*time.Second) // usage can only be read once a session runs
		}
		app.mu.Lock()
		s.Loading = false
		if err != nil {
			s.Err = err.Error()
			s.add(&Item{Kind: KError, Text: "Could not open session: " + err.Error()})
		} else {
			s.Loaded = true
			if res.Modes != nil {
				s.Modes = res.Modes.AvailableModes
				if s.ModeID == "" {
					s.ModeID = res.Modes.CurrentModeID
				}
			}
			if len(res.ConfigOptions) > 0 {
				s.setOptions(res.ConfigOptions)
			}
		}
		if s.pendingNote != "" {
			s.add(&Item{Kind: KNotice, Text: s.pendingNote})
			s.pendingNote = ""
		}
		s.list.Position.BeforeEnd = false
		if os.Getenv("CCDESK_DEBUG") != "" {
			for i, it := range s.Items {
				fmt.Fprintf(os.Stderr, "item %d kind=%d text=%q imgs=%d\n", i, it.Kind, firstN(it.Text, 60), len(it.Imgs))
			}
			fmt.Fprintf(os.Stderr, "loaded %d items err=%v\n", len(s.Items), err)
		}
		app.mu.Unlock()
		if err == nil && a.Cfg.isAgy() { // agy forgets a session's settings when it's closed
			app.applyDefaults(s, nil)
		}
		if err == nil && a.Cfg.isGrok() { // Grok remembers the others, not the mode
			app.mu.Lock()
			mode := a.Cfg.Defaults["mode"]
			ask := s.ModeID == grokDefault
			app.mu.Unlock()
			if mode != "" && mode != grokDefault && ask {
				app.setConfigSync(s, "mode", mode)
			}
		}
		app.invalidate()
	}()
	return s
}

// sendPrompt sends a prompt. For a draft session (ID==""), a new session is created first.
func (app *App) sendPrompt(s *Session, text string, imgs []*Attachment) {
	var blocks []map[string]any
	for _, im := range imgs {
		blocks = append(blocks, map[string]any{"type": "image", "mimeType": im.Mime, "data": base64.StdEncoding.EncodeToString(im.Data)})
	}
	if strings.TrimSpace(text) != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": text})
	}
	if len(blocks) == 0 {
		return
	}
	s.add(&Item{Kind: KUser, Text: text, Imgs: imgs})
	s.Suggestion = ""
	s.follow = true
	if s.Acct.Cfg.isCodex() && s.Busy && s.ID != "" && !strings.HasPrefix(strings.TrimSpace(text), "/") {
		go app.steer(s, blocks)
		return
	}
	if s.isGrok() && s.Busy && s.ID != "" && !strings.HasPrefix(strings.TrimSpace(text), "/") {
		go app.interject(s, text, blocks)
		return
	}
	app.startPrompt(s, blocks)
}

// startPrompt sends the prompt and follows its turn to the end (app lock held).
func (app *App) startPrompt(s *Session, blocks []map[string]any) {
	s.inFlight++
	if !s.Busy {
		s.Busy = true
		s.BusySince = time.Now()
		go app.tickWhileBusy(s)
	}
	a := s.Acct
	c := a.client
	if c == nil {
		s.inFlight--
		if s.inFlight == 0 {
			s.Busy = false
		}
		s.add(&Item{Kind: KError, Text: "Not connected to " + app.who(a) + "."})
		return
	}
	go func() {
		if s.ID == "" {
			var res struct {
				SessionID string `json:"sessionId"`
				Modes     *struct {
					CurrentModeID  string `json:"currentModeId"`
					AvailableModes []Mode `json:"availableModes"`
				} `json:"modes"`
				ConfigOptions []ConfigOption `json:"configOptions"`
			}
			err := c.Call("session/new", map[string]any{"cwd": s.CWD, "mcpServers": []any{}, "_meta": app.sessionMeta(a)}, &res)
			if err == nil {
				app.fetchQuota(a, 30*time.Second)
			}
			app.mu.Lock()
			if err != nil {
				s.Busy = false
				s.inFlight = 0
				if authRequired(err) {
					s.add(&Item{Kind: KError, Text: app.who(a) + " is " + signedOutStatus + ", then send your message again."})
				} else {
					s.add(&Item{Kind: KError, Text: "Could not start session: " + err.Error()})
				}
				app.mu.Unlock()
				app.invalidate()
				return
			}
			s.ID = res.SessionID
			s.Loaded = true
			if res.Modes != nil {
				s.Modes = res.Modes.AvailableModes
				s.ModeID = res.Modes.CurrentModeID
			}
			if a.Cfg.isGrok() {
				s.ModeID = "" // it starts in Default; a choice on the draft comes next
			}
			if len(res.ConfigOptions) > 0 {
				s.setOptions(res.ConfigOptions)
				a.NewCfg = cloneConfig(s.Config)
			}
			app.sessions[skey(a, s.ID)] = s
			pending := s.pendingCfg
			s.pendingCfg = nil
			app.mu.Unlock()
			app.applyDefaults(s, pending) // before the first prompt
		}
		var res struct {
			StopReason string `json:"stopReason"`
		}
		err := c.Call("session/prompt", map[string]any{"sessionId": s.ID, "prompt": blocks}, &res)
		app.mu.Lock()
		s.inFlight--
		if s.inFlight > 0 { // a later message took over this turn; it reports the end
			if err != nil {
				s.add(errorItem(err))
			}
			app.mu.Unlock()
			app.invalidate()
			return
		}
		s.Busy = false
		if l := s.last(); l != nil && l.Kind == KThought && !l.Started.IsZero() && l.Ended.IsZero() {
			l.Ended = time.Now()
		}
		// cancel any unanswered permission prompts
		for _, it := range s.Items {
			if it.Kind == KPerm && it.PermDone == "" && it.permCh != nil {
				it.PermDone = "cancelled"
				select {
				case it.permCh <- "":
				default:
				}
			}
		}
		if err != nil {
			s.add(errorItem(err))
		} else if res.StopReason != "" && res.StopReason != "end_turn" {
			s.add(&Item{Kind: KNotice, Text: "Stopped: " + strings.ReplaceAll(res.StopReason, "_", " ")})
		}
		title := s.Title
		app.mu.Unlock()
		app.notifyUser(app.who(a)+" finished", title)
		// Each turn uses some of the limits, and only now is the session's Claude
		// process free to answer the usage lookup (it can't while it works).
		app.fetchQuota(a, 0)
		app.invalidate()
		app.refreshSessions(a)
		// pick up the generated title for new sessions
		app.mu.Lock()
		for _, si := range a.Sessions {
			if si.ID == s.ID && si.Title != "(untitled)" {
				s.Title = si.Title
			}
		}
		app.mu.Unlock()
		app.invalidate()
	}()
}

func (app *App) cancel(s *Session) {
	c := s.Acct.client
	if s.ID == "" || !s.Busy || c == nil {
		return
	}
	go c.Notify("session/cancel", map[string]any{"sessionId": s.ID})
}

// setConfig changes a session option (model, mode, ...). For drafts it is remembered
// and applied when the session is created.
func (app *App) setConfig(s *Session, id, value string) {
	for i := range s.Config {
		if s.Config[i].ID == id {
			s.Config[i].CurrentValue = value
		}
	}
	if id == "mode" {
		s.ModeID = value
	}
	if s.ID == "" {
		if s.pendingCfg == nil {
			s.pendingCfg = map[string]string{}
		}
		s.pendingCfg[id] = value
		return
	}
	go app.setConfigSync(s, id, value)
}

func (app *App) setConfigSync(s *Session, id, value string) {
	app.mu.Lock()
	c := s.Acct.client
	app.mu.Unlock()
	if c == nil {
		return
	}
	var res struct {
		ConfigOptions []ConfigOption `json:"configOptions"`
	}
	var err error
	if id == "mode" && s.isGrok() {
		err = app.setGrokMode(s, value)
	} else {
		err = c.Call("session/set_config_option", map[string]any{"sessionId": s.ID, "configId": id, "value": value}, &res)
	}
	app.mu.Lock()
	if err != nil {
		s.add(&Item{Kind: KError, Text: "Could not change " + id + ": " + err.Error()})
	} else if len(res.ConfigOptions) > 0 {
		s.setOptions(res.ConfigOptions)
	}
	app.mu.Unlock()
	app.invalidate()
}

func (app *App) setMode(s *Session, id string) {
	c := s.Acct.client
	if s.ID == "" || c == nil {
		return
	}
	s.ModeID = id
	go func() {
		if err := c.Call("session/set_mode", map[string]any{"sessionId": s.ID, "modeId": id}, nil); err != nil {
			app.mu.Lock()
			s.add(&Item{Kind: KError, Text: "Could not change mode: " + err.Error()})
			app.mu.Unlock()
			app.invalidate()
		}
	}()
}

// allSessions returns every listed session across accounts, newest first.
func (app *App) allSessions(filterAcct int, query string) []*SessionInfo {
	var out []*SessionInfo
	q := strings.ToLower(strings.TrimSpace(query))
	for _, a := range app.accounts {
		if filterAcct >= 0 && a.Idx != filterAcct {
			continue
		}
		for _, s := range a.Sessions {
			if q != "" && !strings.Contains(s.searchKey, q) {
				continue
			}
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out
}

func firstN(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// sessionMeta passes per-session options to the connector. Claude Code only
// generates prompt suggestions in SDK mode when this variable is set, and the
// connector doesn't forward its own environment for it, so we pass the full env.
func (app *App) sessionMeta(a *Account) map[string]any {
	if a.Cfg.agent() != agentClaude || !app.cfg.suggestionsOn() {
		return nil
	}
	env := map[string]string{}
	for _, kv := range a.env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	env["CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION"] = "true"
	return map[string]any{"claudeCode": map[string]any{"options": map[string]any{"env": env}}}
}

// stripFence removes a code fence wrapping the whole text.
func stripFence(t string) string {
	s := strings.TrimSpace(t)
	if !strings.HasPrefix(s, "```") || !strings.HasSuffix(s, "```") || len(s) < 6 {
		return t
	}
	_, body, ok := strings.Cut(s, "\n")
	if !ok {
		return t
	}
	return strings.TrimSuffix(strings.TrimSuffix(body, "```"), "\n")
}

// reopenSession forgets an open session and loads it again.
func (app *App) reopenSession(s *Session) {
	delete(app.sessions, skey(s.Acct, s.ID))
	info := &SessionInfo{ID: s.ID, CWD: s.CWD, Title: s.Title, Acct: s.Acct}
	for _, si := range s.Acct.Sessions {
		if si.ID == s.ID {
			info = si
		}
	}
	app.openSession(info)
}

// removeSession hides a session from the list (the connector archives it;
// the transcript file stays on disk).
func (app *App) removeSession(s *Session) {
	app.removeSessionByID(s.Acct, s.ID)
}

// removeSessionByID hides a session from the list (the connector archives it;
// the transcript file stays on disk). Called with the app lock held.
func (app *App) removeSessionByID(a *Account, id string) {
	if s := app.sessions[skey(a, id)]; s != nil {
		for _, v := range app.views() {
			if v.active == s {
				v.active = nil
			}
		}
	}
	delete(app.sessions, skey(a, id))
	c := a.client
	go func() {
		var err error
		if a.Cfg.isAgy() || a.Cfg.isGrok() {
			err = agyHide(a, id) // agy has no session/delete, and Grok's deletes the conversation itself
		} else if c != nil {
			err = c.Call("session/delete", map[string]any{"sessionId": id}, nil)
		} else {
			err = fmt.Errorf("not connected to %s", app.who(a))
		}
		if err != nil {
			app.mu.Lock()
			app.setToast("Could not remove the session: " + err.Error())
			app.mu.Unlock()
		}
		app.refreshSessions(a)
	}()
}

// renameSession sets a session's title (shown at once; saved by the connector).
// Called with the app lock held.
func (app *App) renameSession(info *SessionInfo, title string) {
	title = strings.TrimSpace(title)
	if title == "" || title == info.Title {
		return
	}
	old := info.Title
	info.Title = title
	info.searchKey = strings.ToLower(title + " " + info.CWD)
	if s := app.findSession(info.Acct, info.ID); s != nil {
		s.Title = title
	}
	a, id, c := info.Acct, info.ID, info.Acct.client
	go func() {
		var res struct {
			Title string `json:"title"`
		}
		var err error
		if a.Cfg.isAgy() {
			err = agyRename(a, id, title) // agy has no session/set_title
		} else if c != nil && a.Cfg.isGrok() {
			err = c.Call("_x.ai/session/rename", map[string]any{"sessionId": id, "title": title}, nil)
		} else if c != nil {
			err = c.Call("session/set_title", map[string]any{"sessionId": id, "title": title}, &res)
		} else {
			err = fmt.Errorf("not connected to %s", app.who(a))
		}
		app.mu.Lock()
		if err != nil {
			info.Title = old
			info.searchKey = strings.ToLower(old + " " + info.CWD)
			if s := app.findSession(a, id); s != nil {
				s.Title = old
			}
			app.setToast("Could not rename: " + err.Error())
		} else if res.Title != "" && res.Title != title { // the connector may tidy the title
			info.Title = res.Title
			info.searchKey = strings.ToLower(res.Title + " " + info.CWD)
			if s := app.findSession(a, id); s != nil {
				s.Title = res.Title
			}
		}
		app.mu.Unlock()
		app.invalidate()
	}()
}

// tickWhileBusy redraws every second so the status line's timer moves.
func (app *App) tickWhileBusy(s *Session) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for range t.C {
		app.mu.Lock()
		busy := s.Busy
		app.mu.Unlock()
		if !busy {
			return
		}
		app.invalidate()
	}
}
