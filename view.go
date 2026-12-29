package main

import (
	"context"
	"fmt"
	"github.com/rivo/uniseg"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"sort"
	"strings"
	"txt-compare/internal/core"
	"txt-compare/internal/icons"
	"unicode"
)

type position struct{ side, Line int }

func (m *model) length() int {
	if m.result == nil {
		return max(m.docs[0].doc.Count(), m.docs[1].doc.Count())
	}
	return m.order.Len()
}
func (m *model) at(i int) int { return m.order.At(i) }
func (m *model) row(i int) core.Row {
	if m.result != nil {
		return m.result.Row(i)
	}
	var row core.Row
	for j, s := range m.docs {
		if i < s.doc.Count() {
			row.Line[j] = int32(i + 1)
		}
	}
	return row
}
func (m *model) anchor() position {
	for i := m.top; i < m.length(); i++ {
		a := m.at(i)
		if a < 0 {
			continue
		}
		r := m.row(a)
		for _, side := range []int{m.active, 1 - m.active} {
			if r.Line[side] != 0 {
				return position{side, int(r.Line[side])}
			}
		}
	}
	return position{}
}
func (m *model) full(p position) int {
	if m.result == nil {
		return max(0, p.Line-1)
	}
	return m.result.RowFor(p.side, p.Line)
}
func (m *model) locate(a int) (int, bool) {
	if m.result == nil {
		return a, true
	}
	return m.order.Locate(a)
}
func (m *model) restore(p position) { m.top, _ = m.locate(m.full(p)); m.clamp() }

func (m *model) selectionHidden() bool {
	s := m.selection
	if s.from.Line == 0 {
		return false
	}
	a, b := m.full(position{s.side, s.from.Line}), m.full(position{s.side, s.to.Line})
	return m.length() == 0 || m.order.HasFold(min(a, b), max(a, b))
}
func (m *model) filter(mode int) {
	if m.result == nil {
		return
	}
	if m.copyFiltered {
		m.cancelDifferenceCopy()
	}
	p := m.anchor()
	m.mode = mode
	if mode == 0 || mode == 3 {
		m.kindMask = 0
	}
	m.order = m.result.FilteredView(context.Background(), mode, m.contextLines, m.kindMask)
	if m.kindMask != 0 {
		if m.current >= 0 && m.result.BlockTarget(m.current, m.kindMask) < 0 {
			m.current = -1
		}
		if j := m.inlineRow(); j >= 0 {
			if _, ok := m.locate(j); !ok {
				m.changeCursor = inlineCursor{blockOnly: true}
			}
		}
	}
	if mode != 0 && m.selectionHidden() {
		m.selection = selection{}
		m.stopDrag()
	}
	m.restore(p)
}
func (m *model) reveal(a int, mode int) {
	idx, ok := m.locate(a)
	if !ok {
		m.filter(mode)
		idx, _ = m.locate(a)
	}
	if m.geo.wrap {
		m.showTarget(idx, false)
		return
	}
	m.top = max(idx-m.rows+1, min(m.top, idx))
	m.clamp()
}
func (m *model) canNavigate() bool {
	return m.hasOverview() && (m.kindMask == 0 || m.order.Len() > 0)
}

func (m *model) next(dir int) {
	if !m.canNavigate() {
		return
	}
	m.jump(m.result.NextBlock(m.kindMask, m.current, dir))
}
func (m *model) jump(i int) {
	if m.result == nil || i < 0 || i >= len(m.result.Blocks) {
		return
	}
	m.current = i
	start := m.result.BlockTarget(i, m.kindMask)
	if start < 0 {
		// 目录或概览指定了被隐藏的全文序号时，恢复上下文以显示目标。
		m.kindMask = 0
		m.filter(2)
		start = m.result.Blocks[i]
	}
	m.moveInline(start, 0)
	idx, ok := m.locate(start)
	if !ok {
		m.filter(2)
		idx, _ = m.locate(start)
	}
	// 只探测一屏，避免导航到超大变更块时扫描整块。
	end := m.result.Len()
	if i+1 < len(m.result.Blocks) {
		end = m.result.Blocks[i+1]
	}
	height := 0
	for j := 0; height < m.rows && start+j < end && m.kindMask.Includes(m.row(start+j).Kind); j++ {
		height += m.flow(idx + j).height
	}
	space := max(0, m.rows-height)
	margin := min(m.rows/5, space/2)
	y := m.screenOffset(screenPos{idx, 0})
	if y < margin || y+height > m.rows-margin {
		m.setOrigin(m.shift(screenPos{idx, 0}, -space/2))
		m.clamp()
	}
	if m.geo.wrap {
		m.showTarget(idx, true)
	}
}
func (m *model) ink(k core.Kind) gfx.Color {
	return m.marker[k]
}

