//go:build !windows

package main

import (
	"os"
	"path/filepath"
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
	app := &App{sessions: map[string]*Session{}, accounts: []*Account{a}, invalidate: func() {}}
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
	app := &App{sessions: map[string]*Session{}, accounts: []*Account{a}, invalidate: func() {}}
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
