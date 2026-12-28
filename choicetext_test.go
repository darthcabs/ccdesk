package main

import "testing"

func TestDefaultModelName(t *testing.T) {
	o := ConfigOption{ID: "model", CurrentValue: "default", Options: []ConfigChoice{
		{Value: "default", Name: "Default (recommended)", Description: "Opus 5.6"},
		{Value: "opus", Name: "Opus 5.6", Description: "For complex work"},
	}}
	for desc, want := range map[string]string{
		"Opus 5.6":                       "Opus 5.6 (recommended)",
		"Opus 5.6 · Best for most tasks": "Opus 5.6 (recommended)",
		"Use the default model":          "Default (recommended)", // names no model
		"":                               "Default (recommended)",
	} {
		o.Options[0].Description = desc
		if got := o.currentName(); got != want {
			t.Errorf("%q: got %q, want %q", desc, got, want)
		}
	}
	o.CurrentValue = "opus"
	if got := o.currentName(); got != "Opus 5.6" {
		t.Errorf("picked model: got %q", got)
	}
	e := ConfigOption{ID: "effort", CurrentValue: "default", Options: []ConfigChoice{{Value: "default", Name: "Default"}}}
	if got := e.currentName(); got != "Default" {
		t.Errorf("effort: got %q", got)
	}
}