// Blocks 只记录差异起点。用下一个起点限定范围，避免长差异块逐行回溯。
func (m *model) currentRow(a int, k core.Kind) bool {
	if m.current < 0 || m.result == nil || k == core.Same {
		return false
	}
	blocks := m.result.Blocks
	return a >= blocks[m.current] && (m.current+1 == len(blocks) || a < blocks[m.current+1])
}
func (m *model) numberSize() float32 {
	return float32([...]int{10, 10, 11, 11, 12, 13, 13, 14, 15, 16, 17}[m.font-minFont])
}
func box(x, y, w, h float32) gfx.Rect        { return gfx.Rect{X: x, Y: y, Width: w, Height: h} }
func alpha(c gfx.Color, a float32) gfx.Color { c.Alpha = a; return c }
func (m *model) lh() float32 {
	return float32([...]int{17, 18, 20, 22, 23, 25, 26, 28, 30, 31, 33}[m.font-minFont])
}
func (m *model) viewportRows(height float32) int { return max(1, int((height-12)/m.lh())) }

func (m *model) drawDivider(d *ui.DrawContext) {
	r := d.Rect
	// 空窗还没有正文绘制回调，分隔条与正文等高，供首批文件预览使用。
	if m.docs[0].doc == nil && m.docs[1].doc == nil {
		m.rows = m.viewportRows(r.Height)
	}
	c := d.Canvas
	x := r.X + (r.Width-1)/2
	c.Fill(box(x, r.Y, 1, r.Height), m.dividerColor)
	if m.current >= 0 && m.result != nil {
		a := m.result.BlockTarget(m.current, m.kindMask)
		if a < 0 {
			return
		}
		row := m.row(a)
		if i, ok := m.locate(a); ok && row.Line[0] != 0 && row.Line[1] != 0 && m.visibleRow(i) {
			y := m.screenOffset(screenPos{i, 0})
			if y >= 0 {
				c.Fill(box(x-8, r.Y+float32(y)*m.lh()+m.lh()/2-1, 16, 3), m.ink(row.Kind))
			}
		}
	}
	c.DrawIcon(icons.Diamond, box(x-6, r.Y+r.Height/2-6, 13, 13), m.accent(1))
}
func (m *model) gutter(i int) float32 {
	return max(52, 22+float32(len(fmt.Sprint(m.docs[i].doc.Count())))*m.numberSize()*.65) + 10
}

