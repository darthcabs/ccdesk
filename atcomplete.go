package main

// @-mention path completion in the message box. Typing "@" lists files from the
// session's project folder (fuzzy, like the terminal); "@~/" and "@/" browse the
// filesystem. The chosen path is inserted as text ("@src/main.go"), which
// Claude Code treats the same way it does in the terminal.

import (
	"image"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/widget"
)

const (
	maxIndexed = 50000 // files indexed per project
	atShown    = 8     // suggestions shown
)

// fileIndex is a background-built list of a project's files and folders
// (relative, folders ending in "/").
type fileIndex struct {
	mu       sync.Mutex
	paths    []string
	built    time.Time
	building bool
}

var (
	indexesMu sync.Mutex
	indexes   = map[string]*fileIndex{}
)

// projectPaths returns the project's indexed paths, starting a (re)build in the
// background when there is none yet or it's older than 30 s. invalidate is
// called when a build finishes.
func projectPaths(root string, invalidate func()) []string {
	indexesMu.Lock()
	ix := indexes[root]
	if ix == nil {
		ix = &fileIndex{}
		indexes[root] = ix
	}
	indexesMu.Unlock()
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if !ix.building && time.Since(ix.built) > 30*time.Second {
		ix.building = true
		go func() {
			paths := buildIndex(root)
			ix.mu.Lock()
			ix.paths, ix.built, ix.building = paths, time.Now(), false
			ix.mu.Unlock()
			invalidate()
		}()
	}
	return ix.paths
}

var skipDirs = map[string]bool{"node_modules": true, "__pycache__": true, "target": true, ".venv": true, "venv": true}

func buildIndex(root string) []string {
	var files []string
	// In a git repo, follow .gitignore: tracked files plus untracked, non-ignored ones.
	git := exec.Command("git", "-C", root, "ls-files", "-co", "--exclude-standard", "-z")
	noConsole(git)
	if out, err := git.Output(); err == nil && len(out) > 0 {
		for f := range strings.SplitSeq(strings.TrimRight(string(out), "\x00"), "\x00") {
			if f != "" && len(files) < maxIndexed {
				files = append(files, f)
			}
		}
	} else {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || p == root {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if strings.HasPrefix(name, ".") || skipDirs[name] || strings.Count(filepath.ToSlash(p[len(root):]), "/") > 12 {
					return filepath.SkipDir
				}
				return nil
			}
			if len(files) >= maxIndexed {
				return filepath.SkipAll
			}
			if rel, err := filepath.Rel(root, p); err == nil {
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	// folders, so they can be completed too
	dirs := map[string]bool{}
	for _, f := range files {
		for d := path.Dir(f); d != "." && d != "/" && !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	for d := range dirs {
		files = append(files, d+"/")
	}
	return files
}

// atQuery finds an "@word" ending at the caret: it returns the rune index of
// the "@" and the text typed after it. It runs every frame, so it scans back
// from the caret instead of converting the whole prompt (which can be a
// multi-megabyte paste).
func atQuery(text string, caret int) (at int, q string, ok bool) {
	// byte offset of the caret
	end, n := 0, 0
	for end < len(text) && n < caret {
		_, sz := utf8.DecodeRuneInString(text[end:])
		end += sz
		n++
	}
	if n < caret {
		return 0, "", false
	}
	for j, i := end, caret-1; j > 0; i-- {
		r, sz := utf8.DecodeLastRuneInString(text[:j])
		j -= sz
		if r == '@' {
			if j > 0 {
				if prev, _ := utf8.DecodeLastRuneInString(text[:j]); !unicode.IsSpace(prev) {
					return 0, "", false // part of an email address or the like
				}
			}
			return i, text[j+sz : end], true
		}
		if unicode.IsSpace(r) {
			return 0, "", false
		}
	}
	return 0, "", false
}

// atScore ranks how well path matches q (lower is better; -1 = no match).
func atScore(path, q string) int {
	p, q := strings.ToLower(path), strings.ToLower(q)
	base := strings.ToLower(filepath.Base(strings.TrimSuffix(path, "/")))
	switch {
	case strings.HasPrefix(p, q):
		return 0
	case strings.HasPrefix(base, q):
		return 1
	case strings.Contains(base, q):
		return 2
	case strings.Contains(p, q):
		return 3
	}
	// subsequence ("mgo" matches "main.go"), but not once a path is being typed,
	// where it mostly matches noise deep in other folders
	if strings.Contains(q, "/") {
		return -1
	}
	j := 0
	for _, c := range p {
		if j < len(q) && c == rune(q[j]) {
			j++
		}
	}
	if j == len(q) {
		return 4
	}
	return -1
}

// atMatches lists completions for the @-query at the caret.
func (u *UI) atMatches(s *Session) []string {
	start, end := u.editor.Selection()
	if start != end {
		return nil
	}
	text := u.editor.Text()
	_, q, ok := atQuery(text, end)
	if !ok || text+"\x00"+q == u.atHidden {
		return nil
	}
	if isBrowsePath(q) {
		return browseDir(q)
	}
	root := s.CWD
	if root == "" {
		return nil
	}
	paths := projectPaths(root, u.app.invalidate)
	type cand struct {
		p     string
		score int
	}
	var cs []cand
	for _, p := range paths {
		if q == "" {
			// no query yet: just the top level
			if strings.Count(strings.TrimSuffix(p, "/"), "/") == 0 {
				cs = append(cs, cand{p, 0})
			}
			continue
		}
		if sc := atScore(p, q); sc >= 0 {
			cs = append(cs, cand{p, sc})
		}
	}
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].score != cs[j].score {
			return cs[i].score < cs[j].score
		}
		if len(cs[i].p) != len(cs[j].p) {
			return len(cs[i].p) < len(cs[j].p)
		}
		return cs[i].p < cs[j].p
	})
	var out []string
	for _, c := range cs {
		if len(out) == atShown {
			break
		}
		out = append(out, c.p)
	}
	return out
}

