package main

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"sort"
	"strings"
	"txt-compare/internal/core"
)

type textPopup struct {
	open      bool
	side, row int
	at        gfx.Point
}

func (m *model) openTextMenu(i int, x, y float32) {
	r := m.bounds[i]
	j := int((y - r.Y) / m.lh())
	pos := m.screenAt(j)
	if j < 0 || j >= m.rows || pos.row >= m.length() {
		return
	}
	a := m.at(pos.row)
	if a < 0 {
		return
	}
	m.stopDrag()
	m.popup = textPopup{true, i, a, gfx.Point{X: x, Y: y}}
}

func (m *model) keyboardMenu(i int) {
	r := m.bounds[i]
	j := m.top
	if s := m.selection; s.side == i && s.to.Line > 0 {
		if target, ok := m.locate(m.full(position{i, s.to.Line})); ok && m.visibleRow(target) {
			j = target
		}
	}
	for ; m.visibleRow(j); j++ {
		if a := m.at(j); a >= 0 && m.row(a).Line[i] != 0 {
			m.openTextMenu(i, r.X+m.gutter(i), r.Y+(float32(max(0, m.screenOffset(screenPos{j, 0})))+.5)*m.lh())
			return
		}
	}
}

func (m *model) textMenu(b ui.Box, i int) {
	if !m.popup.open || m.popup.side != i {
		return
	}
	p := m.popup
	row := m.row(p.row)
	n := row.Line[i]
	selected := ""
	if m.selection.side == i {
		selected = m.copyText()
	}
	ui.ContextMenuAt(b, &m.popup.open, p.at, func(list *ui.MenuItems) {
		list.WidthRange(186, 260)
		list.RowHeight(30)
		action := func(name string, ok bool, fn func()) {
			if list.Item(name).Disabled(!ok).Clicked() {
				ui.After(fn)
			}
		}
		action("复制选中文本", selected != "" && !m.writingCopy, func() { m.copyTextNow(selected) })
		action("全选", m.docs[i].doc.Count() > 0, func() { m.focus = i; m.selectAll(i) })
		action("复制当前行", n > 0 && !m.writingCopy, func() { m.copyTextNow(originalLines(m.docs[i].doc, n, n)) })
		if m.result != nil && row.Kind != core.Same {
			list.Separator()
			block := sort.SearchInts(m.result.Blocks, p.row+1) - 1
			start := m.row(m.result.Blocks[block])
			for kind := copyLeft; kind <= copyBoth; kind++ {
				action(copyNames[kind], !m.writingCopy && (kind == copyBoth || start.Line[kind] != 0), func() { m.copyDifference(block, kind) })
			}
		}
		list.Separator()
		action("查找选中文本", selected != "" && !strings.ContainsAny(selected, "\r\n"), func() {
			m.startSearch(false)
			m.findSide = i
			m.query = selected
			m.find(1)
		})
		action("定位到行…", m.docs[i].doc.Count() > 0, func() { m.startSearch(true); m.findSide = i })
		if m.hasOverview() {
			list.Separator()
			action("上一个差异", m.canNavigate(), func() { m.next(-1) })
			action("下一个差异", m.canNavigate(), func() { m.next(1) })
		}
		if m.docs[i].path != "" {
			list.Separator()
			action("文件信息…", true, func() { m.showFileInfo(i) })
		}
	})
	if !m.popup.open {
		ui.After(m.advance)
	}
}
