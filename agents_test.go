package main

import "testing"

func TestAgyPools(t *testing.T) {
	out := []byte(`{"conversation_id":"","status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.9684,"reset_time":"2027-01-04T19:06:05Z"}]}]}}}`)
	pools, err := agyPools(out)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := ringMeter(pools)
	if !ok || m.Label != "Weekly limit" || m.ResetsAt != "2027-01-04T19:06:05Z" || m.level() != 0 {
		t.Fatalf("meter = %+v ok=%v", m, ok)
	}
	if got := *m.UsedPercent; got < 3.1 || got > 3.2 {
		t.Fatalf("used = %v, want ~3.16", got)
	}
	out = []byte(`{"status":"SUCCESS","command":{"data":{"groups":[{"name":"G","buckets":[{"id":"w","window":"weekly","remaining_fraction":0}]}]}}}`)
	pools, _ = agyPools(out)
	if m, _ := ringMeter(pools); m.level() != 2 || pools[0].State != "exhausted" {
		t.Fatalf("exhausted meter = %+v", m)
	}
}

func TestAgentConfig(t *testing.T) {
	if (AccountConfig{}).isAgy() || !(AccountConfig{Agent: "Antigravity"}).isAgy() {
		t.Fatal("agent parsing")
	}
	d := &acctDraft{agent: agentAntigravity, name: newEditor("Gemini"), dir: newEditor("~/.claude-x"), defaultDir: newEditor("")}
	if c := d.config(); c.ConfigDir != "" || c.Agent != agentAntigravity {
		t.Fatalf("agy config = %+v", c)
	}
	d = &acctDraft{agent: agentClaude, name: newEditor("Work"), dir: newEditor(""), defaultDir: newEditor("")}
	if c := d.config(); c.Agent != "" || c.ConfigDir != "~/.claude-work" {
		t.Fatalf("claude config = %+v", c)
	}
}
