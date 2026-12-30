//go:build !windows

package main

import (
	"github.com/BurntSushi/toml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A signed-out agy: every request but initialize fails with auth_required, and
// `agy usage` says so on stderr.
const signedOutAgy = `#!/bin/sh
if [ "$1" = usage ]; then echo "Error: Please sign in to view account usage." >&2; exit 1; fi
while read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  [ -n "$id" ] || continue
  case "$line" in
    *'"initialize"'*) echo '{"jsonrpc":"2.0","id":'$id',"result":{"protocolVersion":1}}' ;;
    *) echo '{"jsonrpc":"2.0","id":'$id',"error":{"code":-32000,"message":"Authentication required"}}' ;;
  esac
done
`

func TestSignedOutAgy(t *testing.T) {
	bin := filepath.Join(fakeHome(t), "agy")
	if err := os.WriteFile(bin, []byte(signedOutAgy), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := AccountConfig{Name: "Antigravity", Agent: agentAntigravity}
	a := &Account{Cfg: &cfg}
	app := &App{sessions: map[string]*Session{}, accounts: []*Account{a}, focused: true, invalidate: func() {}} // focused: no desktop notifications
	app.cfg.Agy = bin
	app.startAccount(a)
	defer a.client.Close()

	app.mu.Lock()
	if !a.Ready || a.Status != signedOutStatus || signedIn(a) {
		t.Errorf("after start: ready %v, status %q, plan %q", a.Ready, a.Status, a.Plan)
	}
	if got := (&UI{app: app}).acctStatus(&acctDraft{acct: a}); got != "not signed in" {
		t.Errorf("Accounts screen says %q", got)
	}
	a.Plan = "" // now from `agy usage` alone
	app.fetchAgyQuota(a)
	app.mu.Unlock()
	for range 100 {
		time.Sleep(20 * time.Millisecond)
		app.mu.Lock()
		plan := a.Plan
		app.mu.Unlock()
		if plan == "Not logged in" {
			return
		}
	}
	t.Error("agy usage's sign-in error on stderr wasn't noticed")
}

// A signed-in agy that keeps a session's file open until it exits, as the real
// one does; like on Windows, the conversation can't be deleted before that.
const holdingAgy = `#!/bin/sh
dir=$(dirname "$0")
if [ "$1" = conversations ]; then
  if ls "$dir"/*.open >/dev/null 2>&1; then echo "file in use" >&2; exit 1; fi
  for id; do :; done; echo "$id" >> "$dir/deleted"; exit 0
fi
[ "$1" = acp ] || exit 1
while read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"session/new"'*) : > "$dir/$$.open"
      echo '{"jsonrpc":"2.0","id":'$id',"result":{"sessionId":"empty-1","configOptions":[{"id":"model"}]}}' ;;
    *) echo '{"jsonrpc":"2.0","id":'$id',"result":{}}' ;;
  esac
done
rm -f "$dir/$$.open"
`

func TestAgySettingsSessionIsDeleted(t *testing.T) {
	dir := fakeHome(t)
	bin := filepath.Join(dir, "agy")
	if err := os.WriteFile(bin, []byte(holdingAgy), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := AccountConfig{Name: "Antigravity", Agent: agentAntigravity}
	a := &Account{Cfg: &cfg}
	app := &App{sessions: map[string]*Session{}, accounts: []*Account{a}, focused: true, invalidate: func() {}} // focused: no desktop notifications
	app.cfg.Agy = bin
	app.startAccount(a)
	defer a.client.Close()
	for range 150 {
		if b, _ := os.ReadFile(filepath.Join(dir, "deleted")); len(b) > 0 {
			app.mu.Lock()
			defer app.mu.Unlock()
			if string(b) != "empty-1\n" || len(a.NewCfg) != 1 {
				t.Errorf("deleted %q, settings %+v", b, a.NewCfg)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the settings session wasn't deleted")
}

// An agy that starts and reopens every session with its own settings, as the
// real one does, and logs what it's asked. Only the pro model can think "max".
const forgetfulAgy = `#!/bin/sh
[ "$1" = acp ] || exit 0
opts() {
  levels='{"value":"low"},{"value":"high"}'; [ $model = pro ] && levels=$levels',{"value":"max"}'
  echo '{"jsonrpc":"2.0","id":'$id',"result":{"sessionId":"s1","configOptions":[
    {"id":"level","currentValue":"'$level'","options":['$levels']},
    {"id":"mode","currentValue":"'$mode'","options":[{"value":"default"},{"value":"auto"}]},
    {"id":"model","currentValue":"'$model'","options":[{"value":"lite"},{"value":"pro"}]}]}}' | tr -d '\n'; echo
}
while read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"session/new"'*|*'"session/load"'*) model=lite level=low mode=default; opts ;;
    *'"session/set_config_option"'*)
      k=$(printf '%s' "$line" | sed -n 's/.*"configId":"\([a-z]*\)".*/\1/p')
      v=$(printf '%s' "$line" | sed -n 's/.*"value":"\([a-z]*\)".*/\1/p')
      eval "$k=$v"; echo "$k=$v" >> "$(dirname "$0")/log"; opts ;;
    *'"session/prompt"'*) echo prompt >> "$(dirname "$0")/log"
      echo '{"jsonrpc":"2.0","id":'$id',"result":{"stopReason":"end_turn"}}' ;;
    *) echo '{"jsonrpc":"2.0","id":'$id',"result":{}}' ;;
  esac
done
`

func TestSessionDefaults(t *testing.T) {
	type m = map[string]string
	for _, c := range []struct {
		name           string
		defaults, pick m
		early          bool // sent before the draft knew the agent's settings
		want           string
	}{
		{"from the draft", m{"mode": "auto", "level": "high"}, nil, false, "level=high mode=auto prompt"},
		{"sent early", m{"mode": "auto"}, nil, true, "mode=auto prompt"},
		{"another picked", m{"mode": "auto", "level": "high"}, m{"mode": "default"}, false, "level=high mode=default prompt"},
		{"depends on the model", m{"level": "max", "model": "pro"}, nil, false, "model=pro level=max prompt"},
		{"the model can't", m{"level": "max"}, nil, false, "prompt"},
		{"none", nil, nil, false, "prompt"},
		{"already so", m{"mode": "default"}, nil, false, "prompt"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := fakeHome(t)
			bin := filepath.Join(dir, "agy")
			if err := os.WriteFile(bin, []byte(forgetfulAgy), 0o755); err != nil {
				t.Fatal(err)
			}
			cfg := AccountConfig{Name: "Antigravity", Agent: agentAntigravity, Defaults: c.defaults}
			a := &Account{Cfg: &cfg}
			app := &App{sessions: map[string]*Session{}, accounts: []*Account{a}, focused: true, invalidate: func() {}} // focused: no desktop notifications
			app.cfg.Agy = bin
			app.startAccount(a)
			defer a.client.Close()
			wait := func(what string, ok func() bool) {
				t.Helper()
				for range 250 {
					app.mu.Lock()
					done := ok()
					app.mu.Unlock()
					if done {
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				t.Fatalf("timed out: %s", what)
			}
			logged := func() string {
				b, _ := os.ReadFile(filepath.Join(dir, "log"))
				return strings.Join(strings.Fields(string(b)), " ")
			}

			s := newSession(a, "", dir, "new")
			if !c.early {
				wait("the draft's settings", func() bool { app.fillDraft(s); return len(s.Config) > 0 })
				if v := c.defaults["mode"]; v != "" && s.Config[1].CurrentValue != v {
					t.Errorf("the draft shows mode %s", s.Config[1].CurrentValue)
				}
			}
			app.mu.Lock()
			for k, v := range c.pick {
				app.setConfig(s, k, v)
			}
			app.sendPrompt(s, "hi", nil)
			app.mu.Unlock()
			wait("the turn", func() bool { return !s.Busy })
			if got := logged(); got != c.want {
				t.Fatalf("agy was asked %q, want %q", got, c.want)
			}

			os.Remove(filepath.Join(dir, "log"))
			app.mu.Lock()
			delete(app.sessions, skey(a, "s1")) // as after restarting ccdesk
			s = app.loadSession(&SessionInfo{ID: "s1", CWD: dir, Acct: a})
			app.mu.Unlock()
			wait("the session to reopen", func() bool { return s.Loaded })
			if c.defaults["mode"] == "auto" {
				wait("its mode", func() bool { return s.Config[1].CurrentValue == "auto" })
			}
		})
	}
}

func TestToggleDefault(t *testing.T) {
	fakeHome(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := &App{cfg: Config{Accounts: []AccountConfig{{Name: "A"}, {Name: "B"}}}, focused: true, invalidate: func() {}} // focused: no desktop notifications
	a := &Account{Cfg: &app.cfg.Accounts[0], NewCfg: []ConfigOption{{ID: "effort", CurrentValue: "low"}}}
	app.accounts = []*Account{a}
	o := &ConfigOption{ID: "effort", Name: "Effort", CurrentValue: "high"}
	saved := func() string {
		var c Config
		if _, err := toml.DecodeFile(configPath(), &c); err != nil || len(c.Accounts) != 2 {
			t.Fatalf("saved config: %v, %+v", err, c.Accounts)
		}
		return c.Accounts[0].Defaults["effort"]
	}
	if app.toggleDefault(a, o); saved() != "high" || !a.startsWith(o) {
		t.Fatalf("set: saved %q", saved())
	}
	d := &acctDraft{acct: a} // editing the account keeps it
	if got := d.config("").Defaults["effort"]; got != "high" {
		t.Fatalf("after editing the account: %q", got)
	}
	if app.toggleDefault(a, o); saved() != "" || a.startsWith(o) {
		t.Fatalf("unset: saved %q", saved())
	}
	o.CurrentValue = "low" // the agent's own default: ticked, nothing to save
	if app.toggleDefault(a, o); saved() != "" || !a.startsWith(o) {
		t.Fatalf("the agent's own: saved %q", saved())
	}
}
