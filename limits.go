package main

// Friendlier text for errors the connector reports with structured data,
// starting with usage limits. Claude Code sends, e.g.:
//   message "Internal error: You've hit your 5-hour limit · resets 9:10pm (America/Sao_Paulo)"
//   data    {"errorKind":"rate_limit","rateLimit":{"rateLimitType":"five_hour","resetsAt":1797466200,
//            "overageStatus":"rejected","overageDisabledReason":"out_of_credits",
//            "unifiedWindows":{"seven_day":{"utilization":0.34,...}}}}

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type rateLimitData struct {
	ErrorKind string `json:"errorKind"`
	RateLimit struct {
		Type                  string `json:"rateLimitType"`
		ResetsAt              int64  `json:"resetsAt"`
		OverageStatus         string `json:"overageStatus"`
		OverageDisabledReason string `json:"overageDisabledReason"`
		Windows               map[string]struct {
			Utilization float64 `json:"utilization"`
			ResetsAt    int64   `json:"resetsAt"`
			Status      string  `json:"status"`
		} `json:"unifiedWindows"`
	} `json:"rateLimit"`
}

// limitNames are how the limit windows are called in the message.
var limitNames = map[string]string{
	"five_hour":        "5-hour limit",
	"seven_day":        "weekly limit",
	"seven_day_opus":   "weekly Opus limit",
	"seven_day_sonnet": "weekly Sonnet limit",
}

func limitName(t string) string {
	if n, ok := limitNames[t]; ok {
		return n
	}
	if t == "" {
		return "usage limit"
	}
	return strings.ReplaceAll(t, "_", " ") + " limit"
}

// errorItem turns an error from the connector into a transcript item: a
// readable notice for usage limits, the error text otherwise.
func errorItem(err error) *Item {
	if text, ok := rateLimitText(err, time.Now()); ok {
		return &Item{Kind: KLimit, Text: text}
	}
	return &Item{Kind: KError, Text: err.Error()}
}

// rateLimitText describes a rate-limit error: which limit, when it resets,
// and how much of the other windows is used.
func rateLimitText(err error, now time.Time) (string, bool) {
	var re *rpcError
	if !errors.As(err, &re) || len(re.Data) == 0 {
		return "", false
	}
	var d rateLimitData
	if json.Unmarshal(re.Data, &d) != nil || d.ErrorKind != "rate_limit" {
		return "", false
	}
	rl := d.RateLimit
	var b strings.Builder
	fmt.Fprintf(&b, "You've hit your %s.", limitName(rl.Type))
	if rl.ResetsAt > 0 {
		at := time.Unix(rl.ResetsAt, 0).Local()
		fmt.Fprintf(&b, " It resets %s", resetTime(at, now))
		if wait := at.Sub(now); wait > 0 {
			fmt.Fprintf(&b, " (in %s)", fmtWait(wait))
		}
		b.WriteString(".")
	}
	// the other windows that still have room, e.g. "Weekly limit: 34% used."
	for _, t := range []string{"five_hour", "seven_day", "seven_day_opus", "seven_day_sonnet"} {
		w, ok := rl.Windows[t]
		if !ok || t == rl.Type || w.Status == "rejected" {
			continue
		}
		name := limitName(t)
		fmt.Fprintf(&b, " %s%s: %d%% used.", strings.ToUpper(name[:1]), name[1:], int(math.Round(w.Utilization*100)))
	}
	if rl.OverageStatus == "rejected" && rl.OverageDisabledReason == "out_of_credits" {
		b.WriteString(" Extra usage is out of credits.")
	}
	return b.String(), true
}

// resetTime says when a limit resets: "at 21:10", "tomorrow at 09:00" or "on Mon 21 Dec at 09:00".
func resetTime(at, now time.Time) string {
	y1, m1, d1 := at.Date()
	y2, m2, d2 := now.Date()
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }
	switch days := int(day(y1, m1, d1).Sub(day(y2, m2, d2)).Hours() / 24); days {
	case 0:
		return "at " + at.Format("15:04")
	case 1:
		return "tomorrow at " + at.Format("15:04")
	default:
		return "on " + at.Format("Mon 2 Jan") + " at " + at.Format("15:04")
	}
}

// fmtWait formats a wait as "2 h 13 min", "45 min" or "less than a minute".
func fmtWait(d time.Duration) string {
	m := int(d.Round(time.Minute).Minutes())
	switch {
	case m < 1:
		return "less than a minute"
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m < 48*60:
		return fmt.Sprintf("%d h %d min", m/60, m%60)
	default:
		return fmt.Sprintf("%d days", m/(24*60))
	}
}
