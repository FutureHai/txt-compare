package main

import (
	"github.com/rivo/uniseg"
	"github.com/vivaui/viva/gfx"
	"txt-compare/internal/core"
)

// top 始终是筛选后的对齐行，part 只表示该行内的屏幕偏移。
// 不给全文建立显示行数组，翻页、反向滚动和命中测试最多探测一屏。
type screenPos struct{ row, part int }
type lineFlow struct{ stride, parts, total, pad int }
type rowFlow struct {
	side   [2]lineFlow
	height int
}
type geometry struct {
	width       [2]float32
	cell        float32
	wrap, white bool
}
type readingPoint struct{ line, col, last int }

func (m *model) toggleWrap() {
	m.wrap = !m.wrap
	m.saveReading()
}

func (m *model) origin() screenPos     { return screenPos{m.top, m.sub} }
func (m *model) setOrigin(p screenPos) { m.top, m.sub = p.row, p.part }

func (f lineFlow) partAt(col int) int {
	if f.parts <= 1 {
		return f.pad
	}
	return f.pad + min(f.parts-1, max(0, col)/f.stride)
}

// 一段显示所有起始列落在区间内的字素。为跨界的四列 Tab 预留三列，
// 从稀疏索引直接找到分界，避免从行首排版或拆开宽字符、组合字符。
func wrapStop(s string, index core.Index, col int) core.Stop {
	p := index.At(col)
	for p.Column < col && p.Byte < len(s) {
		g, _, w, _ := uniseg.FirstGraphemeClusterInString(s[p.Byte:], -1)
		if g == "\t" {
			w = 4
		}
		p.Byte += len(g)
		p.Column += w
	}
	return p
}
func (f lineFlow) segment(s string, index core.Index, part int) (core.Stop, core.Stop) {
	part -= f.pad
	first, last := core.Stop{}, core.Stop{Byte: len(s), Column: f.total}
	if part > 0 {
		first = wrapStop(s, index, part*f.stride)
	}
	if part+1 < f.parts {
		last = wrapStop(s, index, (part+1)*f.stride)
	}
	return first, last
}

func (m *model) flow(idx int) rowFlow {
	out := rowFlow{height: 1}
	if !m.geo.wrap || idx < 0 || idx >= m.length() {
		return out
	}
	a := m.at(idx)
	if a < 0 {
		return out
	}
	r := m.row(a)
	for i, n := range r.Line {
		if n == 0 {
			continue
		}
		d := m.docs[i].doc
		s, e := d.Line(int(n))
		width := m.geo.width[i]
		if r.Kind == core.End || m.geo.white && e != "" {
			width -= endingWidth
		}
		columns := max(4, int((width-2)/m.geo.cell))
		total := d.Long[int(n)].Column(s, len(s))
		stride := max(4, columns-3)
		parts := 1
		if total > columns {
			parts = (total + stride - 1) / stride
			// 末尾宽字素可能已由上一段完整绘制，不产生空白续行。
			last := (parts - 1) * stride
			if total-last <= 3 && wrapStop(s, d.Long[int(n)], last).Byte == len(s) {
				parts--
			}
		}
		out.side[i] = lineFlow{stride: stride, parts: parts, total: total}
		out.height = max(out.height, parts)
	}
	// 两边宽度不同时，优先用较短侧已有的空位对齐当前修改。
	if m.paired && r.Line[0] != 0 && r.Line[1] != 0 && int(r.Line[0]) == m.aim[0].line && int(r.Line[1]) == m.aim[1].line {
		left, right := out.side[0].partAt(m.aim[0].col), out.side[1].partAt(m.aim[1].col)
		if absDiff := max(left, right) - min(left, right); absDiff >= m.rows {
			i := 0
			if left > right {
				i = 1
			}
			out.side[i].pad = min(absDiff, out.height-out.side[i].parts)
		}
	}
	return out
}
func (m *model) shift(p screenPos, delta int) screenPos {
	n := m.length()
	if !m.geo.wrap {
		return screenPos{max(0, min(n, p.row+delta)), 0}
	}
	p.part += delta
	for p.part < 0 && p.row > 0 {
		p.row--
		p.part += m.flow(p.row).height
	}
	for p.row < n {
		h := m.flow(p.row).height
		if p.part < h {
			return screenPos{p.row, max(0, p.part)}
		}
		p.part -= h
		p.row++
	}
	return screenPos{n, 0}
}
func (m *model) screenAt(j int) screenPos { return m.shift(m.origin(), j) }
func (m *model) moveScreen(d int)         { m.setOrigin(m.screenAt(d)); m.clamp() }
func (m *model) bottom() screenPos        { return m.shift(screenPos{m.length(), 0}, -m.rows) }
func (m *model) scrollable() bool {
	return m.length() > m.rows || m.geo.wrap && m.bottom() != (screenPos{})
}
func (m *model) clamp() {
	if !m.geo.wrap {
		m.top = max(0, min(m.top, m.length()-m.rows))
		m.sub = 0
		return
	}
	m.top = max(0, min(m.top, m.length()))
	m.sub = max(0, min(m.sub, m.flow(m.top).height-1))
	if m.top+m.rows >= m.length() {
		end := m.bottom()
		if m.top > end.row || m.top == end.row && m.sub > end.part {
			m.setOrigin(end)
		}
	}
}

