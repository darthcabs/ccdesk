//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// openResumeTerminal hands the terminal a script that enters the folder, pins
// the account and resumes the session. A fake xdg-terminal-exec records it.
func TestOpenResumeTerminal(t *testing.T) {
	bin := t.TempDir()
	out := filepath.Join(bin, "args")
	fake := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + out + "\n"
	if err := os.WriteFile(filepath.Join(bin, "xdg-terminal-exec"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	for _, tc := range []struct {
		agent, configDir, env, resume string
	}{
		{"", "", "env -u CLAUDE_CONFIG_DIR", "--resume"},
		{"", "/tmp/claude work", "env CLAUDE_CONFIG_DIR='/tmp/claude work'", "--resume"},
		{agentCodex, "", "env -u CODEX_HOME", "resume"},
		{agentCodex, "/tmp/codex work", "env CODEX_HOME='/tmp/codex work'", "resume"},
		{agentAntigravity, "", "env", "--resume"},
	} {
		os.Remove(out)
		a := &Account{Cfg: &AccountConfig{Name: "T", Agent: tc.agent, ConfigDir: tc.configDir}, env: []string{"PATH=" + bin}}
		if err := openResumeTerminal(a, "/home/me/My Project", "/opt/claude", a.resumeFlag(), "abc-123"); err != nil {
			t.Fatal(err)
		}
		var b []byte
		for i := 0; i < 50 && len(b) == 0; i++ {
			time.Sleep(20 * time.Millisecond)
			b, _ = os.ReadFile(out)
		}
		want := "sh\n-c\ncd '/home/me/My Project' && exec " + tc.env + " '/opt/claude' " + tc.resume + " 'abc-123'\n"
		if string(b) != want {
			t.Errorf("terminal got:\n%s\nwant:\n%s", b, want)
		}
		if strings.Count(string(b), "resume") != 1 {
			t.Error("resume missing")
		}
	}
}
