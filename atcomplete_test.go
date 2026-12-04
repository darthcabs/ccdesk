package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestAtQuery(t *testing.T) {
	cases := []struct {
		text  string
		caret int
		q     string
		ok    bool
	}{
		{"look at @src/ma", 15, "src/ma", true},
		{"@", 1, "", true},
		{"mail me@example.com", 19, "", false}, // not a mention
		{"@a b", 4, "", false},                 // space after the mention
	}
	for _, c := range cases {
		_, q, ok := atQuery(c.text, c.caret)
		if ok != c.ok || q != c.q {
			t.Errorf("atQuery(%q,%d) = %q,%v; want %q,%v", c.text, c.caret, q, ok, c.q, c.ok)
		}
	}
}

func TestAtScoreOrder(t *testing.T) {
	if !(atScore("main.go", "ma") < atScore("cmd/main.go", "ma")) {
		t.Error("path prefix should beat basename prefix")
	}
	if atScore("model.go", "mgo") != -1 && atScore("main.go", "mgo") == -1 {
		t.Error("subsequence match failed")
	}
	if atScore("ccdesk/third_party/gio/LICENSE", "ccdesk/atc") != -1 {
		t.Error("loose match on a path query")
	}
	if atScore("ui.go", "zzz") != -1 {
		t.Error("non-match matched")
	}
}

func TestBuildIndexGit(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"a.go", "pkg/b.go", "node_modules/x.js", "ignored.log"} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755)
		os.WriteFile(filepath.Join(root, f), []byte("x"), 0o644)
	}
	os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.log\nnode_modules/\n"), 0o644)
	if exec.Command("git", "-C", root, "init", "-q").Run() != nil {
		t.Skip("git not available")
	}
	got := buildIndex(root)
	for _, want := range []string{"a.go", "pkg/b.go", "pkg/", ".gitignore"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %q in %v", want, got)
		}
	}
	for _, bad := range []string{"ignored.log", "node_modules/x.js"} {
		if slices.Contains(got, bad) {
			t.Errorf("ignored file %q indexed", bad)
		}
	}
}
