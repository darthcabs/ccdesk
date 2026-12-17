package main

// "Open in Claude Code CLI" (a session's right-click menu): opens a terminal in
// the session's folder running `claude --resume <id>` for its account. Handy
// because the CLI's own /resume list hides sessions started through the Agent
// SDK, which is how ccdesk starts them.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// claudeBinary finds the Claude Code CLI: the one that ships with the
// connector (always there, and the version the connector uses), else claude
// on PATH.
func (app *App) claudeBinary() (string, error) {
	bundled := filepath.Join(filepath.Dir(connectorPath(app.cfg.Connector)), "claude"+exeSuffix)
	if st, err := os.Stat(bundled); err == nil && !st.IsDir() {
		return bundled, nil
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p, nil
	}
	return "", errors.New("Claude Code wasn't found next to the connector or on PATH")
}

// openInCLI opens the session in the Claude Code CLI, in a terminal.
// Called with the app lock held.
func (app *App) openInCLI(r *SessionInfo) {
	if st, err := os.Stat(r.CWD); err != nil || !st.IsDir() {
		app.setToast("The session's folder no longer exists: " + r.CWD)
		return
	}
	claude, err := app.claudeBinary()
	if err == nil {
		err = openResumeTerminal(r.Acct, r.CWD, claude, r.ID)
	}
	if err != nil {
		app.setToast("Could not open the terminal: " + err.Error())
		return
	}
	app.setToast("Opened in Claude Code: " + r.Title)
}
