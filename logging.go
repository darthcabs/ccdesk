package main

// ccdesk's own log (ccdesk.log in cacheDir()) and a freeze watchdog.
// Started from a launcher, ccdesk's stderr goes to /dev/null, so crashes and
// freezes left no trace. Now stderr (including Go panics and SIGQUIT dumps) is
// redirected to the log, and a watchdog dumps every goroutine if the UI stalls.

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const logMax = 2 << 20 // rotate at 2 MB (one previous log is kept as ccdesk.log.1)

func logPath() string { return filepath.Join(cacheDir(), "ccdesk.log") }

// openLog opens ccdesk.log for appending, rotating it first when it's too big.
func openLog() (*os.File, error) {
	p := logPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if st, err := os.Stat(p); err == nil && st.Size() > logMax {
		os.Rename(p, p+".1")
	}
	return os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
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

// dumpStacks writes every goroutine's stack to the log.
func dumpStacks(why string) {
	buf := make([]byte, 4<<20)
	n := runtime.Stack(buf, true)
	fmt.Fprintf(os.Stderr, "\n===== %s: all goroutines (%s) =====\n%s\n===== end of dump =====\n",
		why, time.Now().Format(time.RFC3339), buf[:n])
}
