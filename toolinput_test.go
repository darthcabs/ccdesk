package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestToolInput(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{`{"CommandLine":"uname -s","WaitMsBeforeAsync":5000,"toolSummary":"Print kernel name"}`, "$ uname -s\nPrint kernel name"},
		{`{"CommandLine":"rm x","Elevated":true}`, "$ rm x\nElevated: true"}, // unknown arguments stay visible
		{`{"Path":"/etc/hosts","StartLine":1,"EndLine":650}`, "/etc/hosts  lines 1–650"},
		{`{"Path":"/etc/hosts"}`, "/etc/hosts"},
		{`{"Action":"status","TaskId":"a/task-60"}`, "Action: status\nTaskId: a/task-60"},
		{`{"command":"ls"}`, "$ ls"},
	} {
		if got := formatToolInput(json.RawMessage(c.raw)); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.raw, got, c.want)
		}
	}
}

func TestPermText(t *testing.T) {
	in, diff := permText("uname -s", json.RawMessage(`{"CommandLine":"uname -s","toolSummary":"Print kernel name"}`), nil)
	if in != "Print kernel name" || diff != "" {
		t.Errorf("command: %q %q", in, diff)
	}
	if in, _ = permText("uname", json.RawMessage(`{"command":"uname -s"}`), nil); in != "$ uname -s" {
		t.Errorf("a title that is only part of the command must not hide it: %q", in)
	}
	one := `[{"Target":"a","Replacement":"b"},{"Target":"c","Replacement":"d"}]`
	quoted, _ := json.Marshal(one)
	for _, edits := range []string{one, string(quoted)} {
		in, diff = permText("File x", json.RawMessage(`{"Path":"/x","Force":true,"Edits":`+edits+`}`), nil)
		if in != "Force: true" || diff != "/x\n- a\n+ b\n  …\n- c\n+ d" {
			t.Errorf("edits: %q %q", in, diff)
		}
	}
	in, diff = permText("File x", json.RawMessage(`{"Path":"/x","Edits":[{"Delete":"all"}]}`), nil)
	if diff != "" || !strings.Contains(in, "Delete") {
		t.Errorf("an edit that isn't understood must show its arguments: %q %q", in, diff)
	}
	in, diff = permText("Edit", json.RawMessage(`{"file_path":"/x"}`), json.RawMessage(`[{"type":"diff","path":"/x","oldText":"a","newText":"b"}]`))
	if in != "" || diff != "/x\n- a\n+ b" {
		t.Errorf("sent diff: %q %q", in, diff)
	}
}
