package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestGrokAccount(t *testing.T) {
	fakeHome(t)
	draft := func(name string) *acctDraft {
		return &acctDraft{agent: agentGrok, name: newEditor(name), dir: newEditor(""), defaultDir: newEditor("")}
	}
	a, b := draft("Grok"), draft("Grok Work")
	sc := &accountsScreen{drafts: []*acctDraft{a, b}}
	if c := a.config(sc.newDir(a)); c.ConfigDir != "" || c.credentials() != filepath.Join(home(), ".grok", "auth.json") {
		t.Errorf("first Grok account: %+v", c)
	}
	if c := b.config(sc.newDir(b)); c.ConfigDir != "~/.grok-grok-work" {
		t.Errorf("second Grok account: %+v", c)
	}
}

func TestGrokUpdates(t *testing.T) {
	s := newSession(&Account{Cfg: &AccountConfig{Agent: agentGrok}}, "id", "/", "t")
	for _, u := range []string{
		`{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"The user sent a message while you were working:\n<user_query>\nhi there\n</user_query>\nIf the user is asking"}}`,
		`{"sessionUpdate":"tool_call","toolCallId":"x","title":"run_terminal_command","rawInput":{"command":"echo hi; exit 3"}}`,
		"{\"sessionUpdate\":\"tool_call_update\",\"toolCallId\":\"x\",\"title\":\"Execute `echo hi; exit 3`\",\"rawInput\":{\"variant\":\"Bash\",\"command\":\"echo hi; exit 3\"}}",
		`{"sessionUpdate":"tool_call_update","toolCallId":"x","status":"completed","content":[{"type":"content","content":{"type":"text","text":"hi\n"}}],"rawOutput":{"type":"Bash","output":[104],"exit_code":3}}`,
		"{\"sessionUpdate\":\"tool_call\",\"toolCallId\":\"y\",\"title\":\"Read `/a/b`\",\"rawInput\":{\"variant\":\"ReadFile\",\"target_file\":\"/a/b\"}}",
		`{"sessionUpdate":"config_option_update","configOptions":[{"id":"model"}]}`,
	} {
		var up sessionUpdate
		if err := json.Unmarshal([]byte(u), &up); err != nil {
			t.Fatal(err)
		}
		s.applyUpdate(&up)
	}
	if s.Items[0].Text != "hi there" {
		t.Errorf("message sent mid-turn: %q", s.Items[0].Text)
	}
	if x := s.byTool["x"]; x.Title != "echo hi; exit 3" || x.Input != "$ echo hi; exit 3" || x.Output != "hi\n(exit code 3)" {
		t.Errorf("command: %q %q %q", x.Title, x.Input, x.Output)
	}
	if y := s.byTool["y"]; y.Title != "Read /a/b" || y.Input != "/a/b" {
		t.Errorf("read: %q %q", y.Title, y.Input)
	}
	if len(s.Config) != 2 || s.Config[0].ID != "mode" || s.Config[0].CurrentValue != grokDefault {
		t.Errorf("menus: %+v", s.Config)
	}
	s.grokPerm = grokAuto
	s.applyUpdate(&sessionUpdate{SessionUpdate: "current_mode_update", CurrentModeID: "plan"})
	if s.ModeID != grokPlan {
		t.Error("plan mode not shown")
	}
	s.applyUpdate(&sessionUpdate{SessionUpdate: "current_mode_update", CurrentModeID: "default"})
	if s.Config[0].CurrentValue != grokAuto {
		t.Error("leaving plan mode should show the permission mode again")
	}
}

func TestGrokUsage(t *testing.T) {
	for in, want := range map[string]float64{`"creditUsagePercent":42.5,`: 42.5, ``: 0} {
		var b grokBilling
		if err := json.Unmarshal([]byte(`{"config":{`+in+`"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","end":"2027-01-06T15:54:49+00:00"}}}`), &b); err != nil {
			t.Fatal(err)
		}
		if m, ok := ringMeter(b.pools()); !ok || m.Label != "Weekly limit" || *m.UsedPercent != want {
			t.Errorf("%s: %+v %v", in, m, ok)
		}
	}
	if (grokBilling{}).pools() != nil {
		t.Error("no period should mean no meter")
	}
}
