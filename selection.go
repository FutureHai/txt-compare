package main

import (
	"sort"
	"time"

	"github.com/rivo/uniseg"
	"github.com/vivaui/viva/gfx"
	"txt-compare/internal/core"
)

// 鼠标和上下方向键共用显示列，落在宽字素内部时就近取完整边界。
func byteAt(s string, index core.Index, col float32) int {
	if col <= 0 {
		return 0
	}
	from := index.At(int(col))
	col -= float32(from.Column)
	g := uniseg.NewGraphemes(s[from.Byte:])
	for g.Next() {
		w := float32(g.Width())
		if g.Str() == "\t" {
			w = 4
		}
		if col < w/2 {
			p, _ := g.Positions()
			return from.Byte + p
		}
		col -= w
	}
	return len(s)
}

func previousByte(s string, index core.Index, pos int) int {
	// 从前一个稀疏索引开始，避免在超长行尾每按一次键都扫描整行。
	start := 0
	if j := sort.Search(len(index), func(j int) bool { return index[j].Byte >= pos }); j > 0 {
		start = index[j-1].Byte
	}
	g := uniseg.NewGraphemes(s[start:pos])
	for g.Next() {
		a, b := g.Positions()
		if start+b == pos {
			return start + a
		}
	}
	return start
}

func (m *model) copyText() string {
	s := m.selection
	return m.docs[s.side].doc.Between(s.from, s.to)
}

func (m *model) selectAll(i int) {
	d := m.docs[i].doc
	if d.Count() == 0 {
		return
	}
	if m.mode != 0 {
		m.filter(0)
	}
	s, e := d.Line(d.Count())
	m.selection = selection{side: i, from: core.Hit{Line: 1}, to: core.Hit{Line: d.Count(), Span: core.Span{Start: len(s) + len(e)}}}
}

// 使用原始行号维护锚点。若选区跨越隐藏行，先展开再定位，保证复制范围可见。
func (m *model) showSelection() {
	s := m.selection
	i := s.side
	a := m.full(position{i, s.from.Line})
	b := m.full(position{i, s.to.Line})
	if m.order.HasFold(min(a, b), max(a, b)) {
		m.filter(0)
	}
	line, _ := m.docs[i].doc.Line(s.to.Line)
	col := m.docs[i].doc.Long[s.to.Line].Column(line, min(len(line), s.to.Start))
	m.aimAt(i, s.to.Line, col)
	m.reveal(b, 0)
}

func (m *model) extend(i int, e gfx.KeyEvent) bool {
	d := m.docs[i].doc
	if d.Count() == 0 {
		return false
	}
	switch e.Key {
	case gfx.KeyHome, gfx.KeyEnd, gfx.KeyUp, gfx.KeyDown, gfx.KeyLeft, gfx.KeyRight, gfx.KeyPageUp, gfx.KeyPageDown:
	default:
		return false
	}
	m.changeCursor = inlineCursor{}
	s := &m.selection
	if s.side != i || s.from.Line == 0 {
		n := 1
		if m.top < m.length() {
			a := m.at(m.top)
			if a < 0 {
				if m.top+1 < m.length() {
					a = m.at(m.top + 1)
				} else {
					a = -a - 1
				}
			}
			if m.result != nil {
				n += m.result.LineCount(i, 0, a)
			} else {
				n += a
			}
		}
		p := core.Hit{Line: min(n, d.Count())}
		if m.geo.wrap && m.sub > 0 {
			f := m.flow(m.top).side[i]
			if f.parts > 0 {
				text, _ := d.Line(p.Line)
				start, _ := f.segment(text, d.Long[p.Line], max(f.pad, min(m.sub, f.pad+f.parts-1)))
				p.Start = start.Byte
			}
		}
		*s = selection{side: i, from: p, to: p}
	}
	p := &s.to
	line, end := d.Line(p.Line)
	index := d.Long[p.Line]
	docKey := e.Modifiers&(gfx.ModifierControl|gfx.ModifierMeta) != 0
	vertical := false
	switch e.Key {
	case gfx.KeyHome:
		if docKey {
			p.Line = 1
		}
		p.Start = 0
	case gfx.KeyEnd:
		p.Start = len(line)
		if docKey {
			p.Line = d.Count()
			line, end = d.Line(p.Line)
			p.Start = len(line) + len(end)
		}
	case gfx.KeyLeft:
		switch {
		case p.Start > len(line):
			p.Start = len(line)
		case p.Start > 0:
			p.Start = previousByte(line, index, p.Start)
		case p.Line > 1:
			p.Line--
			prev, _ := d.Line(p.Line)
			p.Start = len(prev)
		}
	case gfx.KeyRight:
		if p.Start < len(line) {
			cluster, _, _, _ := uniseg.FirstGraphemeClusterInString(line[p.Start:], -1)
			p.Start += len(cluster)
		} else if p.Line < d.Count() {
			p.Line++
			p.Start = 0
		} else {
			p.Start = len(line) + len(end)
		}
	default:
		vertical = true
		if !s.vertical {
			s.column = index.Column(line, min(len(line), p.Start))
		}
		step := 1
		if e.Key == gfx.KeyPageUp || e.Key == gfx.KeyPageDown {
			step = m.rows
		}
		if e.Key == gfx.KeyUp || e.Key == gfx.KeyPageUp {
			step = -step
		}
		if m.geo.wrap {
			m.extendRows(i, step, s)
			break
		}
		p.Line = min(d.Count(), max(1, p.Line+step))
		next, _ := d.Line(p.Line)
		p.Start = byteAt(next, d.Long[p.Line], float32(s.column))
	}
	s.vertical = vertical
	m.showSelection()
	if m.geo.wrap {
		return true
	}
	line, _ = d.Line(p.Line)
	x := float32(d.Long[p.Line].Column(line, min(len(line), p.Start))) * m.cell
	width := m.bounds[i].Width - m.gutter(i) - rightInset
	m.x[i] = max(0, x-width+3, min(m.x[i], x))
	return true
}

