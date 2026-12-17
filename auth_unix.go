//go:build !windows

package main

import (
	"fmt"
	"os/exec"
	"strings"
)

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// openLoginTerminal runs the login command in the user's terminal
// (xdg-terminal-exec); the script touches marker when the command ends.
func openLoginTerminal(a *Account, command string, args []string, marker string) error {
	// Pin the account explicitly: a terminal may be an already-running instance
	// that doesn't inherit our environment.
	envPart := "env -u CLAUDE_CONFIG_DIR"
	if a.Cfg.ConfigDir != "" {
		envPart = "env CLAUDE_CONFIG_DIR=" + shQuote(expandHome(a.Cfg.ConfigDir))
	}
	words := []string{envPart, shQuote(command)}
	for _, arg := range args {
		words = append(words, shQuote(arg))
	}
	cmd := strings.Join(words, " ")
	script := fmt.Sprintf(`printf '\033[1mccdesk: logging in to the %s account\033[0m\n\n'; %s; st=$?; echo; if [ $st -eq 0 ]; then echo "Done. You can close this window (Enter)."; else echo "Login failed (exit $st). Press Enter to close."; fi; touch %s; read _`,
		a.Cfg.Name, cmd, shQuote(marker))
	term := exec.Command("xdg-terminal-exec", "sh", "-c", script)
	term.Env = a.env
	if err := term.Start(); err != nil {
		return err
	}
	go term.Wait()
	return nil
}
