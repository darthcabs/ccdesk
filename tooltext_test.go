package main

import "testing"

func TestTruncLines(t *testing.T) {
	if got := truncLines("a\n+ \t\tb", 5); got != "a\n+         b" {
		t.Fatalf("tabs must be expanded, fonts draw them as boxes: %q", got)
	}
	if got := truncLines("a\nb\nc", 2); got != "a\nb\n… 1 more lines" {
		t.Fatalf("got %q", got)
	}
}