// isDirPath reports whether a completion is a folder (ends in a separator).
func isDirPath(p string) bool { return p != "" && strings.ContainsRune(pathSeps, rune(p[len(p)-1])) }

// browseDir completes an absolute or ~/ path from the filesystem. Folders get
// the separator the user typed last ("/" on Linux; "\" or "/" on Windows).
func browseDir(q string) []string {
	cut := strings.LastIndexAny(q, pathSeps) + 1
	dirPart, prefix := q[:cut], q[cut:]
	sep := "/"
	if cut > 0 {
		sep = q[cut-1 : cut]
	}
	ents, err := os.ReadDir(expandHome(dirPart))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(strings.ToLower(n), strings.ToLower(prefix)) || (strings.HasPrefix(n, ".") && !strings.HasPrefix(prefix, ".")) {
			continue
		}
		if e.IsDir() {
			n += sep
		}
		out = append(out, dirPart+n)
		if len(out) == atShown {
			break
		}
	}
	return out
}

// completeAt replaces the @-query at the caret with the chosen path. Folders
// keep the popup open for the next level; files end the mention with a space.
func (u *UI) completeAt(path string) {
	_, end := u.editor.Selection()
	at, _, ok := atQuery(u.editor.Text(), end)
	if !ok {
		return
	}
	ins := "@" + path
	if strings.ContainsAny(path, " \t") {
		ins = `@"` + path + `"`
	}
	if !isDirPath(path) {
		ins += " "
	}
	u.editor.SetCaret(at, end)
	u.editor.Insert(ins)
	u.atIdx = 0
}

// atKeys handles ↑ ↓ Tab Enter Esc while the @ popup is open (before the editor sees them).
func (u *UI) atKeys(gtx C, matches []string) {
	if len(matches) == 0 {
		u.atIdx = 0
		return
	}
	u.atIdx = min(u.atIdx, len(matches)-1)
	for len(u.atBtns) < len(matches) {
		u.atBtns = append(u.atBtns, new(widget.Clickable))
	}
	for i := range matches {
		if u.atBtns[i].Clicked(gtx) {
			u.completeAt(matches[i])
			gtx.Execute(key.FocusCmd{Tag: &u.editor})
			return
		}
	}
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: &u.editor, Name: key.NameUpArrow},
			key.Filter{Focus: &u.editor, Name: key.NameDownArrow},
			key.Filter{Focus: &u.editor, Name: key.NameTab},
			key.Filter{Focus: &u.editor, Name: key.NameReturn},
			key.Filter{Focus: &u.editor, Name: key.NameEscape},
		)
		if !ok {
			break
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		switch e.Name {
		case key.NameUpArrow:
			u.atIdx = (u.atIdx + len(matches) - 1) % len(matches)
		case key.NameDownArrow:
			u.atIdx = (u.atIdx + 1) % len(matches)
		case key.NameTab, key.NameReturn:
			u.completeAt(matches[u.atIdx])
			return
		case key.NameEscape:
			_, end := u.editor.Selection()
			_, q, _ := atQuery(u.editor.Text(), end)
			u.atHidden = u.editor.Text() + "\x00" + q
		}
	}
}

// layoutAtPopup draws the suggestions above the message box (like the / popup).
func (u *UI) layoutAtPopup(gtx C, matches []string) {
	if len(matches) == 0 {
		return
	}
	for len(u.atBtns) < len(matches) {
		u.atBtns = append(u.atBtns, new(widget.Clickable))
	}
	gtx.Constraints.Min = image.Point{}
	floatAbove(gtx, u.editorH+gtx.Dp(6), func(gtx C) D {
		return u.popupBox(gtx, func(gtx C) D {
			var kids []layout.FlexChild
			for i, p := range matches {
				kids = append(kids, layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return u.hoverRow(gtx, u.atBtns[i], i == u.atIdx, func(gtx C) D {
						pointer.CursorPointer.Add(gtx.Ops)
						return layout.Inset{Top: 4, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx C) D {
							dir, base := filepath.Split(strings.TrimRight(p, pathSeps))
							if isDirPath(p) {
								base += p[len(p)-1:]
							}
							return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
								layout.Rigid(func(gtx C) D {
									l := u.label(base, u.size*0.9, u.p.Accent, true)
									l.Font = u.font(true, false, true)
									return l.Layout(gtx)
								}),
								layout.Rigid(layout.Spacer{Width: 12}.Layout),
								layout.Flexed(1, func(gtx C) D {
									l := u.label(dir, u.size*0.78, u.p.Dim, false)
									l.Font = u.font(false, false, true)
									l.MaxLines = 1
									return l.Layout(gtx)
								}),
							)
						})
					})
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, kids...)
		})
	})
}
