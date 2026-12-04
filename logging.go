package main

// ccdesk's own log (~/.cache/ccdesk/ccdesk.log) and a freeze watchdog.
// Started from a launcher, ccdesk's stderr goes to /dev/null, so crashes and
// freezes left no trace. Now stderr (including Go panics and SIGQUIT dumps) is
// redirected to the log, and a watchdog dumps every goroutine if the UI stalls.

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

const logMax = 2 << 20 // rotate at 2 MB (one previous log is kept as ccdesk.log.1)

func logPath() string { return filepath.Join(home(), ".cache", "ccdesk", "ccdesk.log") }

// setupLogging sends stderr and the log package to ccdesk.log, unless stderr is
// a terminal (running from a shell keeps output on screen).
func setupLogging() {
	if t, err := os.Readlink("/proc/self/fd/2"); err == nil && strings.HasPrefix(t, "/dev/pts/") {
		log.SetFlags(log.LstdFlags | log.Lmicroseconds)
		return
	}
	p := logPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if st, err := os.Stat(p); err == nil && st.Size() > logMax {
		os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	// fd 2 itself, so the Go runtime's own crash output lands here too.
	if err := syscall.Dup3(int(f.Fd()), 2, 0); err == nil {
		os.Stderr = os.NewFile(2, "/dev/stderr")
	}
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
}

// watchdog writes all goroutines' stacks to the log when the UI has held (or
// waited for) the app lock for more than `limit` — the frame loop takes that
// lock, so a stuck frame or a deadlock both show up here.
func watchdog(a *App, limit time.Duration) {
	var stuckSince time.Time
	dumped := false
	for range time.Tick(time.Second) {
		if a.mu.TryLock() {
			a.mu.Unlock()
			if dumped {
				log.Printf("watchdog: UI responsive again after %s", time.Since(stuckSince).Round(time.Second))
			}
			stuckSince, dumped = time.Time{}, false
			continue
		}
		if stuckSince.IsZero() {
			stuckSince = time.Now()
		}
		if !dumped && time.Since(stuckSince) >= limit {
			dumped = true
			buf := make([]byte, 4<<20)
			n := runtime.Stack(buf, true)
			fmt.Fprintf(os.Stderr, "\n===== watchdog: app lock busy for %s; all goroutines (%s) =====\n%s\n===== end of dump =====\n",
				time.Since(stuckSince).Round(time.Second), time.Now().Format(time.RFC3339), buf[:n])
		}
	}
}

// dumpOnSignal writes every goroutine's stack to the log on SIGUSR1, without
// exiting: `kill -USR1 $(pidof ccdesk)` captures a freeze for a bug report.
func dumpOnSignal() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGUSR1)
	for range c {
		buf := make([]byte, 4<<20)
		n := runtime.Stack(buf, true)
		fmt.Fprintf(os.Stderr, "\n===== SIGUSR1: all goroutines (%s) =====\n%s\n===== end of dump =====\n",
			time.Now().Format(time.RFC3339), buf[:n])
	}
}