// 超长行末尾的绝对像素坐标会丢失单个字符的精度。先减去滚动量再转为画布坐标。
func columnX(left, cell, offset float32, column int) float32 {
	return left + float32(float64(column)*float64(cell)-float64(offset))
}
func (m *model) paint(d *ui.DrawContext, i int) {
	r := d.Rect
	m.bounds[i] = r
	if d.State.Focused {
		m.active = i
		m.pane = i
	}
	c := d.Canvas
	t := d.Theme
	h := m.lh()
	style := gfx.TextStyle{Size: float32(m.font), Mono: true, Color: t.Foreground}
	cell, _ := c.MonoCellSize(style.Size, 0)
	if cell <= 0 {
		cell = style.Size * .6
	}
	geo := geometry{cell: cell, wrap: m.wrap, white: m.white}
	for side := range m.docs {
		geo.width[side] = m.paneWidth[side] - m.gutter(side) - rightInset
	}
	m.reflow(geo, m.viewportRows(r.Height))
	m.clamp()
	if d.State.FocusVisible {
		c.RoundedOutline(r, 1, 1, m.accent(i))
	}
	if m.length() == 0 {
		label := "空文件"
		if m.mode == 3 && m.result != nil {
			label = "没有相同行"
		} else if m.mode != 0 && m.result != nil {
			label = "没有差异"
			if m.kindMask != 0 {
				label = "所选类型没有差异"
			}
		}
		c.LabelCenter(label, r, gfx.TextStyle{Size: 14, Color: t.MutedForeground})
		c.Container(r, gfx.RoleGroup, sides[i]+label)
		m.drawScrollTrack(c, i)
		return
	}
	g := m.gutter(i)
	c.Fill(box(r.X+1, r.Y+1, g-11, r.Height-12), m.gutterBG)
	c.Fill(box(r.X+g-10, r.Y+1, 1, r.Height-12), t.Border)
	width := r.Width - g - rightInset
	maxWidth := float32(0)
	var flow rowFlow
	preview := m.previewVisible()
	var inlineSpans []core.Span
	for j, pos := 0, m.origin(); j < m.rows && pos.row < m.length(); j++ {
		idx, part := pos.row, pos.part
		if j == 0 || part == 0 {
			flow = m.flow(idx)
			inlineSpans = nil
		}
		pos.part++
		if pos.part >= flow.height {
			pos = screenPos{idx + 1, 0}
		}
		y := r.Y + h*float32(j)
		a := m.at(idx)
		lineRect := box(r.X, y, r.Width-rightInset+4, h)
		if a < 0 {
			start := -a - 1
			end := m.result.Len()
			if idx+1 < m.order.Len() {
				end = m.order.At(idx + 1)
			}
			n := m.result.LineCount(i, start, end)
			c.Fill(lineRect, t.Muted)
			hint := fmt.Sprintf("已隐藏 %d 行 · 展开全文", n)
			c.LabelCenter(hint, lineRect, gfx.TextStyle{Size: 12, Color: t.MutedForeground})
			c.ContainerWithOptions(lineRect, gfx.RoleGroup, sides[i]+hint, gfx.HitOptions{Hint: "按回车键从当前可见的第一处折叠展开"})
			continue
		}
		row := m.row(a)
		n := int(row.Line[i])
		layout := flow.side[i]
		if n == 0 || m.geo.wrap && (part < layout.pad || part >= layout.pad+layout.parts) {
			bg := m.blank
			if m.currentRow(a, row.Kind) {
				bg = m.activeBG[core.Same]
			}
			c.Fill(box(r.X+g-9, y, width+9, h), bg)
			continue
		}
		s, e := m.docs[i].doc.Line(n)
		k := row.Kind
		if preview {
			k = m.preview[i][n]
		}
		num := fmt.Sprint(n)
		current := m.currentRow(a, k)
		numberStyle := gfx.TextStyle{Size: m.numberSize(), Color: m.number, Mono: true}
		if current {
			numberStyle.Color = t.Primary
			numberStyle.Weight = gfx.WeightSemibold
		}
		if part == layout.pad || j == 0 {
			c.LabelAligned(num, box(r.X, y, g-22, h), numberStyle, gfx.AlignEnd)
		} else {
			c.Fill(box(r.X+g-29, y+h/2, 6, 1), m.number)
		}
		content := box(r.X+g-9, y, width+9, h)
		if k != core.Same {
			bg, bar := m.rowBG[k], float32(3)
			if current {
				bg, bar = m.activeBG[k], 4
			}
			c.Rounded(content, 4, bg)
			c.Fill(box(content.X, content.Y, bar, h), m.ink(k))
		}
		spans := inlineSpans
		if a == m.changeCursor.row && len(m.changeCursor.spans[i]) > 0 {
			spans = m.changeCursor.spans[i]
		} else if k == core.Edit && m.result != nil && (j == 0 || part == 0) {
			other, _ := m.docs[1-i].doc.Line(int(row.Line[1-i]))
			if i == 0 {
				spans = core.Inline(s, other, m.options)[0]
			} else {
				spans = core.Inline(other, s, m.options)[1]
			}
		}
		inlineSpans = spans
		start := r.X + g
		c.Clip(box(start, y, width, h))

		index := m.docs[i].doc.Long[n]
		total := index.Column(s, len(s))
		ending := m.endingLabel(k, e)
		offset := m.lineOffset(i, total, ending)
		left := int(float64(offset) / float64(cell))
		from := index.At(left)
		limit, base, columns := len(s), 0, -1
		if m.geo.wrap {
			var last core.Stop
			from, last = layout.segment(s, index, part)
			limit, base, left, offset = last.Byte, from.Column, from.Column, 0
			columns = last.Column - from.Column
			if part+1 < layout.pad+layout.parts {
				ending = ""
			}
		}
		xAt := func(column int) float32 { return columnX(start, cell, offset, column-base) }
		spanRect := func(p core.Span) gfx.Rect {
			if m.geo.wrap {
				p.Start = max(from.Byte, p.Start)
				p.Stop = min(limit, p.Stop)
			}
			if p.Start < 0 || p.Stop > len(s) || p.Start >= p.Stop {
				return gfx.Rect{}
			}
			column := index.Column(s, p.Start)
			return box(xAt(column), y+2, float32(index.Column(s, p.Stop)-column)*cell, h-4)
		}
		// 不透明底色按修改、搜索、选区的顺序覆盖，避免重叠时正文失去对比度。
		if k == core.Add || k == core.Remove {
			end := total
			if m.geo.wrap {
				end = base + columns
			}
			if end > base {
				right := min(start+width+4, xAt(end)+3)
				if right > start {
					c.Rounded(box(start, y+2, right-start, h-4), 4, alpha(m.ink(k), .14))
				}
			}
		}
		for ordinal, p := range spans {
			rect := spanRect(p)
			if rect.Width > 0 {
				c.Rounded(rect, 3, m.inline)
				c.Fill(box(rect.X, rect.Y+rect.Height-1, rect.Width, 1), m.underline)
				if a == m.changeCursor.row && len(m.changeCursor.spans[i]) > 0 && ordinal == m.changeCursor.index {
					c.RoundedOutline(rect, 2, 1, m.accent(i))
				}
			}
		}
		visible, skip, bytes := segment(s[from.Byte:limit], left-from.Column, int(width/cell)+3, m.white)
		skip += from.Column
		px := xAt(skip)
		if m.matches != nil && m.matches[i] != nil {
			// 按可见部分顺序累加列宽，密集命中时不重复度量整段前缀。
			cursor, col := from.Byte, from.Column
			m.matches[i].Visible(n, from.Byte, from.Byte+bytes, func(p core.Span) {
				span := displaySpan(s, index, p)
				start, stop := max(from.Byte, span.Start), min(from.Byte+bytes, span.Stop)
				current := m.hitSide == i && m.hit.Line == n && m.hit.Span == p
				// 多个命中可能属于同一字素，避免重叠导致列宽重复累加或覆盖当前高亮。
				if start < cursor {
					if !current && stop <= cursor {
						return
					}
					if !current {
						start = cursor
					} else {
						cursor, col = start, index.Column(s, start)
					}
				}
				col += core.Width(s[cursor:start])
				w := core.Width(s[start:stop])
				rect := box(xAt(col), y+2, float32(w)*cell, h-4)
				if w > 0 {
					if current {
						c.RoundedBorder(rect, 2, 1, m.matchEdge, m.match)
					} else {
						c.Fill(rect, m.otherMatch)
					}
				}
				cursor, col = stop, col+w
			})
		}
		var selected gfx.Rect
		if m.selection.side == i {
			color := t.Selection
			selected = spanRect(m.selected(n, len(s)))
			a, b := m.selection.from, m.selection.to
			if a.Line > b.Line || a.Line == b.Line && a.Start > b.Start {
				a, b = b, a
			}
			if limit == len(s) && e != "" && n >= a.Line && (n < b.Line || n == b.Line && b.Start > len(s)) {
				c.Fill(box(xAt(total), y+2, cell, h-4), color)
			}

		}
		textBox := box(px, y, width+cell*12, h)
		drawSegment(c, visible, textBox, style, cell, columns)
		if selected.Width > 0 {
			c.Fill(selected, t.Selection)
			c.Clip(selected)
			selectedStyle := style
			selectedStyle.Color = t.SelectionForeground
			drawSegment(c, visible, textBox, selectedStyle, cell, columns)
			c.Unclip()
		}
		if m.selection.side == i && d.State.Focused && m.selection.to.Line == n && (!m.geo.wrap || m.selection.to.Start >= from.Byte && (limit == len(s) || m.selection.to.Start < limit)) {
			col := index.Column(s, min(len(s), m.selection.to.Start))
			c.Fill(box(xAt(col), y+3, 1.5, h-6), t.Primary)
		}
		lineW := float32(total) * cell
		if ending != "" {
			color := t.MutedForeground
			if k == core.End {
				color = t.Foreground
			}
			c.Label(ending, box(xAt(total)+6, y, 44, h), gfx.TextStyle{Size: 12, Weight: gfx.WeightMedium, Mono: true, Color: color})
			lineW += endingWidth
		}
		c.Unclip()
		if !m.geo.wrap {
			maxWidth = max(maxWidth, lineW)
		}
		label := kinds[k]
		if k == core.End {
			label += " " + ending
		}
		if m.result == nil && k == core.Same {
			label = "原文"
		}
		if current {
			label += "，当前差异"
		}
		c.Container(content, gfx.RoleGroup, fmt.Sprintf("%s第%d行 %s %s", sides[i], n, label, visible))
	}
	m.maxX[i] = max(0, maxWidth-width+4)
	m.x[i] = min(m.x[i], m.maxX[i])
	if m.maxX[i] > 0 {
		c.HitWithOptions(m.handlers[i].Parts().At(0), box(r.X, r.Y+r.Height-12, r.Width-barWidth, 12), sides[i]+"水平滚动条", gfx.HitOptions{Cursor: gfx.PointerCursorDefault, SkipTab: true})
		track := width
		w := max(26, track*width/maxWidth)
		height, color := float32(6), m.thumb
		if c.Hovered() == m.handlers[i].Parts().At(0) {
			height, color = 8, m.hoverThumb
		}
		if m.drag == 2 && m.active == i {
			height, color = 8, t.Primary
		}
		c.Rounded(box(r.X+g+m.x[i]/m.maxX[i]*(track-w), r.Y+r.Height-6-height/2, w, height), height/2, color)
	}
	m.drawScrollTrack(c, i)
}

