package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRateLimitText(t *testing.T) {
	data := `{"errorKind":"rate_limit","rateLimit":{"status":"rejected","resetsAt":1797466200,"rateLimitType":"five_hour","overageStatus":"rejected","overageDisabledReason":"out_of_credits","isUsingOverage":false,"unifiedWindows":{"five_hour":{"utilization":1,"resetsAt":1797466200,"status":"rejected","surpassedThreshold":1},"seven_day":{"utilization":0.34,"resetsAt":1797494400,"status":"allowed"}}}}`
	err := &rpcError{Code: -32603, Message: "Internal error: You've hit your 5-hour limit · resets 9:10pm (America/Sao_Paulo)", Data: json.RawMessage(data)}
	reset := time.Unix(1797466200, 0).Local()
	now := reset.Add(-(2*time.Hour + 13*time.Minute))
	got, ok := rateLimitText(err, now)
	if !ok {
		t.Fatal("not recognized as a rate limit")
	}
	want := "You've hit your 5-hour limit. It resets at " + reset.Format("15:04") +
		" (in 2 h 13 min). Weekly limit: 34% used. Extra usage is out of credits."
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	// also when wrapped
	if _, ok := rateLimitText(errors.Join(errors.New("x"), err), now); !ok {
		t.Error("wrapped error not recognized")
	}
}

func TestOtherErrorsUnchanged(t *testing.T) {
	err := &rpcError{Code: -32603, Message: "Internal error", Data: json.RawMessage(`{"details":"boom"}`)}
	it := errorItem(err)
	if it.Kind != KError || !strings.Contains(it.Text, "boom") {
		t.Errorf("got %v %q", it.Kind, it.Text)
	}
	if _, ok := rateLimitText(errors.New("plain"), time.Now()); ok {
		t.Error("plain error recognized as rate limit")
	}
}

func TestResetTime(t *testing.T) {
	now := time.Date(2026, 12, 17, 18, 0, 0, 0, time.Local)
	for at, want := range map[time.Time]string{
		time.Date(2026, 12, 17, 21, 10, 0, 0, time.Local): "at 21:10",
		time.Date(2026, 12, 18, 9, 0, 0, 0, time.Local):   "tomorrow at 09:00",
		time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local):   "on Mon 21 Dec at 09:00",
	} {
		if got := resetTime(at, now); got != want {
			t.Errorf("resetTime(%v) = %q, want %q", at, got, want)
		}
	}
}
