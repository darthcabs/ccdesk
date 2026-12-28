package main

// A tool call's arguments as readable text. Every agent names them differently;
// what isn't recognized is listed as "name: value", never dropped, because the
// same text is shown when a tool asks for permission.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

func str(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// listArgs writes the arguments not in skip, one per line.
func listArgs(m map[string]any, skip ...string) string {
	var keys []string
	for k := range m {
		if !slices.Contains(skip, k) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	var out []string
	for _, k := range keys {
		var v string
		switch x := m[k].(type) {
		case nil:
			continue
		case string:
			v = x
		case float64, bool:
			b, _ := json.Marshal(x)
			v = string(b)
		default:
			b, _ := json.MarshalIndent(x, "", "  ")
			v = string(b)
		}
		if strings.Contains(v, "\n") {
			v = "\n" + v
		}
		out = append(out, k+": "+v)
	}
	return strings.Join(out, "\n")
}

func joinLines(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), "\n")
}

func formatToolInput(raw json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return formatRaw(raw)
	}
	if c, ok := m["command"].(string); ok {
		return "$ " + c
	}
	if c, ok := m["CommandLine"].(string); ok { // Antigravity
		return joinLines("$ "+c, str(m, "toolSummary"), listArgs(m, "CommandLine", "toolSummary", "WaitMsBeforeAsync"))
	}
	if p, ok := m["file_path"].(string); ok && len(m) <= 3 {
		return shortenHome(p)
	}
	if q, ok := m["pattern"].(string); ok {
		if p, ok := m["path"].(string); ok {
			return q + "  in " + shortenHome(p)
		}
		return q
	}
	if p, ok := m["Path"].(string); ok { // Antigravity
		p = shortenHome(p)
		from, ok1 := m["StartLine"].(float64)
		to, ok2 := m["EndLine"].(float64)
		if ok1 && ok2 {
			return joinLines(fmt.Sprintf("%s  lines %.0f–%.0f", p, from, to), listArgs(m, "Path", "StartLine", "EndLine"))
		}
		return joinLines(p, listArgs(m, "Path"))
	}
	return listArgs(m)
}

// editDiff builds a diff from an edit's arguments, for agents that ask for
// permission without sending one: a text and its replacement, or a list of them.
func editDiff(m map[string]any) string {
	path := str(m, "Path", "file_path")
	if path == "" {
		return ""
	}
	pair := func(m map[string]any) string {
		old, ok1 := m["Target"].(string)
		repl, ok2 := m["Replacement"].(string)
		if !ok1 || !ok2 {
			old, ok1 = m["old_string"].(string)
			repl, ok2 = m["new_string"].(string)
		}
		if !ok1 || !ok2 {
			return ""
		}
		return strings.TrimRight(lineDiff(old, repl), "\n")
	}
	if d := pair(m); d != "" {
		return shortenHome(path) + "\n" + d
	}
	edits, _ := m["Edits"].([]any)
	if s, ok := m["Edits"].(string); ok { // the list may itself be JSON in a string
		json.Unmarshal([]byte(s), &edits)
	}
	var parts []string
	for _, e := range edits {
		em, _ := e.(map[string]any)
		d := pair(em)
		if d == "" {
			return "" // not understood: show the arguments instead
		}
		parts = append(parts, d)
	}
	if len(parts) == 0 {
		return ""
	}
	return shortenHome(path) + "\n" + strings.Join(parts, "\n  …\n")
}

// permText is what a permission card shows below its title: the arguments, and
// for an edit its diff plus any arguments the diff doesn't show.
func permText(title string, raw, content json.RawMessage) (input, diff string) {
	var m map[string]any
	json.Unmarshal(raw, &m)
	var tcs []toolContent
	json.Unmarshal(content, &tcs)
	var diffs []string
	for _, tc := range tcs {
		if tc.Type == "diff" {
			old := ""
			if tc.OldText != nil {
				old = *tc.OldText
			}
			diffs = append(diffs, shortenHome(tc.Path)+"\n"+strings.TrimRight(lineDiff(old, tc.NewText), "\n"))
		}
	}
	shown := []string{"Path", "Target", "Replacement", "Edits", "toolSummary", "file_path", "old_string", "new_string"}
	diff = strings.Join(diffs, "\n")
	if diff == "" {
		diff = editDiff(m)
	} else {
		shown = append(shown, "content") // a new file's text
	}
	if diff != "" {
		return listArgs(m, shown...), diff
	}
	input = formatToolInput(raw)
	// a command is usually the card's title already
	if rest, ok := strings.CutPrefix(input, "$ "+title); ok && (rest == "" || rest[0] == '\n') {
		input = strings.TrimPrefix(rest, "\n")
	}
	return input, diff
}
