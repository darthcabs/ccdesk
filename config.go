package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
)

type AccountConfig struct {
	Name string `toml:"name"`
	// Agent is which agent the account drives: "" or "claude" (Claude Code via
	// claude-agent-acp), "codex" (OpenAI Codex via codex-acp) or "antigravity"
	// (Google Antigravity's `agy acp`).
	Agent string `toml:"agent,omitempty"`
	// Type is "personal" or "enterprise", shown under the agent's name. Empty
	// (accounts from before it existed) = guessed from the name, see kind.
	Type string `toml:"type,omitempty"`
	// ConfigDir is passed as CLAUDE_CONFIG_DIR (or CODEX_HOME, GROK_HOME).
	// Empty = the agent's default (~/.claude, ~/.codex, ~/.grok). Unused for Antigravity.
	ConfigDir string `toml:"config_dir"`
	// Theme is "auto" (follow the system's light/dark setting), "light", "dark",
	// an Omarchy theme name, or "current" (Omarchy's active theme).
	Theme string `toml:"theme"`
	// Accent overrides the theme's accent color ("#rrggbb"); empty = the theme's own.
	Accent string `toml:"accent,omitempty"`
	// Background overrides the theme's background ("#rrggbb"); the sidebar,
	// cards and code blocks are derived from it. Empty = the theme's own.
	Background string `toml:"background,omitempty"`
	// DefaultDir is where new sessions start.
	DefaultDir string `toml:"default_dir"`
	// Defaults are the settings new sessions start with (mode, model, effort,
	// ...), by the agent's ids for the setting and its value. A setting that
	// isn't listed starts at the agent's own default.
	Defaults map[string]string `toml:"defaults,omitempty"`
}

type Config struct {
	Font     string  `toml:"font"`
	MonoFont string  `toml:"mono_font"`
	FontSize float32 `toml:"font_size"`
	// PromptFontSize is the message box's text size; 0 = font_size - 2.
	PromptFontSize float32 `toml:"prompt_font_size"`
	UIScale        float32 `toml:"ui_scale"` // extra zoom factor; 0 or 1 = normal
	// ScrollSpeed multiplies trackpad scrolling; 1 = the same distance as other apps.
	ScrollSpeed float32 `toml:"scroll_speed"`
	// SidebarWidth is set by dragging the sidebar's edge; 0 = the default.
	SidebarWidth float32 `toml:"sidebar_width"`
	// NewSessionAccount is the account picked in the new-session dropdown; empty = the first.
	NewSessionAccount string `toml:"new_session_account,omitempty"`
	Connector         string `toml:"connector"`
	// Agy is the Antigravity CLI used by antigravity accounts; empty = agy on PATH.
	Agy string `toml:"agy,omitempty"`
	// Grok is the Grok CLI used by grok accounts; empty = grok on PATH.
	Grok string `toml:"grok,omitempty"`
	// CodexConnector is codex-acp (its dist/index.js or a program); empty = the
	// one installed by scripts/install-codex-connector.sh, else codex-acp on PATH.
	CodexConnector string `toml:"codex_connector,omitempty"`
	// HiddenOptions lists session settings (by name or id) not shown as dropdowns.
	HiddenOptions []string `toml:"hidden_options"`
	// PromptSuggestions shows Claude's predicted next prompt in the message box.
	PromptSuggestions *bool `toml:"prompt_suggestions"`
	// ShowThinking asks Claude for thinking summaries and shows them live.
	ShowThinking *bool           `toml:"show_thinking"`
	Accounts     []AccountConfig `toml:"account"`
}

func configPath() string { return filepath.Join(configDir(), "config.toml") }

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func expandHome(p string) string {
	if p == "~" {
		return home()
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~"+string(filepath.Separator)) {
		return filepath.Join(home(), p[2:])
	}
	return p
}

func shortenHome(p string) string {
	h := home()
	if p == h {
		return "~"
	}
	if strings.HasPrefix(p, h+string(filepath.Separator)) {
		return "~" + p[len(h):]
	}
	return p
}

func defaultConfig() Config {
	return Config{
		Font:          defaultFont,
		MonoFont:      defaultMonoFont,
		FontSize:      18,
		ScrollSpeed:   1,
		Connector:     defaultConnector,
		HiddenOptions: []string{"Fast mode", "Agent"},
		Accounts:      detectAccounts(),
	}
}

// accentThemes are suggested for extra accounts, so each account looks different.
var accentThemes = []string{"tokyo-night", "everforest", "gruvbox", "rose-pine", "kanagawa", "nord", "catppuccin"}

// suggestTheme picks an installed theme not used by any of the given accounts.
func suggestTheme(used []AccountConfig) string {
	if !hasOmarchy() {
		return defaultTheme() // built-in theme; accounts differ by accent instead
	}
	have := map[string]bool{}
	for _, t := range ListThemes() {
		have[t] = true
	}
	taken := map[string]bool{}
	for _, a := range used {
		taken[a.Theme] = true
	}
	for _, t := range accentThemes {
		if have[t] && !taken[t] {
			return t
		}
	}
	return defaultTheme()
}

