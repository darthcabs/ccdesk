package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// batchArg quotes one argument for a cmd.exe batch file.
func batchArg(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `%`, `%%`), `"`, `""`) + `"`
}

// batchEcho escapes text for an echo line in a batch file.
func batchEcho(s string) string {
	r := strings.NewReplacer(`%`, `%%`, `^`, `^^`, `&`, `^&`, `|`, `^|`, `<`, `^<`, `>`, `^>`)
	return r.Replace(s)
}

// openLoginTerminal runs the login command in Windows Terminal (or a plain
// console window when it isn't installed). The command goes in a temporary
// batch file, which pins the account's CLAUDE_CONFIG_DIR itself: Windows
// Terminal may hand the new window to an already-running instance that doesn't
// inherit our environment. The batch file creates marker when the command ends.
func openLoginTerminal(a *Account, command string, args []string, marker string) error {
	var b strings.Builder
	line := func(s string) { b.WriteString(s); b.WriteString("\r\n") }
	line("@echo off")
	line("chcp 65001 >nul")
	line("title ccdesk login: " + batchEcho(a.Cfg.Name))
	line(accountEnv(a))
	line("echo ccdesk: logging in to the " + batchEcho(a.Cfg.Name) + " account")
	line("echo.")
	words := []string{batchArg(command)}
	for _, arg := range args {
		words = append(words, batchArg(arg))
	}
	call := ""
	if ext := strings.ToLower(filepath.Ext(command)); ext == ".cmd" || ext == ".bat" {
		call = "call " // otherwise the lines below wouldn't run (npm's codex.cmd)
	}
	line(call + strings.Join(words, " "))
	line("set st=%errorlevel%")
	line("echo.")
	line(`if "%st%"=="0" (echo Done. You can close this window ^(any key^).) else (echo Login failed ^(exit %st%^). Press any key to close.)`)
	line("type nul > " + batchArg(marker))
	line("pause >nul")
	line(`(goto) 2>nul & del "%~f0"`) // remove this batch file

	return runBatch(a, marker+".cmd", b.String(), "ccdesk login")
}

// accountEnv is the batch line that pins an account's Claude folder; Windows
// Terminal may hand the window to an instance that doesn't inherit our
// environment. The default folder runs with the variable unset.
func accountEnv(a *Account) string {
	v, _ := a.Cfg.homeVar()
	if v == "" {
		return "rem no config folder"
	}
	if a.Cfg.ConfigDir != "" {
		return `set "` + v + `=` + strings.ReplaceAll(expandHome(a.Cfg.ConfigDir), `%`, `%%`) + `"`
	}
	return "set " + v + "="
}

// runBatch writes a batch file and runs it in Windows Terminal, or in a plain
// console window when Terminal isn't installed.
func runBatch(a *Account, path, content, title string) error {
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return err
	}
	var term *exec.Cmd
	if wt, err := exec.LookPath("wt.exe"); err == nil {
		term = exec.Command(wt, "-w", "new", "--title", title, "cmd.exe", "/c", path)
	} else {
		term = exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), "/c", path)
		term.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	}
	term.Env = a.env
	if err := term.Start(); err != nil {
		os.Remove(path)
		return err
	}
	go term.Wait()
	return nil
}

// openResumeTerminal opens a terminal in dir running `claude --resume id` for
// the account. The window stays open if Claude exits with an error.
func openResumeTerminal(a *Account, dir, cli, flag, id string) error {
	var b strings.Builder
	line := func(s string) { b.WriteString(s); b.WriteString("\r\n") }
	line("@echo off")
	line("chcp 65001 >nul")
	line("cd /d " + batchArg(dir))
	line(accountEnv(a))
	call := ""
	if ext := strings.ToLower(filepath.Ext(cli)); ext == ".cmd" || ext == ".bat" {
		call = "call " // otherwise the lines below wouldn't run (npm's codex.cmd)
	}
	line(call + batchArg(cli) + " " + flag + " " + batchArg(id))
	line("if errorlevel 1 pause")
	line(`(goto) 2>nul & del "%~f0"`) // remove this batch file
	path := filepath.Join(os.TempDir(), fmt.Sprintf("ccdesk-resume-%d-%d.cmd", os.Getpid(), time.Now().UnixNano()))
	return runBatch(a, path, b.String(), strings.TrimSuffix(a.cliName(), " CLI"))
}
