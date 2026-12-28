package main

import (
	"image"
	"reflect"
	"strings"
	"testing"
)

func TestParseTable(t *testing.T) {
	rows, align := parseTable([]string{"| | `a` | b |", "|---|:-:|--:|", `| x \| y | - | 1<br>2 |`, "| short |"})
	want := [][]string{{"", "`a`", "b"}, {"x | y", "-", "1\n2"}, {"short", "", ""}}
	if !reflect.DeepEqual(rows, want) || align != "lcr" {
		t.Errorf("got %q %q, want %q lcr", rows, align, want)
	}
}

func TestColumnWidths(t *testing.T) {
	for _, c := range []struct {
		natural, least []int
		avail          int
		want           []int
	}{
		{[]int{50, 80}, []int{50, 40}, 300, []int{50, 80}},                  // fits: no stretching
		{[]int{80, 900, 700}, []int{40, 60, 60}, 580, []int{80, 250, 250}},  // short label column stays whole
		{[]int{500, 900, 80}, []int{400, 60, 60}, 600, []int{400, 120, 80}}, // room for a long word
		{[]int{900, 900}, []int{800, 30}, 400, []int{200, 200}},             // word too long: broken
	} {
		if got := columnWidths(c.natural, c.least, c.avail); !reflect.DeepEqual(got, c.want) {
			t.Errorf("columnWidths(%v, %v, %d) = %v, want %v", c.natural, c.least, c.avail, got, c.want)
		}
	}
}

func TestTable(t *testing.T) {
	u, gtx := testUI()
	var m msgText
	m.setSource("Before\n\n| | `go vet` | gopls |\n|---|---|---|\n| **For** | Finding code that compiles but is probably wrong, such as a Printf with wrong arguments | Autocomplete, go to definition, find references, renaming and formatting |\n| Runs | once | always |\n\nAfter", false)
	u.layoutMsgText(gtx, &m)
	b := m.blocks[1]
	tb := b.tbl
	if tb == nil || len(tb.rows) != 3 {
		t.Fatalf("no table of 3 rows: %+v", b)
	}
	if b.lay.size.X > 600 {
		t.Errorf("wider than the message: %v", b.lay.size)
	}
	for ri, row := range tb.rows {
		for ci, c := range row {
			if got := string(b.plain[c.start : c.start+len(c.block.plain)]); got != string(c.block.plain) {
				t.Errorf("cell %d,%d starts at the wrong place: %q", ri, ci, got)
			}
			if c.org.X+c.lay.size.X > tb.right[ci] || c.org.Y+c.lay.size.Y > tb.bottom[ri] {
				t.Errorf("cell %d,%d leaves its box", ri, ci)
			}
			if got := m.hit(b.org.Add(c.org).Add(image.Pt(1, 2))); got != b.base+c.start {
				t.Errorf("hit in cell %d,%d = %d, want %d", ri, ci, got-b.base, c.start)
			}
		}
	}
	if len(tb.rows[1][1].lay.lines) < 2 || len(tb.rows[1][0].lay.lines) != 1 {
		t.Error("long cells should wrap, the label shouldn't")
	}
	// triple-click selects a cell
	c := tb.rows[2][1]
	m.anchor, m.caret = m.blockAt(b.base + c.start + 1)
	if got := m.selectedText(); got != "once" {
		t.Errorf("cell selection = %q", got)
	}
	if got := m.rangeHTML(m.sel()); got != "<p>once</p>" {
		t.Errorf("one cell as HTML = %q", got)
	}
	m.anchor, m.caret = b.base+tb.rows[2][0].start, b.base+len(b.plain)
	if got := m.selectedText(); got != "Runs\tonce\talways" {
		t.Errorf("row selection = %q", got)
	}
	all := m.rangeHTML(0, m.total())
	for _, want := range []string{"<p>Before</p><table", `<th align="left"><code>go vet</code></th>`, `<th align="left"><b>For</b></th>`, `<td align="left">once</td>`, "</table><p>After</p>"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in\n%s", want, all)
		}
	}
	ms := findIn(flatText(&m), []rune("always"))
	if len(ms) != 1 {
		t.Fatalf("matches = %v", ms)
	}
	m.anchor, m.caret = ms[0][0], ms[0][1]
	if got := m.selectedText(); got != "always" {
		t.Errorf("find selects %q", got)
	}
}

// Identical blocks must not share one layout after the text is updated.
func TestIdenticalBlocks(t *testing.T) {
	var m msgText
	m.setSource("same\n\nsame", false)
	m.setSource("same\n\nsame\n\nmore", false)
	if m.blocks[0] == m.blocks[1] || m.blocks[0].base != 0 {
		t.Error("identical paragraphs share a block")
	}
}

// Every prefix of a streaming table must lay out without trouble.
func TestStreamingTable(t *testing.T) {
	u, gtx := testUI()
	src := "| a | b |\n|:--|--:|\n| `x` | y \\| z |\n||\n"
	var m msgText
	for i := range len(src) + 1 {
		gtx.Ops.Reset()
		m.setSource(src[:i], false)
		u.layoutMsgText(gtx, &m)
		m.hit(image.Pt(30, 30))
		m.rangeHTML(0, m.total())
	}
}