// isClaudeDir reports whether dir looks like a Claude Code config folder.
func isClaudeDir(dir string) bool {
	for _, f := range []string{".credentials.json", "projects", "settings.json", "history.jsonl"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		}
	}
	return false
}

// detectAccounts builds the first-run account list: Claude's default folder,
// plus any ~/.claude-<name> folders (the usual way to keep a second account).
func detectAccounts() []AccountConfig {
	main := AccountConfig{Name: "Main", Theme: defaultTheme(), DefaultDir: "~"}
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" && filepath.Clean(expandHome(d)) != filepath.Join(home(), ".claude") {
		main.ConfigDir = shortenHome(d)
	}
	accts := []AccountConfig{main}
	matches, _ := filepath.Glob(filepath.Join(home(), ".claude-*"))
	for _, m := range matches {
		if st, err := os.Stat(m); err != nil || !st.IsDir() || !isClaudeDir(m) {
			continue
		}
		suffix := strings.TrimPrefix(filepath.Base(m), ".claude-")
		if suffix == "" || shortenHome(m) == main.ConfigDir {
			continue
		}
		name := capitalize(suffix)
		ac := AccountConfig{Name: name, ConfigDir: shortenHome(m), Theme: suggestTheme(accts), DefaultDir: "~"}
		if isBuiltinTheme(ac.Theme) {
			ac.Accent = suggestAccent(append(accts, AccountConfig{Accent: accentPresets[0]}))
		}
		accts = append(accts, ac)
	}
	if len(accts) > 1 {
		accts[0].Name = "Personal"
	}
	return accts
}

// homeVar is the environment variable naming the agent's config folder, and
// def that folder's default. Antigravity has none (its login is in the keyring).
func (a AccountConfig) homeVar() (name, def string) {
	switch a.agent() {
	case agentAntigravity:
		return "", ""
	case agentCodex:
		return "CODEX_HOME", filepath.Join(home(), ".codex")
	case agentGrok:
		return "GROK_HOME", filepath.Join(home(), ".grok")
	}
	return "CLAUDE_CONFIG_DIR", filepath.Join(home(), ".claude")
}

// configHome is the folder the account's login, settings and history live in.
func (a AccountConfig) configHome() string {
	if a.ConfigDir == "" {
		_, def := a.homeVar()
		return def
	}
	return filepath.Clean(expandHome(a.ConfigDir))
}

// credentials is the file a login writes ("" when there's none to watch).
func (a AccountConfig) credentials() string {
	switch a.agent() {
	case agentAntigravity:
		return ""
	case agentCodex, agentGrok:
		return filepath.Join(a.configHome(), "auth.json")
	}
	return filepath.Join(a.configHome(), ".credentials.json")
}

// slug makes a folder-friendly name ("My Work" -> "my-work").
func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

func loadConfig() Config {
	cfg := defaultConfig()
	b, err := os.ReadFile(configPath())
	if err != nil {
		saveConfig(cfg)
		return cfg
	}
	var c Config
	dirty := false
	if _, err := toml.Decode(string(b), &c); err != nil {
		return cfg
	}
	if c.Font == "" {
		c.Font = cfg.Font
	}
	if c.MonoFont == "" {
		c.MonoFont = cfg.MonoFont
	}
	if c.ScrollSpeed <= 0 {
		c.ScrollSpeed = 1
		dirty = true
	}
	if c.FontSize == 0 {
		c.FontSize = cfg.FontSize
	}
	if c.Connector == "" {
		c.Connector = cfg.Connector
	}
	if len(c.Accounts) == 0 {
		c.Accounts = cfg.Accounts
	}
	if c.ShowThinking == nil {
		t := true
		c.ShowThinking = &t
		dirty = true
	}
	if c.PromptSuggestions == nil {
		t := true
		c.PromptSuggestions = &t
		dirty = true
	}
	if c.HiddenOptions == nil {
		c.HiddenOptions = cfg.HiddenOptions
		dirty = true
	}
	for i := range c.Accounts {
		if c.Accounts[i].Theme == "" {
			c.Accounts[i].Theme = defaultTheme()
		}
		if c.Accounts[i].DefaultDir == "" {
			c.Accounts[i].DefaultDir = "~"
		}
	}
	if dirty {
		saveConfig(c)
	}
	return c
}

func saveConfig(c Config) error {
	p := configPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	var buf bytes.Buffer
	buf.WriteString("# ccdesk configuration. Themes are Omarchy theme names (see the theme picker),\n# or \"current\" to follow the active Omarchy theme.\n\n")
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return err
	}
	return os.WriteFile(p, buf.Bytes(), 0o644) // in place: the file may be a symlink into someone's dotfiles
}

func capitalize(s string) string {
	r, sz := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && sz == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[sz:]
}

func (c Config) suggestionsOn() bool { return c.PromptSuggestions == nil || *c.PromptSuggestions }

func (c Config) thinkingOn() bool { return c.ShowThinking == nil || *c.ShowThinking }
