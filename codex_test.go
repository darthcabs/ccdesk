package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCodexBinarySkipsDispatcher(t *testing.T) {
	root := t.TempDir()
	shim, real := filepath.Join(root, "omarchy", "agent-accounts", "bin"), filepath.Join(root, "bin")
	for _, d := range []string{shim, real} {
		os.MkdirAll(d, 0o755)
		os.WriteFile(filepath.Join(d, "codex"+exeSuffix), []byte("#!/bin/sh\n"), 0o755)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+real)
	if got, err := codexBinary(); err != nil || filepath.Dir(got) != real {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestCodexFolders(t *testing.T) {
	fakeHome(t)
	draft := func(name string) *acctDraft {
		return &acctDraft{agent: agentCodex, name: newEditor(name), dir: newEditor(""), defaultDir: newEditor("")}
	}
	a, b := draft("Codex"), draft("Codex Work")
	sc := &accountsScreen{drafts: []*acctDraft{a, b}}
	if c := a.config(sc.newDir(a)); c.ConfigDir != "" || c.configHome() != filepath.Join(home(), ".codex") {
		t.Errorf("first Codex account: %+v", c)
	}
	if c := b.config(sc.newDir(b)); c.ConfigDir != "~/.codex-codex-work" {
		t.Errorf("second Codex account: %+v", c)
	}
	a.removed = true
	if c := b.config(sc.newDir(b)); c.ConfigDir != "" {
		t.Errorf("only Codex account left: %+v", c)
	}
}

func TestCodexQuotaAndOutput(t *testing.T) {
	a := &Account{Cfg: &AccountConfig{Agent: agentCodex}}
	used := 12.0
	a.setQuota([]QuotaPool{{PoolID: "codex", Meters: []QuotaMeter{{Label: "30d limit", UsedPercent: &used}}}, {PoolID: "credits", Label: "Credits", State: "exhausted"}})
	if m, ok := ringMeter(a.Quota); !ok || m.Label != "30-day limit" || m.poolID != "plan" {
		t.Errorf("meter %+v %v", m, ok)
	}
	s := newSession(a, "id", "/", "t")
	for _, u := range []string{
		`{"sessionUpdate":"tool_call","toolCallId":"x","kind":"execute","title":"ls","status":"in_progress","content":[{"type":"terminal","terminalId":"x"}],"rawInput":{"command":"ls"}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"x","_meta":{"terminal_output_delta":{"data":"one\n","terminal_id":"x"}}}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"x","status":"completed","_meta":{"terminal_output_delta":{"data":"two\n","terminal_id":"x"}}}`,
	} {
		var up sessionUpdate
		if err := json.Unmarshal([]byte(u), &up); err != nil {
			t.Fatal(err)
		}
		s.applyUpdate(&up)
	}
	if len(s.Items) != 1 || s.Items[0].Output != "one\ntwo\n" || s.Items[0].Status != "completed" {
		t.Errorf("items %+v", s.Items[0])
	}
}

func TestFormatRawExitCode(t *testing.T) {
	for in, want := range map[string]string{
		`{"exit_code":0}`:                    "",
		`{"output":"Linux\n","exit_code":0}`: "Linux\n",
		`"plain"`:                            "plain",
	} {
		if got := formatRaw([]byte(in)); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
	if got := formatRaw([]byte(`{"exit_code":1,"error":"x"}`)); got == "" {
		t.Error("other fields must stay visible")
	}
}
