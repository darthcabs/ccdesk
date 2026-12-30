//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A grok that logs what it's asked, and asks a question itself during a prompt.
const fakeGrok = `#!/bin/sh
dir=$(dirname "$0"); n=0
while read -r line; do
  printf '%s\n' "$line" >> "$dir/log"
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  r='{}'
  case "$line" in
    *'"session/new"'*) n=$((n+1)); r='{"sessionId":"s'$n'","configOptions":[{"id":"model","currentValue":"m"}]}' ;;
    *'"_x.ai/billing"'*) r='{"config":{},"subscription_tier":"SuperGrok"}' ;;
    *'"outcome"'*) id=$pid; r='{"stopReason":"end_turn"}' ;;
    *'"session/prompt"'*) pid=$id; sid=$(printf '%s' "$line" | sed 's/.*"sessionId":"\([^"]*\)".*/\1/')
      echo '{"jsonrpc":"2.0","id":900,"method":"_x.ai/ask_user_question","params":{"sessionId":"'$sid'","questions":[{"question":"Tea?","options":[{"label":"Yes"},{"label":"No"}]}]}}'; continue ;;
  esac
  [ -n "$id" ] && echo '{"jsonrpc":"2.0","id":'$id',"result":'$r'}'
done
`

func TestGrokSessions(t *testing.T) {
	dir := fakeHome(t)
	bin := filepath.Join(dir, "grok")
	if err := os.WriteFile(bin, []byte(fakeGrok), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := AccountConfig{Name: "Grok", Agent: agentGrok, Defaults: map[string]string{"mode": grokAuto}}
	a := &Account{Cfg: &cfg}
	app := &App{sessions: map[string]*Session{}, accounts: []*Account{a}, focused: true, invalidate: func() {}} // focused: no desktop notifications
	app.cfg.Grok = bin
	app.startAccount(a)
	defer a.client.Close()
	log := func() string { b, _ := os.ReadFile(filepath.Join(dir, "log")); return string(b) }
	wait := func(what string, ok func() bool) {
		t.Helper()
		for range 200 {
			app.mu.Lock()
			done := ok()
			app.mu.Unlock()
			if done {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out: %s\n%s", what, log())
	}
	wait("plan and settings", func() bool { return a.Plan == "SuperGrok" && len(a.NewCfg) == 2 })
	wait("settings session deleted", func() bool { return strings.Contains(log(), `_x.ai/session/delete`) })

	start := func() *Session {
		s := newSession(a, "", dir, "")
		app.mu.Lock()
		app.sendPrompt(s, "hello", nil)
		app.mu.Unlock()
		wait("the question", func() bool { l := s.last(); return l != nil && l.Kind == KPerm })
		app.mu.Lock()
		it := s.last()
		it.PermDone = "Yes"
		app.mu.Unlock()
		it.permCh <- it.PermOpts[0].ID
		wait("the turn's end", func() bool { return !s.Busy })
		return s
	}
	x, y := start(), start()
	if !strings.Contains(log(), `"answers":{"Tea?":["Yes"]}`) {
		t.Error("the answer wasn't sent")
	}
	if x.ModeID != grokAuto || y.grokPerm != grokAuto || a.NewCfg[0].CurrentValue != grokDefault {
		t.Errorf("default mode: x %q, y %q, agent's own %q", x.ModeID, y.grokPerm, a.NewCfg[0].CurrentValue)
	}

	// Asking again reaches every session, so y has to get Auto back.
	before := len(log())
	app.setConfigSync(x, "mode", grokDefault)
	rest := log()[before:]
	i, j := strings.Index(rest, "yolo_mode_changed"), strings.Index(rest, `"session/load"`)
	if i < 0 || j < i || !strings.Contains(rest[j-200:], `"sessionId":"`+y.ID+`"`) || strings.Count(rest, `"session/load"`) != 1 {
		t.Errorf("back to Default sent:\n%s", rest)
	}
	if x.ModeID != grokDefault || y.ModeID != grokAuto {
		t.Errorf("x %q, y %q", x.ModeID, y.ModeID)
	}

	// Removing hides the session; the conversation stays in Grok.
	app.mu.Lock()
	app.removeSessionByID(a, x.ID)
	app.mu.Unlock()
	wait("the session hidden", func() bool { return len(loadAgyState(a).Hidden) == 1 })
	if strings.Count(log(), `_x.ai/session/delete`) != 1 {
		t.Error("removing a session from the list deleted the conversation")
	}
}