func (m *model) drawScrollTrack(c *gfx.Canvas, i int) {
	if !m.scrollSide(i) || (!m.scrollable() && !m.hasOverview()) {
		return
	}
	track, thumb := m.verticalBar(i)
	c.HitWithOptions(m.handlers[i].Parts().At(2), track, "垂直滚动条与差异概览", gfx.HitOptions{Cursor: gfx.PointerCursorDefault, SkipTab: true})
	c.Fill(track, m.track)
	if m.hasOverview() {
		m.overview(c, track)
	}
	if m.scrollable() {
		color := m.thumb
		if c.Hovered() == m.handlers[i].Parts().At(2) || m.drag == dragVertical {
			thumb.X--
			thumb.Width += 2
			color = m.hoverThumb
		}
		if m.drag == dragVertical {
			color = m.accent(0)
		}
		c.Rounded(box(thumb.X-1, thumb.Y, thumb.Width+2, thumb.Height), 5, m.track)
		c.Rounded(thumb, 4, color)
	}
}

// 只将完整可见字素交给渲染器，避免超长文本进入原生单行布局。
func segment(s string, left, w int, white bool) (string, int, int) {
	var b strings.Builder
	skip, col, end := 0, 0, 0
	g := uniseg.NewGraphemes(s)
	for col < left+w && g.Next() {
		t := g.Str()
		end += len(t)
		size := g.Width()
		if t == "\t" {
			size = 4
			t = "    "
			if white {
				t = "→   "
			}
		} else if white && strings.TrimSpace(t) == "" {
			switch t {
			case " ":
				t = "·"
			case "　":
				t = "□ "
			default:
				t = "␣"
			}
		} else if len(t) == 1 && unicode.IsControl(rune(t[0])) {
			t = "�"
			size = 1
		}
		if col+size <= left {
			skip = col + size
		} else if col < left+w {
			b.WriteString(t)
		}
		col += size
	}
	return b.String(), skip, end
}