func (m *model) stopDrag() {
	m.drag = 0
	m.stopScroll()
}
func (m *model) stopScroll() {
	if m.scrollTimer != nil {
		m.scrollTimer.Stop()
		m.scrollTimer = nil
		m.scrollID++
	}
}

func (m *model) dragDelta(i int) (float32, int) {
	r := m.bounds[i]
	dx, dy := float32(0), 0
	if m.dragY < r.Y {
		dy = -1
	} else if m.dragY >= r.Y+float32(m.rows)*m.lh() {
		dy = 1
	}
	if m.dragX < r.X+m.gutter(i) {
		dx = -m.cell * 3
	} else if m.dragX >= r.X+r.Width-rightInset {
		dx = m.cell * 3
	}
	return dx, dy
}

// 定时器只投递事件。鼠标移回、释放、失焦和换文件都会使已投递的旧事件失效。
func (m *model) dragScroll(i int) {
	if dx, dy := m.dragDelta(i); dy == 0 && dx == 0 {
		m.stopScroll()
		return
	}
	if m.scrollTimer != nil {
		return
	}
	id := m.scrollID
	m.scrollTimer = time.AfterFunc(40*time.Millisecond, func() {
		m.post(func() {
			if id != m.scrollID {
				return
			}
			m.scrollTimer = nil
			dx, dy := m.dragDelta(i)
			oldTop, oldX := m.origin(), m.x[i]
			m.moveScreen(dy)
			m.x[i] = min(m.maxX[i], max(0, oldX+dx))
			if oldTop != m.origin() || oldX != m.x[i] {
				m.dragTo(i, m.dragX, m.dragY)
				m.dragScroll(i)
			}
		})
	})
}

func (m *model) dragTo(i int, x, y float32) {
	r := m.bounds[i]
	pos := m.screenAt(min(m.rows-1, max(0, int((y-r.Y)/m.lh()))))
	j := min(m.length()-1, pos.row)
	if j < 0 {
		return
	}
	a := m.at(j)
	if a < 0 {
		a = -a - 1
		m.unfold(j)
	}
	d := m.docs[i].doc
	row := m.row(a)
	n := int(row.Line[i])
	if n == 0 {
		if m.selection.from.Line == 0 || d.Count() == 0 {
			return
		}
		// 对侧独有行的空位对应本侧上一行末与下一行首之间的边界。
		n = d.Count() + 1
		if m.result != nil {
			n = m.result.LineCount(i, 0, a) + 1
		}
		if n > d.Count() {
			text, e := d.Line(d.Count())
			m.selection.to = core.Hit{Line: d.Count(), Span: core.Span{Start: len(text) + len(e)}}
		} else {
			m.selection.to = core.Hit{Line: n}
		}
	} else {
		text, end := d.Line(n)
		index := d.Long[n]
		k := row.Kind
		if m.previewVisible() {
			k = m.preview[i][n]
		}
		offset := m.lineOffset(i, index.Column(text, len(text)), m.endingLabel(k, end))
		col := (min(x, r.X+r.Width-rightInset) - r.X - m.gutter(i) + offset) / max(1, m.cell)
		at := 0
		if m.geo.wrap {
			f := m.flow(j).side[i]
			if pos.row > j || pos.part >= f.pad+f.parts {
				at = len(text)
			} else if pos.part >= f.pad {
				start, end := f.segment(text, index, pos.part)
				at = start.Byte + byteAt(text[start.Byte:end.Byte], nil, col)
			}
		} else {
			at = byteAt(text, index, col)
		}
		m.selection.to = core.Hit{Line: n, Span: core.Span{Start: at}}
	}
	if m.selection.from.Line == 0 {
		m.selection.from = m.selection.to
	}
	if m.mode != 0 && m.result != nil && m.selectionHidden() {
		m.showSelection()
	}
}

// 纵向扩选保持显示列，用原始行号跨过另一侧的空位和被折叠的行。
func (m *model) extendRows(i, step int, s *selection) {
	d := m.docs[i].doc
	p := &s.to
	line, _ := d.Line(p.Line)
	index := d.Long[p.Line]
	row, ok := m.locate(m.full(position{i, p.Line}))
	if !ok {
		m.filter(0)
		row, _ = m.locate(m.full(position{i, p.Line}))
	}
	f := m.flow(row).side[i]
	col := index.Column(line, min(len(line), p.Start))
	part := f.partAt(col)
	if !s.vertical {
		start, _ := f.segment(line, index, part)
		s.column = col - start.Column
	}
	for step != 0 {
		dir := 1
		if step < 0 {
			dir = -1
		}
		next := part + dir
		if next < f.pad || next >= f.pad+f.parts {
			n := p.Line + dir
			if n < 1 || n > d.Count() {
				break
			}
			p.Line = n
			row, ok = m.locate(m.full(position{i, n}))
			if !ok {
				m.filter(0)
				row, _ = m.locate(m.full(position{i, n}))
			}
			f = m.flow(row).side[i]
			line, _ = d.Line(n)
			index = d.Long[n]
			next = f.pad
			if dir < 0 {
				next += f.parts - 1
			}
		}
		part = next
		step -= dir
	}
	start, end := f.segment(line, index, part)
	p.Start = start.Byte + byteAt(line[start.Byte:end.Byte], nil, float32(s.column))
}
