package main

import (
	"regexp"
	"runtime/debug"
)

// version is set at build time by the Makefile (-X main.version=$(git describe)):
// "v0.3.0" for a release, "v0.3.0-2-gbd0b1b2" for a later commit, with
// "-dirty" when built from uncommitted changes.
var version string

// shortVersion is the version shown in the sidebar: the release, plus how many
// commits came after it ("v0.3.0", "v0.3.0-2"), without the commit hash or
// "-dirty". Builds made without the Makefile show "dev".
func shortVersion() string {
	v := appVersion()
	if m := describeRe.FindStringSubmatch(v); m != nil {
		return m[1]
	}
	return "dev"
}

// describeRe matches git describe output: v0.3.0, v0.3.0-2-gabc1234, ...-dirty.
var describeRe = regexp.MustCompile(`^(v\d+\.\d+\.\d+(?:-\d+)?)(?:-g[0-9a-f]+)?(?:-dirty)?$`)

// appVersion is the full build version. Builds made without the Makefile fall
// back to the commit Go records in the binary, or "dev".
func appVersion() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	switch {
	case rev == "":
		return "dev"
	case dirty:
		return "dev-" + rev + "-dirty"
	}
	return "dev-" + rev
}
