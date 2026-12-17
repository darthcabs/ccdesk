package main

import "testing"

func TestFindIn(t *testing.T) {
	got := findIn([]rune("Café cafe CAFÉ"), []rune("café"))
	want := [][2]int{{0, 4}, {10, 14}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("findIn = %v, want %v", got, want)
	}
	if n := len(findIn([]rune("aaaa"), []rune("aa"))); n != 2 {
		t.Errorf("overlapping matches: got %d, want 2", n)
	}
	if findIn([]rune("abc"), nil) != nil || findIn([]rune("ab"), []rune("abc")) != nil {
		t.Error("empty or too-long query should not match")
	}
}

// Match offsets must be the same numbering the selection uses, across blocks.
func TestFindOffsetsMatchSelection(t *testing.T) {
	var m msgText
	m.setSource("First paragraph.\n\nSecond one with **needle** in it.", false)
	ms := findIn(flatText(&m), []rune("needle"))
	if len(ms) != 1 {
		t.Fatalf("matches = %v", ms)
	}
	m.anchor, m.caret = ms[0][0], ms[0][1]
	if got := m.selectedText(); got != "needle" {
		t.Errorf("selected %q, want %q", got, "needle")
	}
}
