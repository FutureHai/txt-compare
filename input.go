package main

import (
	"github.com/vivaui/viva/gfx"
	"sort"
	"strings"
	"txt-compare/internal/core"
)

var handled = gfx.EventResult{Handled: true, Repaint: true}

func (m *model) resize(e gfx.PointerEvent) gfx.EventResult {
	if e.Kind == gfx.PointerUp {
		m.saveReading()
		return handled
	}
	if e.Kind == gfx.PointerDown || e.Captured {
		m.split = max(.1, min(.9, (e.X-paneSpacing/2)/max(1, e.Viewport.Width-paneSpacing)))
		if e.ClickCount == 2 {
			m.split = .5
		}
		return handled
	}
	return gfx.EventResult{}
}
func (m *model) splitKey(e gfx.KeyEvent) gfx.EventResult {
	// 自绘分隔条持有焦点时，ViVa 不再回调窗口按键处理器。
	if result := m.shortcut(e); result.Handled {
		return result
	}
	if e.Release || e.Modifiers != 0 || m.overlay() {
		return gfx.EventResult{}
	}
	switch e.Key {
	case gfx.KeyLeft:
		m.split = max(.1, m.split-.03)
	case gfx.KeyRight:
		m.split = min(.9, m.split+.03)
	case gfx.KeyHome:
		m.split = .5
	default:
		return gfx.EventResult{}
	}
	m.saveReading()
	return handled
}
func (m *model) scroll(i int, e gfx.ScrollEvent) gfx.EventResult {
	dx, dy := e.DeltaX, e.DeltaY
	if e.Modifiers&gfx.ModifierShift != 0 && dx == 0 {
		dx, dy = dy, 0
	}
	if !e.Precise && dy != 0 && dy < m.lh() && dy > -m.lh() {
		if dy > 0 {
			dy = m.lh()
		} else {
			dy = -m.lh()
		}
	}
	m.wheel += dy
	steps := int(m.wheel / m.lh())
	m.wheel -= float32(steps) * m.lh()
	m.moveScreen(steps)
	m.x[i] = min(m.maxX[i], max(0, m.x[i]+dx))
	return handled
}

const dragVertical = 4

