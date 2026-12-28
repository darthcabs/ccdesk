package main

// Markdown tables. A table is one block of a message, so selecting, finding and
// copying work as in other text, but each cell has its own layout and wraps
// within its column. The block's text is the cells in reading order, with a tab
// between cells and a newline between rows (which pastes into spreadsheets).

import (
	"image"
	"image/color"
	"strings"

	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
)

type rcell struct {
	block *rblock // the cell's spans, styled as a paragraph
	start int     // its first rune in the table's text
	lay   rlayout
	org   image.Point // text origin within the table
}

type rtable struct {
	rows   [][]*rcell // every row has the same number of cells; the first is the header
	labels bool       // the first column is a header too
	align  string     // per column: 'l', 'c' or 'r'
	bottom []int      // each row's bottom edge
	right  []int      // each column's right edge
}

// parseTable splits table lines into cells of inline Markdown.
func parseTable(lines []string) (rows [][]string, align string) {
	cols := 0
	for i, l := range lines {
		cells := splitRow(l)
		if i == 1 && strings.Trim(strings.Join(cells, ""), ":- ") == "" { // |---|:-:|
			for _, c := range cells {
				switch {
				case strings.HasPrefix(c, ":") && strings.HasSuffix(c, ":") && len(c) > 1:
					align += "c"
				case strings.HasSuffix(c, ":") && len(c) > 1:
					align += "r"
				default:
					align += "l"
				}
			}
			continue
		}
		rows = append(rows, cells)
		cols = max(cols, len(cells))
	}
	for i := range rows {
		for len(rows[i]) < cols {
			rows[i] = append(rows[i], "")
		}
	}
	for len(align) < cols {
		align += "l"
	}
	return rows, align[:cols]
}

var brTags = strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n", "\t", " ")

// splitRow splits "| a | b |" at its pipes; \| is a literal pipe.
func splitRow(l string) []string {
	l = strings.TrimPrefix(strings.TrimSpace(l), "|")
	if strings.HasSuffix(l, "|") && !strings.HasSuffix(l, `\|`) {
		l = l[:len(l)-1]
	}
	const pipe = "\x00"
	cells := strings.Split(strings.ReplaceAll(l, `\|`, pipe), "|")
	for i, c := range cells {
		cells[i] = brTags.Replace(strings.TrimSpace(strings.ReplaceAll(c, pipe, "|")))
	}
	return cells
}

func newTableBlock(rows [][]string, align string) *rblock {
	// Markdown can't mark a header column; an empty corner is the usual sign of one
	t := &rtable{align: align, labels: len(align) > 1 && rows[0][0] == ""}
	var all []rspan
	pos := 0
	for ri, row := range rows {
		var cells []*rcell
		for ci, src := range row {
			if ci > 0 {
				all = append(all, rspan{Text: "\t"})
				pos++
			} else if ri > 0 {
				all = append(all, rspan{Text: "\n"})
				pos++
			}
			var spans []rspan
			for _, s := range parseInline(src) {
				spans = append(spans, rspan{Text: s.Text, Bold: s.Bold || t.header(ri, ci) && !s.Code, Italic: s.Italic, Code: s.Code})
			}
			c := &rcell{block: newRBlock(mdPara, 0, "", spans), start: pos}
			pos += len(c.block.plain)
			all = append(all, spans...)
			cells = append(cells, c)
		}
		t.rows = append(t.rows, cells)
	}
	b := newRBlock(mdTable, 0, align, all)
	b.tbl = t
	return b
}

// header reports whether a cell is in the header row or the label column.
func (t *rtable) header(row, col int) bool { return row == 0 || t.labels && col == 0 }

// columnWidths shares avail among columns. natural is the width a column needs
// to not wrap, least the width of its longest word. Columns that fit in an
// equal share keep their natural width; the rest divide what's left.
func columnWidths(natural, least []int, avail int) []int {
	n := len(natural)
	w := make([]int, n)
	sum := 0
	for _, x := range least {
		sum += x
	}
	low := func(i int) int {
		if sum > avail { // not even the longest words fit: break the longest
			return min(least[i], avail/n)
		}
		return least[i]
	}
	done := make([]bool, n)
	for open := n; open > 0; {
		fair := avail / open
		fixed := false
		fix := func(i, width int) {
			w[i], done[i], fixed = width, true, true
			avail -= width
			open--
		}
		for i := range n {
			if !done[i] && low(i) > fair {
				fix(i, low(i))
				break
			}
		}
		for i := 0; i < n && !fixed; i++ {
			if !done[i] && natural[i] <= fair {
				fix(i, natural[i])
			}
		}
		if !fixed {
			for i := range n {
				if !done[i] {
					w[i] = fair
				}
			}
			break
		}
	}
	return w
}

