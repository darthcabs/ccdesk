package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// pools as the connector (v0.118.1) reports them
const quotaJSON = `{"pools": [{"poolId": "plan", "label": "Plan usage", "url": "https://claude.ai/settings/usage", "state": "available", "meters": [{"meterId": "five_hour", "label": "5-hour limit", "usedPercent": 20.1, "window": "PT5H", "resetsAt": "2026-12-17T17:40:00.000Z"}, {"meterId": "seven_day", "label": "Weekly limit", "usedPercent": 1.7, "window": "P7D", "resetsAt": "2026-12-24T08:00:00.000Z"}]}, {"poolId": "extra_usage", "label": "Extra usage", "state": "unavailable", "meters": []}]}`

func TestQuotaRingAndLines(t *testing.T) {
	var p struct{ Pools []QuotaPool }
	if err := json.Unmarshal([]byte(quotaJSON), &p); err != nil {
		t.Fatal(err)
	}
	m, ok := ringMeter(p.Pools)
	if !ok || m.MeterID != "five_hour" || m.level() != 0 {
		t.Fatalf("ring meter = %+v, %v", m, ok)
	}
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC).Local()
	lines := quotaLines(p.Pools, now)
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "5-hour limit: 20% used · resets ") || !strings.HasPrefix(lines[1], "Weekly limit: 2% used · resets ") {
		t.Errorf("lines = %q", lines)
	}
	// warning and exceeded colors
	pct := func(v float64) *float64 { return &v }
	if (QuotaMeter{UsedPercent: pct(85)}).level() != 1 || (QuotaMeter{UsedPercent: pct(40), Status: "warning"}).level() != 1 {
		t.Error("warning level")
	}
	if (QuotaMeter{UsedPercent: pct(100)}).level() != 2 || (QuotaMeter{UsedPercent: pct(60), Status: "exceeded"}).level() != 2 {
		t.Error("exceeded level")
	}
	// the fullest meter wins, and an exceeded one beats a fuller-looking one
	pools := []QuotaPool{{PoolID: "plan", Meters: []QuotaMeter{
		{MeterID: "five_hour", UsedPercent: pct(30)},
		{MeterID: "seven_day", UsedPercent: pct(95)},
	}}}
	if m, _ := ringMeter(pools); m.MeterID != "seven_day" {
		t.Errorf("fullest meter: got %s", m.MeterID)
	}
	// nothing reported yet: no ring
	if _, ok := ringMeter(nil); ok {
		t.Error("ring without data")
	}
}

// The ring refreshes usage from layout, which holds the app lock: that path
// must not take the lock again (it froze the window when the ring was hovered).
func TestFetchQuotaLockedDoesNotLock(t *testing.T) {
	app := &App{}
	a := &Account{Cfg: &AccountConfig{Name: "Test"}}
	done := make(chan struct{})
	go func() {
		app.mu.Lock()
		app.fetchQuotaLocked(a, time.Minute)
		app.mu.Unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("fetchQuotaLocked blocked while the app lock was held")
	}
}
