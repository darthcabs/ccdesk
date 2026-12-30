package main

// /login and /logout. The connector can't run an interactive login itself: it
// hands out a command ("claude auth login ...") for the client to run in a
// terminal. We run it in the user's terminal, wait for that window, then restart
// the account's connector so it picks up the new credentials.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type AuthMethod struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Meta        struct {
		TerminalAuth *struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"terminal-auth"`
	} `json:"_meta"`
}

// handleLocalCommand runs commands ccdesk implements itself. Returns true if text was one.
// Called with the app lock held.
func (app *App) handleLocalCommand(s *Session, text string) bool {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return false
	}
	switch fields[0] {
	case "/login":
		method := "claude-ai-login"
		if len(fields) > 1 && strings.EqualFold(fields[1], "console") {
			method = "console-login"
		}
		app.login(s.Acct, method, func(text string, isErr bool) {
			k := KNotice
			if isErr {
				k = KError
			}
			s.add(&Item{Kind: k, Text: text})
		})
		return true
	case "/logout":
		app.logout(s)
		return true
	}
	return false
}

// login runs the account's login command in a terminal. note reports progress
// (called with the app lock held).
func (app *App) login(a *Account, methodID string, note func(text string, isErr bool)) {
	if a.loggingIn {
		note("A login for "+a.Cfg.Name+" is already open in a terminal.", false)
		return
	}
	var command string
	var args []string
	if a.Cfg.isAgy() {
		// agy's ACP server offers no terminal command; `agy login` is its own sign-in.
		bin, err := app.agyBinary()
		if err != nil {
			note(err.Error(), true)
			return
		}
		command, args = bin, []string{"login"}
	} else if a.Cfg.isCodex() {
		bin, err := codexBinary()
		if err != nil {
			note(err.Error(), true)
			return
		}
		command, args = bin, []string{"login"}
	} else if a.Cfg.isGrok() {
		bin, err := app.grokBinary()
		if err != nil {
			note(err.Error(), true)
			return
		}
		command, args = bin, []string{"login"}
	} else {
		m := app.claudeAuthMethod(a, methodID)
		if m == nil {
			note("The connector didn't offer a login method ("+methodID+").", true)
			return
		}
		command, args = m.Meta.TerminalAuth.Command, m.Meta.TerminalAuth.Args
		if os.Getenv("CCDESK_DEBUG_LOGIN") != "" { // test: harmless command instead of a real login
			args = []string{"--cli", "auth", "status"}
		}
	}
	marker := filepath.Join(os.TempDir(), fmt.Sprintf("ccdesk-login-%d-%d", os.Getpid(), time.Now().UnixNano()))
	if err := openLoginTerminal(a, command, args, marker); err != nil {
		note("Could not open a terminal for login: "+err.Error(), true)
		return
	}
	a.loggingIn = true
	note("Opened a terminal to log in to the "+a.Cfg.Name+" account. Finish there; ccdesk reconnects when it's done.", false)
	go func() {
		deadline := time.Now().Add(20 * time.Minute)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(marker); err == nil {
				os.Remove(marker)
				break
			}
			time.Sleep(time.Second)
		}
		app.mu.Lock()
		a.loggingIn = false
		app.mu.Unlock()
		app.reconnect(a, "Reconnected the "+a.Cfg.Name+" account.")
	}()
}

// claudeAuthMethod picks the connector's terminal login command for methodID.
func (app *App) claudeAuthMethod(a *Account, methodID string) *AuthMethod {
	for i := range a.AuthMethods {
		m := &a.AuthMethods[i]
		if m.ID == methodID || (methodID == "claude-ai-login" && m.ID == "claude-login") {
			if m.Meta.TerminalAuth != nil {
				return m
			}
		}
	}
	return nil
}

func (app *App) logout(s *Session) {
	a := s.Acct
	c := a.client
	if c == nil {
		s.add(&Item{Kind: KError, Text: "Not connected to " + a.Cfg.Name + "."})
		return
	}
	s.add(&Item{Kind: KNotice, Text: "Logging out of the " + a.Cfg.Name + " account…"})
	go func() {
		err := c.Call("auth/logout", map[string]any{}, nil)
		app.mu.Lock()
		if err != nil {
			s.add(&Item{Kind: KError, Text: "Logout failed: " + err.Error()})
		} else {
			a.Plan = ""
			s.add(&Item{Kind: KNotice, Text: "Logged out of " + a.Cfg.Name + ". Type /login to sign in again."})
		}
		app.mu.Unlock()
		app.invalidate()
	}()
}

// reconnect restarts an account's connector and reopens its sessions on screen.
func (app *App) reconnect(a *Account, note string) {
	app.mu.Lock()
	old := a.client
	for k, s := range app.sessions {
		if s.Acct != a {
			continue
		}
		delete(app.sessions, k)
		for _, v := range app.views() {
			if v.active == s && s.ID != "" {
				*v = view{draftAcct: a, reopen: &SessionInfo{ID: s.ID, CWD: s.CWD, Title: s.Title, Acct: a}}
			}
		}
	}
	a.Plan = ""
	app.mu.Unlock()
	if old != nil {
		old.Close()
	}
	app.startAccount(a) // also refreshes the session list
	app.mu.Lock()
	app.reopenViews(a, note)
	app.mu.Unlock()
	app.invalidate()
}

// reopenViews opens again what the panes showed before a reconnected, with a
// note in each (app lock held).
func (app *App) reopenViews(a *Account, note string) {
	for _, v := range app.views() {
		reopen := v.reopen
		if reopen == nil || reopen.Acct != a {
			continue
		}
		v.reopen = nil
		if v.active == nil {
			v.draftAcct = nil
			v.active = app.loadSession(reopen)
		}
		if s := app.findSession(a, reopen.ID); s != nil {
			if s.Loading {
				s.pendingNote = note
			} else {
				s.add(&Item{Kind: KNotice, Text: note})
			}
		}
	}
}

// signedOutStatus is the account's status when its agent asks for a login.
const signedOutStatus = "not signed in. Use Log in or type /login"

// authRequired reports whether err is an agent's "Authentication required" (ACP's auth_required).
func authRequired(err error) bool {
	var re *rpcError
	return errors.As(err, &re) && strings.Contains(strings.ToLower(re.Message), "authentication required")
}

// signedIn reports whether the connector last said the account is logged in.
func signedIn(a *Account) bool { return a.Plan != "" && a.Plan != "Not logged in" }

// watchLogins reconnects an account whose credentials file changes while it
// isn't signed in: a login finished in a terminal whose ccdesk has since quit,
// or one done with the claude CLI itself. The connector only checks auth when it
// starts, so without this ccdesk would keep showing "not signed in". Signed-in
// accounts are left alone: Claude rewrites the file whenever it refreshes its token.
func watchLogins(app *App) {
	seen := map[*Account]time.Time{}
	for range time.Tick(2 * time.Second) {
		var due []*Account
		app.mu.Lock()
		for _, a := range app.accounts {
			file := a.Cfg.credentials()
			if file == "" {
				continue // Antigravity's are in the keyring; /login reconnects itself
			}
			var mt time.Time
			if st, err := os.Stat(file); err == nil {
				mt = st.ModTime()
			}
			prev, known := seen[a]
			seen[a] = mt
			if known && !mt.IsZero() && !mt.Equal(prev) && !a.loggingIn && a.Status != "starting" && !signedIn(a) {
				due = append(due, a)
			}
		}
		app.mu.Unlock()
		for _, a := range due {
			app.reconnect(a, "Signed in to the "+a.Cfg.Name+" account.")
		}
	}
}