// layoutTable places the cells for a table at most maxW wide.
func (u *UI) layoutTable(gtx C, t *rtable, maxW int) (size image.Point) {
	padX, padY := gtx.Dp(12), gtx.Dp(7)
	cols := len(t.align)
	natural, least := make([]int, cols), make([]int, cols)
	const noWrap = 1 << 24
	build := func(c *rcell, w int) {
		texts, styles := u.blockStyles(c.block, false)
		c.lay = u.buildLayout(gtx, texts, styles, w, 1.3)
	}
	for _, row := range t.rows {
		for ci, c := range row {
			build(c, noWrap)
			natural[ci] = max(natural[ci], c.lay.size.X)
			for _, tok := range c.lay.toks {
				least[ci] = max(least[ci], tok.wText)
			}
		}
	}
	widths := columnWidths(natural, least, max(maxW-cols*2*padX, cols*gtx.Dp(12)))
	t.right, t.bottom = t.right[:0], t.bottom[:0]
	x := 0
	for _, w := range widths {
		x += w + 2*padX
		t.right = append(t.right, x)
	}
	y := 0
	for _, row := range t.rows {
		h := 0
		for ci, c := range row {
			if c.lay.size.X > widths[ci] {
				build(c, widths[ci])
			}
			c.lay.alignLines(widths[ci], t.align[ci])
			c.org = image.Pt(t.right[ci]-widths[ci]-padX, y+padY)
			h = max(h, c.lay.size.Y)
		}
		if h == 0 { // an empty row
			h = gtx.Dp(12)
		}
		y += h + 2*padY
		t.bottom = append(t.bottom, y)
	}
	return image.Pt(x, y)
}

// alignLines moves each line to the right or center of a column w wide.
func (L *rlayout) alignLines(w int, align byte) {
	if align == 'l' {
		return
	}
	for _, ln := range L.lines {
		lineW := 0
		for _, t := range L.toks[ln.t0:ln.t1] {
			lineW = max(lineW, t.x+t.wText)
		}
		dx := w - lineW
		if align == 'c' {
			dx /= 2
		}
		for i := ln.t0; i < ln.t1; i++ {
			L.toks[i].x += max(dx, 0)
		}
	}
}

// paintTable draws the table; s..e is the selection in the table's text, and
// only rows overlapping [y0, y1] are drawn.
func (u *UI) paintTable(gtx C, t *rtable, size image.Point, s, e int, selColor color.NRGBA, y0, y1 int) {
	rr := gtx.Dp(6)
	line := max(1, gtx.Dp(1))
	lineCol := mix(u.p.Bg, u.p.Fg, 0.2)
	headCol := mix(u.p.Bg, u.p.Fg, 0.06)
	func() {
		defer clip.UniformRRect(image.Rectangle{Max: size}, rr).Push(gtx.Ops).Pop()
		rect := func(r image.Rectangle, c color.NRGBA) {
			defer clip.Rect(r).Push(gtx.Ops).Pop()
			paint.Fill(gtx.Ops, c)
		}
		top := 0
		for ri, row := range t.rows {
			bottom := t.bottom[ri]
			if bottom >= y0 && top <= y1 {
				if ri == 0 {
					rect(image.Rect(0, 0, size.X, bottom), headCol)
				} else {
					if t.labels {
						rect(image.Rect(0, top, t.right[0], bottom), headCol)
					}
					rect(image.Rect(0, top, size.X, top+line), lineCol)
				}
				for ci, c := range row {
					_, styles := u.blockStyles(c.block, false)
					if t.header(ri, ci) {
						for i := range styles {
							if !c.block.Spans[i].Code {
								styles[i].Color = u.p.Bright
							}
						}
					}
					off := op.Offset(c.org).Push(gtx.Ops)
					u.paintLayout(gtx, &c.lay, styles, max(s-c.start, 0), min(e-c.start, len(c.block.plain)), selColor, y0-c.org.Y, y1-c.org.Y)
					off.Pop()
				}
			}
			top = bottom
		}
	}()
	g := gtx
	g.Constraints.Min = size
	widget.Border{Color: lineCol, CornerRadius: 6, Width: 1}.Layout(g, func(gtx C) D { return D{Size: size} })
}

// hit is the rune of the table's text nearest to p.
func (t *rtable) hit(p image.Point) int {
	if len(t.rows) == 0 || len(t.bottom) == 0 {
		return 0
	}
	ri, ci := 0, 0
	for ri < len(t.bottom)-1 && p.Y >= t.bottom[ri] {
		ri++
	}
	for ci < len(t.right)-1 && p.X >= t.right[ci] {
		ci++
	}
	c := t.rows[ri][ci]
	return c.start + c.lay.hit(p.Sub(c.org))
}

// cellAt is the range of the cell holding rune idx.
func (t *rtable) cellAt(idx int) (int, int) {
	for _, row := range t.rows {
		for _, c := range row {
			if idx <= c.start+len(c.block.plain) {
				return c.start, c.start + len(c.block.plain)
			}
		}
	}
	return idx, idx
}

// html renders the runes [a,z): a table of the rows they touch, or just the
// text when they're within one cell.
func (t *rtable) html(a, z int) string {
	inner := func(c *rcell) string {
		return nl2br(spansHTML(c.block.Spans, max(a-c.start, 0), min(z-c.start, len(c.block.plain))))
	}
	if s, e := t.cellAt(a); a >= s && z <= e && len(t.rows)*len(t.align) > 1 {
		for _, row := range t.rows {
			for _, c := range row {
				if c.start == s {
					return "<p>" + inner(c) + "</p>"
				}
			}
		}
	}
	var sb strings.Builder
	sb.WriteString(`<table border="1" cellpadding="6" style="border-collapse:collapse">`)
	for ri, row := range t.rows {
		last := row[len(row)-1]
		if last.start+len(last.block.plain) < a || row[0].start >= z {
			continue
		}
		sb.WriteString("<tr>")
		for ci, c := range row {
			tag := "td"
			if t.header(ri, ci) {
				tag = "th"
			}
			align := map[byte]string{'l': "left", 'c': "center", 'r': "right"}[t.align[ci]]
			writeAll(&sb, "<", tag, ` align="`, align, `">`, inner(c), "</", tag, ">")
		}
		sb.WriteString("</tr>")
	}
	sb.WriteString("</table>")
	return sb.String()
}