const (
	barWidth       = 14
	rightInset     = barWidth + 12
	minThumbHeight = 40
)

func (m *model) scrollSide(i int) bool { return i == 1 || m.docs[1].doc == nil }
func (m *model) hasOverview() bool     { return m.result != nil && len(m.result.Blocks) > 0 }

// 滑块按筛选后的行数计算。拖动和绘制共用同一行程，最小高度不会影响首尾定位。
func (m *model) verticalBar(i int) (gfx.Rect, gfx.Rect) {
	r := m.bounds[i]
	track := box(r.X+r.Width-barWidth, r.Y, barWidth, r.Height)
	h := min(r.Height, max(float32(minThumbHeight), r.Height*float32(m.rows)/float32(max(1, m.length()))))
	fraction := float64(m.top) / float64(max(1, m.length()-m.rows))
	if m.geo.wrap {
		end := m.bottom()
		span := m.progress(end)
		if span > 0 {
			fraction = m.progress(m.origin()) / span
			visible := m.progress(m.screenAt(m.rows)) - m.progress(m.origin())
			h = min(r.Height, max(float32(minThumbHeight), r.Height*float32(visible/(visible+span))))
		}
	}
	y := r.Y + (r.Height-h)*float32(fraction)
	return track, box(track.X+3, y, 8, h)
}

