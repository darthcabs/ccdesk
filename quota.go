package main

// Plan usage (the 5-hour and weekly limits), shown as a ring in the header.
// The connector reports it through ACP's quota API: ccdesk asks for it once
// connected ("quota/status") and the connector pushes changes after each turn
// ("quota/status_update"). Each pool ("Plan usage", "Extra usage") holds
// meters with a percentage, a reset time and a status. Pro and Max plans have
// the 5-hour and weekly limits; Enterprise seats have only a monthly spend
// limit under "Extra usage" (an amount in a currency, no reset time).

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
	for _, m := range meteredLimits(pools) {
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
	Used        *float64 `json:"used"`     // spend meters: amount used...
	Limit       *float64 `json:"limit"`    // ...of this limit...
	Unit        string   `json:"unit"`     // ...in this currency ("USD")
	ResetsAt    string   `json:"resetsAt"` // RFC 3339
	Status      string   `json:"status"`   // ok, warning, exceeded
	pool        string   // label of the pool it belongs to
	poolID      string   // "plan", "extra_usage"
}

// quotaWarnAt is the share at which the ring turns yellow even before the
// connector reports a warning.
const quotaWarnAt = 80

// setQuota stores pools from a quota/status response or update (app lock held).
func (a *Account) setQuota(pools []QuotaPool) {
	if a.Cfg.isCodex() {
		tidyCodexPools(pools)
	}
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
	if a.Cfg.isAgy() {
		app.fetchAgyQuota(a)
		return
	}
	if a.Cfg.isGrok() {
		app.fetchGrokQuota(a)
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

// meteredLimits lists the meters that have a percentage, the plan pool's
// first (5-hour, weekly), then the others (a monthly spend limit).
func meteredLimits(pools []QuotaPool) []QuotaMeter {
	var plan, other []QuotaMeter
	for _, p := range pools {
		label := p.Label
		if label == "" {
			label = "Usage"
		}
		for _, m := range p.Meters {
			if m.UsedPercent == nil {
				continue
			}
			m.pool, m.poolID = label, p.PoolID
			if p.PoolID == "plan" {
				plan = append(plan, m)
			} else {
				other = append(other, m)
			}
		}
	}
	return append(plan, other...)
}

// ringMeters are the meters the ring chooses from: the plan's limits when
// there are any (on Pro and Max, spending past them is optional), otherwise
// whatever is metered (on Enterprise, the monthly spend limit).
func ringMeters(pools []QuotaPool) []QuotaMeter {
	all := meteredLimits(pools)
	var plan []QuotaMeter
	for _, m := range all {
		if m.poolID == "plan" {
			plan = append(plan, m)
		}
	}
	if len(plan) > 0 {
		return plan
	}
	return all
}

// ringMeter is the meter the ring shows: the fullest one, which is the one
// that will stop you first.
func ringMeter(pools []QuotaPool) (QuotaMeter, bool) {
	var best QuotaMeter
	found := false
	for _, m := range ringMeters(pools) {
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

// money formats an amount: "$49.55", "$200", "12.30 EUR".
func money(v float64, unit string) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimSuffix(s, ".00")
	if unit == "USD" {
		return "$" + s
	}
	return strings.TrimSpace(s + " " + unit)
}

// meterLine describes a meter for the popup:
// "5-hour limit: 63% used · resets at 21:10 (in 2 h 13 min)",
// "Monthly spend limit: $49.55 of $200 (25%)".
func meterLine(m QuotaMeter, now time.Time) string {
	label := m.Label
	if label == "" {
		label = capitalize(limitName(m.MeterID))
	}
	var b strings.Builder
	b.WriteString(label)
	switch {
	case m.Used != nil && m.Limit != nil:
		fmt.Fprintf(&b, ": %s of %s", money(*m.Used, m.Unit), money(*m.Limit, m.Unit))
		if m.UsedPercent != nil {
			fmt.Fprintf(&b, " (%d%%)", int(math.Round(*m.UsedPercent)))
		}
	case m.UsedPercent != nil:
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

// quotaTitle is the popup's title: the label of the pool the ring shows.
func quotaTitle(pools []QuotaPool) string {
	if m, ok := ringMeter(pools); ok {
		return m.pool
	}
	return "Usage"
}

// quotaLines are the popup's lines: every metered limit (plan limits first),
// then what the connector says about extra usage when it has no meter.
func quotaLines(pools []QuotaPool, now time.Time) []string {
	var lines []string
	for _, m := range meteredLimits(pools) {
		lines = append(lines, meterLine(m, now))
	}
	for _, p := range pools {
		if p.PoolID != "extra_usage" || len(p.Meters) > 0 {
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