func (m *model) pointer(i int, e gfx.PointerEvent) gfx.EventResult {
	r := m.bounds[i]
	if e.Kind == gfx.PointerExit {
		return gfx.EventResult{}
	}
	if e.Kind == gfx.PointerUp {
		m.stopDrag()
		return handled
	}
	if e.Kind == gfx.PointerDown && e.Button == gfx.PointerButtonSecondary {
		m.openTextMenu(i, e.X, e.Y)
		return handled
	}
	if e.Kind == gfx.PointerDown {
		m.stopDrag()
		m.active = i
		m.drag = 1

		track, thumb := m.verticalBar(i)
		if m.scrollSide(i) && e.X >= track.X && (m.scrollable() || m.hasOverview()) {
			// 与绘制顺序一致，按住滑块后跨过标记也只滚动。
			if m.scrollable() && e.Y >= thumb.Y && e.Y < thumb.Y+thumb.Height && e.X >= thumb.X-1 && e.X < thumb.X+thumb.Width+1 {
				m.drag = dragVertical
				m.dragY = e.Y - thumb.Y
				return handled
			}
			if j := m.markerAt(track, e.Y); j >= 0 {
				m.drag = 0
				m.jump(j)
				return handled
			}
			m.drag = dragVertical
			m.dragY = thumb.Height / 2
		} else if e.Y > r.Y+r.Height-12 && m.maxX[i] > 0 {
			m.drag = 2
		} else {
			offset := int((e.Y - r.Y) / m.lh())
			j := m.screenAt(offset).row
			if j >= m.length() || offset >= m.rows {
				m.stopDrag()
				return handled
			}
			if a := m.at(j); a < 0 {
				m.stopDrag()
				m.unfold(j)
				return handled
			}
			if e.Modifiers&gfx.ModifierShift == 0 || m.selection.side != i {
				m.selection = selection{side: i}
			}
			m.changeCursor = inlineCursor{}
			m.selection.vertical = false
		}
	} else if m.drag == 0 || !e.Captured {
		return gfx.EventResult{}
	}
	if m.drag == 2 {
		p := (e.X - r.X - m.gutter(i)) / (r.Width - m.gutter(i) - rightInset)
		m.x[i] = max(0, min(m.maxX[i], p*m.maxX[i]))
		return handled
	}
	if m.drag == dragVertical {
		track, thumb := m.verticalBar(i)
		travel := track.Height - thumb.Height
		if travel > 0 {
			p := max(0, min(1, float64(e.Y-track.Y-m.dragY)/float64(travel)))
			m.seek(p)
		}
		return handled
	}
	m.dragTo(i, e.X, e.Y)
	if e.Kind == gfx.PointerDown && e.ClickCount >= 2 && m.selection.to.Line > 0 {
		line, _ := m.docs[i].doc.Line(m.selection.to.Line)
		m.selection.from = m.selection.to
		m.selection.from.Start = 0
		m.selection.to.Start = len(line)
	}
	if e.Kind == gfx.PointerMove && m.selection.from.Line > 0 {
		m.dragX, m.dragY = e.X, e.Y
		m.dragScroll(i)
	}
	return handled
}
func (m *model) selected(n, length int) core.Span {
	a, b := m.selection.from, m.selection.to
	if a.Line > b.Line || a.Line == b.Line && a.Start > b.Start {
		a, b = b, a
	}
	if n < a.Line || n > b.Line {
		return core.Span{}
	}
	p := core.Span{Stop: length}
	if n == a.Line {
		p.Start = a.Start
	}
	if n == b.Line {
		p.Stop = min(length, b.Start)
	}
	return p
}
func (m *model) shortcut(e gfx.KeyEvent) gfx.EventResult {
	if m.report.open {
		return gfx.EventResult{}
	}
	if m.resultList {
		return m.resultKey(e)
	}
	if !e.Release && e.Modifiers == 0 && !m.linesOpen && !m.popup.open && !m.historyOpen && !m.encOpen && !m.replacing() && m.info == "" {
		if e.Key == gfx.KeyEscape {
			for j, open := range m.menus {
				if open {
					m.menuFocus = j
					m.menus[j] = false
					return handled
				}
			}
		}
		if e.Key == gfx.KeyDown && m.opener != nil && !m.overlay() {
			*m.opener = true
			return handled
		}
		if e.Key == gfx.KeyLeft || e.Key == gfx.KeyRight {
			for j, open := range m.menus {
				if !open && (m.overlay() || m.opener != &m.menus[j]) {
					continue
				}
				step := 1
				if e.Key == gfx.KeyLeft {
					step = -1
				}
				next := (j + step + len(m.menus)) % len(m.menus)
				m.menuFocus = next
				m.menus[j], m.menus[next] = false, open
				return handled
			}
		}
	}
	if e.Release || m.overlay() {
		return gfx.EventResult{}
	}
	if e.Key == gfx.KeyF10 && e.Modifiers == gfx.ModifierShift && m.pane >= 0 {
		m.keyboardMenu(m.pane)
		return handled
	}
	if e.Key == gfx.KeyF8 && e.Modifiers&^gfx.ModifierShift == 0 {
		step := 1
		if e.Modifiers != 0 {
			step = -1
		}
		m.moveInline(m.inlineRow(), step)
		return handled
	}
	if e.Key == gfx.KeyF7 && e.Modifiers&^gfx.ModifierShift == 0 {
		if e.Modifiers&gfx.ModifierShift != 0 {
			m.next(-1)
		} else {
			m.next(1)
		}
		return handled
	}
	if e.Key == gfx.KeyEscape && e.Modifiers == 0 {
		switch {
		case m.findOpen:
			m.endSearch()
		case m.exporting != nil:
			m.cancelReport()
		case m.cancelCopy != nil:
			m.cancelDifferenceCopy()
		case m.selection.from.Line != 0 && m.selection.from != m.selection.to:
			m.stopDrag()
			m.selection = selection{}
		case m.cancelCompare != nil:
			m.stopComparison()
		default:
			return gfx.EventResult{}
		}
		return handled
	}
	mod := e.Modifiers &^ gfx.ModifierShift
	if mod != gfx.ModifierControl && mod != gfx.ModifierMeta {
		return gfx.EventResult{}
	}
	if e.Modifiers&gfx.ModifierShift != 0 && e.Text != "+" && e.Text != "=" {
		return gfx.EventResult{}
	}
	switch strings.ToLower(e.Text) {
	case "v":
		if m.findOpen && m.pane < 0 {
			return gfx.EventResult{}
		}
		m.paste(-1)
	case "r":
		m.reloadBoth()
	case "a", "c":
		// 只在原文真正持有焦点时接管系统编辑快捷键，输入框仍走原生编辑路径。
		if m.pane < 0 {
			return gfx.EventResult{}
		}
		if strings.EqualFold(e.Text, "a") {
			m.selectAll(m.pane)
			return handled
		}
		if m.writingCopy {
			return handled
		}
		m.cancelDifferenceCopy()
		if m.selection.side == m.pane {
			if s := m.copyText(); s != "" {
				return gfx.EventResult{Handled: true, ClipboardText: s}
			}
		}
		return gfx.EventResult{}
	case "o":
		m.pick(-1)
	case "f":
		m.startSearch(false)
	case "g":
		m.startSearch(true)
	case "+", "=":
		m.setFont(m.font + 1)
	case "-":
		m.setFont(m.font - 1)
	case "0":
		m.setFont(defaultFont)
	default:
		return gfx.EventResult{}
	}
	return handled
}
func (m *model) keys(i int, e gfx.KeyEvent) gfx.EventResult {
	if e.Release || m.overlay() {
		return gfx.EventResult{}
	}
	m.active = i
	if e.Modifiers&gfx.ModifierShift != 0 && e.Modifiers&gfx.ModifierAlt == 0 && m.extend(i, e) {
		return handled
	}
	if v := m.shortcut(e); v.Handled {
		return v
	}
	if e.Modifiers != 0 && !((e.Key == gfx.KeyHome || e.Key == gfx.KeyEnd) && (e.Modifiers == gfx.ModifierControl || e.Modifiers == gfx.ModifierMeta)) {
		return gfx.EventResult{}
	}
	switch e.Key {
	case gfx.KeyEnter:
		for j := m.top; m.visibleRow(j); j++ {
			if m.at(j) < 0 {
				m.unfold(j)
				return handled
			}
		}
		return gfx.EventResult{}
	case gfx.KeyDown:
		m.moveScreen(1)
	case gfx.KeyUp:
		m.moveScreen(-1)
	case gfx.KeyLeft:
		m.x[i] = max(0, m.x[i]-60)
	case gfx.KeyRight:
		m.x[i] = min(m.maxX[i], m.x[i]+60)
	case gfx.KeyPageUp:
		m.moveScreen(-m.rows)
	case gfx.KeyPageDown:
		m.moveScreen(m.rows)
	case gfx.KeyHome:
		m.x[i] = 0
		if e.Modifiers != 0 {
			m.setOrigin(screenPos{})
		}
	case gfx.KeyEnd:
		m.x[i] = m.maxX[i]
		if e.Modifiers != 0 {
			m.setOrigin(m.bottom())
		}
	default:
		return gfx.EventResult{}
	}
	m.clamp()
	return handled
}

func (m *model) overlay() bool {
	if m.report.open || m.kindsOpen || m.resultList || m.linesOpen || m.popup.open || m.historyOpen || m.findOpen && m.sideOpen || m.encOpen || m.replacing() || m.info != "" || m.diffOpen || m.viewOpen || m.themeOpen || m.ruleOpen {
		return true
	}
	for _, open := range m.menus {
		if open {
			return true
		}
	}
	return false
}

func (m *model) markerAt(track gfx.Rect, y float32) int {
	if !m.hasOverview() || track.Height <= 0 {
		return -1
	}
	scale := float64(track.Height) / float64(m.result.Len())
	a := float64(y-track.Y) / scale
	b := m.result.Blocks
	j := sort.Search(len(b), func(j int) bool { return float64(b[j]) >= a })
	if j > 0 && (j == len(b) || a-float64(b[j-1]) <= float64(b[j])-a) {
		j--
	}
	if max(a-float64(b[j]), float64(b[j])-a)*scale <= 4 {
		return j
	}
	return -1
}
