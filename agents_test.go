package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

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
	if c := d.config("~/.claude-work"); c.ConfigDir != "" || c.Agent != agentAntigravity {
		t.Fatalf("agy config = %+v", c)
	}
	d = &acctDraft{agent: agentClaude, name: newEditor("Work"), dir: newEditor(""), defaultDir: newEditor("")}
	if c := d.config("~/.claude-work"); c.Agent != "" || c.ConfigDir != "~/.claude-work" {
		t.Fatalf("claude config = %+v", c)
	}
}

func TestAgyPlan(t *testing.T) {
	for in, want := range map[string]string{
		`{"antigravity":{"tier":{"name":"Antigravity Starter Quota","id":"g1-plus-tier"}}}`:    "Google AI Plus",
		`{"antigravity":{"tier":{"name":"Antigravity Starter Quota","id":"free-tier"}}}`:       "Free",
		`{"antigravity":{"tier":{"name":"X","id":"g1-ultra-lite-tier"}}}`:                      "Google AI Ultra",
		`{"antigravity":{"tier":{"name":"Team Premium","id":"ws-gemini-teams-premium-tier"}}}`: "Team Premium",
		`{"claudeCode":{}}`: "",
	} {
		var m agyTier
		if err := json.Unmarshal([]byte(in), &m); err != nil || m.plan() != want {
			t.Errorf("%s: %q (%v), want %q", in, m.plan(), err, want)
		}
	}
}

func TestAccountLabels(t *testing.T) {
	cfgs := []AccountConfig{{Name: "Personal"}, {Name: "Work"}, {Name: "Antigravity", Agent: agentAntigravity}, {Name: "Side job", Type: "Enterprise"}}
	app := &App{}
	label := func(n int) (out []string) {
		app.accounts = nil
		for i := range cfgs[:n] {
			app.accounts = append(app.accounts, &Account{Cfg: &cfgs[i]})
		}
		for _, a := range app.accounts {
			out = append(out, app.who(a))
		}
		return
	}
	for n, want := range map[int]string{
		1: "[Claude]",
		3: "[Claude (Personal) Claude (Enterprise) Antigravity (Personal)]",
		4: "[Claude (Personal) Claude (Work) Antigravity (Personal) Claude (Side job)]", // two Enterprise: by name
	} {
		if got := fmt.Sprint(label(n)); got != want {
			t.Errorf("%d accounts: %s, want %s", n, got, want)
		}
	}
}

func TestSuggestName(t *testing.T) {
	u := &UI{app: &App{accounts: []*Account{{Cfg: &AccountConfig{Name: "Personal"}}}}}
	u.openAccounts()
	u.addAccountDraft()
	sc, d := &u.accts, u.accts.drafts[1]
	check := func(want string) {
		t.Helper()
		if d.name.Text() != want {
			t.Fatalf("name %q, want %q", d.name.Text(), want)
		}
	}
	check("Work")
	d.kind.Value = kindPersonal
	sc.suggestName(d)
	check("Personal 2")
	d.agent = agentAntigravity
	sc.suggestName(d)
	check("Antigravity")
	d.name.SetText("Mine")
	d.agent = agentClaude
	sc.suggestName(d)
	check("Mine")
}
