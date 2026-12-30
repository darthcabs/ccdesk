package main

// The agents folder beside ccdesk.exe (Windows): one subfolder per agent with
// its connector and programs, so nothing needs installing.
//
//	agents\claude       claude-agent-acp.exe, claude.exe
//	agents\codex        codex-acp\, node.exe, and Codex's own package (bin\codex.exe, ...)
//	agents\antigravity  agy.exe
//	agents\grok         grok.exe

import (
	"os"
	"path/filepath"
	"strings"
)

// bundledPath resolves a connector's relative path: inside an agent's folder
// under root if it's there, else in root itself (the layout up to v0.4.7).
func bundledPath(root, p string) string {
	for _, agent := range agentIDs {
		in := filepath.Join(root, "agents", agent, p)
		if st, err := os.Stat(in); err == nil && !st.IsDir() {
			return in
		}
	}
	return filepath.Join(root, p)
}

// withBundledAgents appends the folders holding agy, codex, grok and node to a PATH
// value, if they exist under root. They go last so that programs the user
// installed win, both for ccdesk and for the commands agents run.
func withBundledAgents(path, root string) string {
	sep := string(os.PathListSeparator)
	for _, d := range []string{
		filepath.Join(agentCodex, "bin"), // codex
		agentCodex,                       // node
		agentAntigravity,                 // agy
		agentGrok,                        // grok
	} {
		dir := filepath.Join(root, "agents", d)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		if path = strings.TrimRight(path, sep); path != "" {
			path += sep
		}
		path += dir
	}
	return path
}
