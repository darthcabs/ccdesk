package main

// Plan usage (the 5-hour and weekly limits), shown as a ring in the header.
// The connector reports it through ACP's quota API: ccdesk asks for it once
// connected ("quota/status") and the connector pushes changes after each turn
// ("quota/status_update"). Each pool ("Plan usage", "Extra usage") holds
// meters with a percentage, a reset time and a status.

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"strings"
	"time"
)

// quotaDebug logs the quota traffic with CCDESK_DEBUG=1.
func quotaDebug(a *Account, format string, args ...any) {
	if os.Getenv("CCDESK_DEBUG") != "" {
		log.Printf("quota %s: "+format, append([]any{a.Cfg.Name}, args...)...)
	}
}

// meterSummary describes pools for the debug log: "five_hour=41.8 seven_day=3".
func meterSummary(pools []QuotaPool) string {
	var parts []string
	for _, m := range planMeters(pools) {
		parts = append(parts, fmt.Sprintf("%s=%.1f", m.MeterID, *m.UsedPercent))
	}
	return fmt.Sprintf("%d pools [%s]", len(pools), strings.Join(parts, " "))
}

type QuotaPool struct {
	PoolID      string       `json:"poolId"`
	Label       string       `json:"label"`
	Description string       `json:"description"`
	State       string       `json:"state"` // available, exhausted, unavailable
	Meters      []QuotaMeter `json:"meters"`
}

type QuotaMeter struct {
	MeterID     string   `json:"meterId"`
	Label       string   `json:"label"` // "5-hour limit", "Weekly limit", ...
	UsedPercent *float64 `json:"usedPercent"`
	ResetsAt    string   `json:"resetsAt"` // RFC 3339
	Status      string   `json:"status"`   // ok, warning, exceeded
}

// quotaWarnAt is the share at which the ring turns yellow even before the
// connector reports a warning.
const quotaWarnAt = 80

// setQuota stores pools from a quota/status response or update (app lock held).
func (a *Account) setQuota(pools []QuotaPool) {
	a.Quota = pools
	a.quotaAt = time.Now()
}

// fetchQuota asks the connector for current usage. The answer comes from a
// live lookup, so it's only repeated when the data is older than maxAge. An
// empty answer never counts as fresh: the connector can only read usage once
// a session is running, so the request at startup usually comes back empty.
// Takes the app lock; from code that already holds it (layout), use
// fetchQuotaLocked.
func (app *App) fetchQuota(a *Account, maxAge time.Duration) {
	app.mu.Lock()
	app.fetchQuotaLocked(a, maxAge)
	app.mu.Unlock()
}

// fetchQuotaLocked is fetchQuota for callers holding the app lock. The request
// itself runs on its own goroutine.
func (app *App) fetchQuotaLocked(a *Account, maxAge time.Duration) {
	c := a.client
	fresh := len(a.Quota) > 0 && time.Since(a.quotaAt) < maxAge || a.quotaFetching
	if c == nil || fresh {
		quotaDebug(a, "fetch skipped (client=%v fresh/fetching=%v)", c != nil, fresh)
		return
	}
	a.quotaFetching = true
	go func() {
		var res struct {
			Pools []QuotaPool `json:"pools"`
		}
		err := c.Call("quota/status", map[string]any{}, &res)
		quotaDebug(a, "quota/status -> %s, err=%v", meterSummary(res.Pools), err)
		app.mu.Lock()
		a.quotaFetching = false
		if err == nil && a.client == c {
			a.setQuota(res.Pools)
		}
		app.mu.Unlock()
		app.invalidate()
	}()
}

// onQuotaUpdate handles the connector's quota/status_update notification.
func (app *App) onQuotaUpdate(a *Account, params json.RawMessage) {
	var p struct {
		Pools []QuotaPool `json:"pools"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		quotaDebug(a, "bad quota/status_update: %v", err)
		return
	}
	quotaDebug(a, "quota/status_update -> %s", meterSummary(p.Pools))
	app.mu.Lock()
	a.setQuota(p.Pools)
	app.mu.Unlock()
	app.invalidate()
}

// planMeters are the plan pool's meters that have a percentage.
func planMeters(pools []QuotaPool) []QuotaMeter {
	var out []QuotaMeter
	for _, p := range pools {
		if p.PoolID != "plan" {
			continue
		}
		for _, m := range p.Meters {
			if m.UsedPercent != nil {
				out = append(out, m)
			}
		}
	}
	return out
}

// ringMeter is the meter the ring shows: the fullest one, which is the one
// that will stop you first.
func ringMeter(pools []QuotaPool) (QuotaMeter, bool) {
	var best QuotaMeter
	found := false
	for _, m := range planMeters(pools) {
		if !found || *m.UsedPercent > *best.UsedPercent || m.Status == "exceeded" && best.Status != "exceeded" {
			best, found = m, true
		}
	}
	return best, found
}

// level classifies a meter for coloring: 0 normal, 1 warning, 2 exceeded.
func (m QuotaMeter) level() int {
	switch {
	case m.Status == "exceeded" || m.UsedPercent != nil && *m.UsedPercent >= 100:
		return 2
	case m.Status == "warning" || m.UsedPercent != nil && *m.UsedPercent >= quotaWarnAt:
		return 1
	}
	return 0
}

// meterLine describes a meter for the popup:
// "5-hour limit: 63% used · resets at 21:10 (in 2 h 13 min)".
func meterLine(m QuotaMeter, now time.Time) string {
	label := m.Label
	if label == "" {
		label = limitName(m.MeterID)
		label = strings.ToUpper(label[:1]) + label[1:]
	}
	var b strings.Builder
	b.WriteString(label)
	if m.UsedPercent != nil {
		fmt.Fprintf(&b, ": %d%% used", int(math.Round(*m.UsedPercent)))
	}
	if at, err := time.Parse(time.RFC3339, m.ResetsAt); err == nil {
		at = at.Local()
		b.WriteString(" · resets ")
		b.WriteString(resetTime(at, now))
		if wait := at.Sub(now); wait > 0 {
			fmt.Fprintf(&b, " (in %s)", fmtWait(wait))
		}
	}
	return b.String()
}

// quotaLines are the popup's lines: every plan meter, then extra usage when
// the connector says something about it.
func quotaLines(pools []QuotaPool, now time.Time) []string {
	var lines []string
	for _, m := range planMeters(pools) {
		lines = append(lines, meterLine(m, now))
	}
	for _, p := range pools {
		if p.PoolID != "extra_usage" {
			continue
		}
		switch {
		case p.Description != "":
			lines = append(lines, "Extra usage: "+p.Description)
		case p.State == "exhausted":
			lines = append(lines, "Extra usage: out of credits")
		}
	}
	return lines
}
