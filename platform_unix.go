//go:build !windows

package main

// Linux (and other Unix) specifics; platform_windows.go has the Windows ones.

import (
	"image/color"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	defaultFont           = "Ubuntu"
	defaultMonoFont       = "Ubuntu Mono"
	defaultConnector      = "~/.local/lib/claude-agent-acp/current/claude-agent-acp"
	defaultCodexConnector = "~/.local/lib/codex-acp/current/dist/index.js"
)

// symbolFallback is appended to the configured fonts (Windows only; the Linux fonts in use cover the symbols).
const symbolFallback = ""

// exeSuffix is the platform's executable file extension.
const exeSuffix = ""

// cacheDir holds ccdesk's logs (~/.cache/ccdesk).
func cacheDir() string { return filepath.Join(home(), ".cache", "ccdesk") }

// configDir holds config.toml ($XDG_CONFIG_HOME/ccdesk).
func configDir() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = filepath.Join(home(), ".config")
	}
	return filepath.Join(dir, "ccdesk")
}

// connectorPath resolves the configured connector binary.
func connectorPath(p string) string { return expandHome(p) }

// useBundledAgents adds the programs in the agents folder to PATH (Windows only).
func useBundledAgents() {}

// registeredFonts lists font files registered outside the font folders (Windows only).
func registeredFonts() []string { return nil }

// noConsole keeps a child process from opening a console window (Windows only).
func noConsole(*exec.Cmd) {}

// adoptChild ties a started child's process tree to ccdesk's lifetime and
// returns a function that ends the tree (Windows only; nil here).
func adoptChild(*exec.Cmd) (killTree func()) { return nil }

// queryDark reads the desktop's light/dark preference (freedesktop/GNOME
// color-scheme setting).
func queryDark() bool {
	out, err := exec.Command("gsettings", "get", "org.gnome.desktop.interface", "color-scheme").Output()
	if err == nil {
		return strings.Contains(string(out), "dark")
	}
	return strings.Contains(strings.ToLower(os.Getenv("GTK_THEME")), "dark")
}

// systemAccent is the desktop's accent color, when it has one (Windows only).
func systemAccent(bool) (color.NRGBA, bool) { return color.NRGBA{}, false }

// fileURLPath turns a file:// URL into a local path.
func fileURLPath(u *url.URL) string { return u.Path }

// pathSeps are the characters that separate folders in a typed path.
const pathSeps = "/"

// isBrowsePath reports whether an @-query is a path outside the project
// ("/..." or "~/...") to complete from the filesystem.
func isBrowsePath(q string) bool { return strings.HasPrefix(q, "/") || strings.HasPrefix(q, "~/") }
