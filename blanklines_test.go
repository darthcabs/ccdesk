package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"gioui.org/io/key"
)

// Blank lines have to count as text: when they didn't, Shift+Enter seemed to do
// nothing after one, and select all left as many characters as there were.
func TestBlankLinesInMessageBox(t *testing.T) {
	g := newPaneRig(t)
	ed := &g.u.editor
	g.r.Source().Execute(key.FocusCmd{Tag: ed})
	g.frame()
	press := func(n key.Name, m key.Modifiers) {
		g.r.Queue(key.Event{Name: n, Modifiers: m, State: key.Press}, key.Event{Name: n, Modifiers: m, State: key.Release})
		g.frame()
	}
	for _, text := range []string{"", "\n", "a", "a\n", "a\n\n\nb", "a 🤢\n\n🤢 \n\n", strings.Repeat("a paragraph\n\n", 500), "a\r\n\r\nb\r\n"} {
		ed.SetText("")
		ed.Insert(text)
		g.frame()
		press(key.NameReturn, key.ModShift)
		press(key.NameReturn, key.ModShift)
		if got := ed.Text(); got != text+"\n\n" {
			t.Errorf("%.20q: two Shift+Enter gave %.40q", text, got)
		}
		n := utf8.RuneCountInString(ed.Text())
		if start, end := ed.Selection(); ed.Len() != n || start != n || end != n {
			t.Errorf("%.20q: %d characters, but length %d and cursor at %d", text, n, ed.Len(), start)
		}
		press("A", key.ModShortcut)
		press(key.NameDeleteForward, 0)
		if ed.Text() != "" {
			t.Errorf("%.20q: select all and delete left %.40q", text, ed.Text())
		}
	}
}

func TestBlankLineHeight(t *testing.T) {
	g := newPaneRig(t)
	ed := &g.u.editor
	height := func(text string) int {
		ed.SetText(text)
		g.frame()
		g.frame()
		return g.u.editorH
	}
	one, two, three := height("a"), height("a\nb"), height("a\nb\nc")
	if blank := height("a\n\nc"); blank != three || two <= one {
		t.Errorf("a blank line makes the box %d high, text %d (one line %d, two %d)", blank, three, one, two)
	}
}
