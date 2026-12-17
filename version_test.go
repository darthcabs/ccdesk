package main

import "testing"

func TestShortVersion(t *testing.T) {
	defer func(v string) { version = v }(version)
	for in, want := range map[string]string{
		"v0.3.0":                   "v0.3.0",
		"v0.3.0-dirty":             "v0.3.0",
		"v0.3.0-2-gbd0b1b2":        "v0.3.0-2",
		"v0.3.0-12-gbd0b1b2-dirty": "v0.3.0-12",
		"bd0b1b2":                  "dev",
		"dev":                      "dev",
	} {
		version = in
		if got := shortVersion(); got != want {
			t.Errorf("shortVersion() with %q = %q, want %q", in, got, want)
		}
	}
}