// 返回相对屏幕行。屏幕以外的距离只需区分方向。
func (m *model) screenOffset(p screenPos) int {
	if !m.geo.wrap {
		return p.row - m.top
	}
	if p.row < m.top {
		return -1
	}
	y := -m.sub
	for j := m.top; j < p.row && y < m.rows; j++ {
		y += m.flow(j).height
	}
	return y + p.part
}
func (m *model) visibleRow(idx int) bool {
	return idx >= m.top && idx < m.length() && (idx == m.top || m.screenOffset(screenPos{idx, 0}) < m.rows)
}
func (m *model) aimAt(i, line, col int) {
	m.paired = false
	m.aim = [2]readingPoint{}
	m.aim[i] = readingPoint{line: line, col: col}
}

// 同时考虑命中的首尾，跨续行时不能只露出前几个字符。
func (m *model) showTarget(idx int, center bool) {
	if idx < 0 || idx >= m.length() {
		return
	}
	f := m.flow(idx)
	a := m.at(idx)
	if a < 0 {
		return
	}
	r := m.row(a)
	first, last := f.height, 0
	for i, p := range m.aim {
		if p.line > 0 && p.line == int(r.Line[i]) {
			first = min(first, f.side[i].partAt(p.col))
			last = max(last, f.side[i].partAt(max(p.col, p.last)))
		}
	}
	if first == f.height {
		first = 0
	}
	if last-first >= m.rows {
		last = first
	}
	p := screenPos{idx, first}
	y := m.screenOffset(p)
	if y >= 0 && y+last-first < m.rows {
		return
	}
	space := m.rows - 1 - (last - first)
	margin := 0
	if center {
		margin = space / 2
	} else if y >= 0 {
		margin = space
	}
	m.setOrigin(m.shift(p, -margin))
	m.clamp()
}

func (m *model) pendingVisible(p position) bool {
	if p.Line <= 0 || !m.visibleRow(p.Line-1) {
		return false
	}
	if m.geo.wrap && m.aim[p.side].line == p.Line {
		f := m.flow(p.Line - 1).side[p.side]
		y := m.screenOffset(screenPos{p.Line - 1, f.partAt(m.aim[p.side].col)})
		return y >= 0 && y < m.rows
	}
	return true
}

// 用原始行和列保存阅读位置。主动滚离的命中不参与后续重排。
func (m *model) reflow(g geometry, rows int) {
	old := m.geo
	if old == g && m.rows == rows {
		return
	}
	idx := -1
	var keep [2]bool
	var cols [2]int
	if old.cell > 0 {
		for i, p := range m.aim {
			if p.line <= 0 || p.line > m.docs[i].doc.Count() {
				continue
			}
			j, ok := m.locate(m.full(position{i, p.line}))
			if !ok || !m.visibleRow(j) {
				continue
			}
			if old.wrap {
				y := m.screenOffset(screenPos{j, m.flow(j).side[i].partAt(p.col)})
				if y < 0 || y >= m.rows {
					continue
				}
			} else {
				x := columnX(0, old.cell, m.x[i], p.col)
				if x < -old.cell || x > old.width[i]+old.cell {
					continue
				}
			}
			idx = j
			keep[i] = true
		}
		if old.wrap {
			f := m.flow(m.top)
			for i, l := range f.side {
				cols[i] = max(0, min(l.parts-1, m.sub-l.pad)) * l.stride
			}
		} else {
			for i := range cols {
				cols[i] = int(float64(m.x[i]) / float64(old.cell))
			}
		}
	}
	m.geo, m.cell, m.rows = g, g.cell, rows
	m.sub = 0
	if g.wrap {
		m.x, m.maxX = [2]float32{}, [2]float32{}
		f := m.flow(m.top)
		for i, l := range f.side {
			if cols[i] > 0 {
				m.sub = max(m.sub, l.partAt(cols[i]))
			}
		}
	} else {
		for i, col := range cols {
			m.x[i] = float32(col) * g.cell
			if keep[i] {
				x := float32(m.aim[i].col) * g.cell
				m.x[i] = max(0, x-g.width[i]+2*g.cell, min(m.x[i], x))
			}
		}
	}
	m.clamp()
	if idx >= 0 {
		m.showTarget(idx, true)
	}
}

// 滚动条按对齐行及行内比例映射，单个超长行也能直接拖到末尾。
func (m *model) progress(p screenPos) float64 {
	return float64(p.row) + float64(p.part)/float64(m.flow(p.row).height)
}
func (m *model) seek(fraction float64) {
	if !m.geo.wrap {
		m.top = int(fraction*float64(max(0, m.length()-m.rows)) + .5)
		return
	}
	last := m.bottom()
	if fraction >= 1 {
		m.setOrigin(last)
		return
	}
	x := fraction * m.progress(last)
	row := int(x)
	m.setOrigin(screenPos{row, int((x-float64(row))*float64(m.flow(row).height) + .5)})
	m.setOrigin(m.screenAt(0))
	m.clamp()
}

// ViVa 默认等宽字格按码点累计，带肤色或 ZWJ 的 emoji 需要按完整字素占列。
func drawSegment(c *gfx.Canvas, text string, rect gfx.Rect, style gfx.TextStyle, cell float32, columns int) {
	if columns < 0 || c.TextWidthStyle(text, style) == float32(columns)*cell {
		c.Label(text, rect, style)
		return
	}
	var runs []gfx.TextRun
	var column int32
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		runs = append(runs, gfx.TextRun{Column: column, Bytes: int32(len(g.Str())), Cells: int32(g.Width()), Color: style.Color})
		column += int32(g.Width())
	}
	c.LabelRuns(text, rect, style, cell, runs)
}
