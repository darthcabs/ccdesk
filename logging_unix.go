//go:build !windows

package main

import (
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// setupLogging sends stderr and the log package to ccdesk.log, unless stderr is
// a terminal (running from a shell keeps output on screen).
func setupLogging() {
	if t, err := os.Readlink("/proc/self/fd/2"); err == nil && strings.HasPrefix(t, "/dev/pts/") {
		log.SetFlags(log.LstdFlags | log.Lmicroseconds)
		return
	}
	f, err := openLog()
	if err != nil {
		return
	}
	// fd 2 itself, so the Go runtime's own crash output lands here too.
	if err := unix.Dup2(int(f.Fd()), 2); err == nil {
		os.Stderr = os.NewFile(2, "/dev/stderr")
	}
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
}

// dumpOnSignal writes every goroutine's stack to the log on SIGUSR1, without
// exiting: `kill -USR1 $(pidof ccdesk)` captures a freeze for a bug report.
func dumpOnSignal() {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGUSR1)
	for range c {
		dumpStacks("SIGUSR1")
	}
}
