package main

import (
	"os"
	"path/filepath"
	"testing"
)

func touch(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBundledPath(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join("codex-acp", "dist", "index.js")
	for _, p := range []string{"claude-agent-acp.exe", script} {
		old := touch(t, root, p)
		if got := bundledPath(root, p); got != old {
			t.Errorf("old layout: got %q, want %q", got, old)
		}
	}
	for agent, p := range map[string]string{agentClaude: "claude-agent-acp.exe", agentCodex: script} {
		want := touch(t, root, "agents", agent, p)
		if got := bundledPath(root, p); got != want {
			t.Errorf("agents layout: got %q, want %q", got, want)
		}
	}
}

func TestWithBundledAgents(t *testing.T) {
	root, sep := t.TempDir(), string(os.PathListSeparator)
	if got := withBundledAgents("a"+sep, root); got != "a"+sep {
		t.Errorf("no agents: PATH changed to %q", got)
	}
	bin := filepath.Dir(touch(t, root, "agents", agentCodex, "bin", "codex.exe"))
	agy := filepath.Dir(touch(t, root, "agents", agentAntigravity, "agy.exe"))
	grok := filepath.Dir(touch(t, root, "agents", agentGrok, "grok.exe"))
	added := bin + sep + filepath.Dir(bin) + sep + agy + sep + grok
	for in, want := range map[string]string{"a" + sep: "a" + sep + added, "": added} {
		if got := withBundledAgents(in, root); got != want {
			t.Errorf("withBundledAgents(%q) = %q, want %q", in, got, want)
		}
	}
}
