package main

import (
	"encoding/json"
	"testing"
)

func TestCompaction(t *testing.T) {
	s := &Session{byTool: map[string]*Item{}, Busy: true}
	send := func(js string) {
		var u sessionUpdate
		if err := json.Unmarshal([]byte(js), &u); err != nil {
			t.Fatal(err)
		}
		s.applyUpdate(&u)
	}
	send(`{"sessionUpdate":"compaction_update","compactionId":"a","status":"in_progress"}`)
	if len(s.Items) != 1 || s.Items[0].Kind != KCompact || compactTitle(s.Items[0].Status) != "Compacting conversation…" {
		t.Fatalf("start: %+v", s.Items)
	}
	send(`{"sessionUpdate":"compaction_update","compactionId":"a","status":"completed","summary":[{"type":"text","text":"1. Request"}]}`)
	send(`{"sessionUpdate":"compaction_update","compactionId":"a","status":"completed"}`)
	if it := s.Items[0]; len(s.Items) != 1 || it.Text != "1. Request" || it.Status != "completed" || it.expanded {
		t.Fatalf("end: %+v", s.Items)
	}
	send(`{"sessionUpdate":"compaction_update","compactionId":"b","status":"failed","error":"too long"}`)
	if len(s.Items) != 2 || s.Items[1].Text != "too long" {
		t.Fatalf("failure: %+v", s.Items)
	}
}
