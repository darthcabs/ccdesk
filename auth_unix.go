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
	words := []string{accountEnv(a), shQuote(command)}
	for _, arg := range args {
		words = append(words, shQuote(arg))
	}
	cmd := strings.Join(words, " ")
	script := fmt.Sprintf(`printf '\033[1mccdesk: logging in to the %%s account\033[0m\n\n' %s; %s; st=$?; echo; if [ $st -eq 0 ]; then echo "Done. You can close this window (Enter)."; else echo "Login failed (exit $st). Press Enter to close."; fi; touch %s; read _`,
		shQuote(a.Cfg.Name), cmd, shQuote(marker))
	return runInTerminal(a, script)
}

// accountEnv is the `env` prefix that pins an account's config folder. Pin it
// explicitly: a terminal may be an already-running instance that doesn't
// inherit our environment. The default folder runs with the variable unset,
// as Claude expects (setting it would move ~/.claude.json).
func accountEnv(a *Account) string {
	v, _ := a.Cfg.homeVar()
	switch {
	case v == "":
		return "env"
	case a.Cfg.ConfigDir != "":
		return "env " + v + "=" + shQuote(expandHome(a.Cfg.ConfigDir))
	}
	return "env -u " + v
}

// runInTerminal runs a shell script in the user's terminal (xdg-terminal-exec).
func runInTerminal(a *Account, script string) error {
	term := exec.Command("xdg-terminal-exec", "sh", "-c", script)
	term.Env = a.env
	if err := term.Start(); err != nil {
		return err
	}
	go term.Wait()
	return nil
}

// openResumeTerminal opens a terminal in dir running `claude --resume id`
// for the account.
func openResumeTerminal(a *Account, dir, cli, flag, id string) error {
	script := fmt.Sprintf("cd %s && exec %s %s %s %s", shQuote(dir), accountEnv(a), shQuote(cli), flag, shQuote(id))
	return runInTerminal(a, script)
}