func (m *model) overview(c *gfx.Canvas, r gfx.Rect) {
	x := r.X + 1
	blocks := m.result.Blocks
	c.Container(box(x, r.Y, 12, r.Height), gfx.RoleGroup, fmt.Sprintf("差异概览，共 %d 处，F7 下一处，Shift+F7 上一处", len(blocks)))
	scale := float64(r.Height) / float64(m.result.Len())
	if m.length() > 0 {
		// 用下一行的起点当作视口终点，包含最后一条折叠提示覆盖的全部行。
		boundary := func(j int) int {
			if j >= m.length() {
				return m.result.Len()
			}
			a := m.at(j)
			if a < 0 {
				return -a - 1
			}
			return a
		}
		start, end := boundary(m.top), boundary(m.screenAt(m.rows).row)
		y := min(r.Height-3, float32(float64(start)*scale))
		h := max(3, float32(float64(end)*scale)-y)
		c.Fill(box(x, r.Y+y, 12, h), alpha(m.accent(0), .20))
		c.Fill(box(x, r.Y+y, 2, h), m.accent(0))
	}
	// 三像素内合并着色，跳过整个区间，绘制次数受视口高度约束。
	for j := 0; j < len(blocks); {
		a := blocks[j]
		y := float64(a) * scale
		c.Fill(box(x, r.Y+min(r.Height-3, float32(y)), 12, 3), m.ink(m.result.Row(a).Kind))
		j = sort.SearchInts(blocks, max(a+1, int((y+3)/scale)))
	}
	if m.current >= 0 {
		a := blocks[m.current]
		y := r.Y + min(r.Height-7, max(0, float32(float64(a)*scale)-3))
		c.Fill(box(x, y, 12, 7), m.palette.Foreground)
		c.Fill(box(x+1, y+2, 10, 3), m.ink(m.result.Row(a).Kind))
	}
}

// 展开后让原来的提示行对准第一条隐藏行，接近文件末尾时贴底。
func (m *model) unfold(j int) {
	first, offset := -m.at(j)-1, m.screenOffset(screenPos{j, 0})
	m.filter(0)
	m.setOrigin(m.shift(screenPos{first, 0}, -offset))
	m.clamp()
}

const endingWidth = 50

func (m *model) endingLabel(k core.Kind, end string) string {
	if k != core.End && !m.white {
		return ""
	}
	if k != core.End && end == "" {
		return ""
	}
	return endName(end)
}
func endName(end string) string {
	switch end {
	case "\n":
		return "LF"
	case "\r":
		return "CR"
	case "\r\n":
		return "CRLF"
	}
	return "无换行"
}

func (m *model) lineOffset(i, columns int, end string) float32 {
	w := float32(columns) * m.cell
	if end != "" {
		w += endingWidth
	}
	if w <= m.bounds[i].Width-m.gutter(i)-rightInset {
		return 0
	}
	return m.x[i]
}

func (m *model) documentMark(d *ui.DrawContext, side int) {
	c, x, y := d.Canvas, d.Rect.X+24, d.Rect.Y+4
	ink := m.accent(side)
	c.Rounded(box(x+7, y+6, 80, 84), 10, alpha(ink, .10))
	c.RoundedBorder(box(x, y, 80, 84), 10, 1, alpha(ink, .38), d.Theme.Background)
	for j, w := range []float32{36, 54, 40, 52, 30} {
		yy := y + 14 + float32(j)*12
		col := alpha(ink, .26)
		if j == 2 {
			w += float32(side) * 13
			c.Rounded(box(x+5, yy-4, 70, 12), 3, alpha(ink, .12))
			col = ink
		}
		c.Rounded(box(x+13, yy, w, 4), 2, col)
	}
}
