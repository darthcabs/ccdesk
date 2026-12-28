//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The timeout holds even if a child process keeps the output open.
func TestRunOutTimeout(t *testing.T) {
	start := time.Now()
	if _, err := runOut(200*time.Millisecond, "sh", "-c", "sleep 3 & wait"); err == nil {
		t.Error("no error after the timeout")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("returned after %v", d)
	}
}

func TestSaveConfigKeepsSymlink(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	os.MkdirAll(filepath.Dir(configPath()), 0o755)
	target := filepath.Join(dir, "dotfiles.toml")
	os.WriteFile(target, []byte("old"), 0o644)
	if err := os.Symlink(target, configPath()); err != nil {
		t.Fatal(err)
	}
	if err := saveConfig(defaultConfig()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) == "old" {
		t.Error("the linked file wasn't updated")
	}
	if fi, err := os.Lstat(configPath()); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("config.toml is no longer a symlink")
	}
}
