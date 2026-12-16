package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// setupLogging sends stderr and the log package to ccdesk.log, unless ccdesk
// was started with a console for its output (a console build, or a GUI build
// with its output redirected).
func setupLogging() {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	if h, err := windows.GetStdHandle(windows.STD_ERROR_HANDLE); err == nil && h != 0 && h != windows.InvalidHandle {
		if t, err := windows.GetFileType(h); err == nil && t != windows.FILE_TYPE_UNKNOWN {
			return
		}
	}
	f, err := openLog()
	if err != nil {
		return
	}
	// The Go runtime fetches the standard error handle for each crash message,
	// so this also catches panics and fatal errors.
	if err := windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(f.Fd())); err == nil {
		os.Stderr = f
	}
	log.SetOutput(f)
}

// dumpOnSignal writes every goroutine's stack to the log, without exiting,
// whenever a file named "dump" appears next to the log (Windows has no
// SIGUSR1): `type nul > %LOCALAPPDATA%\ccdesk\dump` captures a freeze.
func dumpOnSignal() {
	trigger := filepath.Join(cacheDir(), "dump")
	for range time.Tick(2 * time.Second) {
		if _, err := os.Stat(trigger); err == nil {
			os.Remove(trigger)
			dumpStacks("dump requested")
		}
	}
}
