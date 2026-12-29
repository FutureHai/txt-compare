package main

import (
	"fmt"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"regexp/syntax"
	"strconv"
	"strings"
	"txt-compare/internal/core"
	"unicode/utf8"
)

const bothSides = 2
const resultPageSize = 5

// 两侧独立保留紧凑命中索引。序号先左后右，分页和跳转不展开全部命中。
type searchResults [2]*core.Matches

func (r *searchResults) Len() int {
	if r == nil {
		return 0
	}
	return r.count(0) + r.count(1)
}
func (r *searchResults) count(side int) int {
	if r[side] == nil {
		return 0
	}
	return r[side].Len()
}

func regexReason(err error) string {
	if e, ok := err.(*syntax.Error); ok {
		switch e.Code {
		case syntax.ErrMissingBracket:
			return "缺少 ]"
		case syntax.ErrMissingParen:
			return "缺少 )"
		case syntax.ErrUnexpectedParen:
			return "多余的 )"
		case syntax.ErrInvalidCharClass, syntax.ErrInvalidCharRange:
			return "字符范围无效"
		case syntax.ErrInvalidEscape, syntax.ErrTrailingBackslash:
			return "转义符无效"
		case syntax.ErrInvalidNamedCapture:
			return "分组名称无效"
		case syntax.ErrInvalidPerlOp:
			return "不支持该语法"
		case syntax.ErrInvalidRepeatSize, syntax.ErrMissingRepeatArgument, syntax.ErrInvalidRepeatOp:
			return "重复表达式无效"
		case syntax.ErrLarge, syntax.ErrNestingDepth:
			return "表达式过于复杂"
		}
	}
	return "请检查表达式"
}

func (r *searchResults) at(n int) (int, core.Hit) {
	for i, m := range r {
		if m == nil {
			continue
		}
		if n < m.Len() {
			return i, m.Hit(n)
		}
		n -= m.Len()
	}
	return 0, core.Hit{}
}

func (m *model) searches(i int) bool { return m.findSide == bothSides || m.findSide == i }

func (m *model) searchOptions() {
	changed := ui.Checkbox(&m.ignoreCase, "忽略大小写").Changed()
	if ui.Checkbox(&m.wholeWord, "全词").Changed() {
		changed = true
	}
	if ui.Checkbox(&m.useRegex, "正则").Tooltip("Go 正则表达式，逐行匹配，跳过空匹配").Changed() {
		changed = true
	}
	if ui.Checkbox(&m.onlyDiff, "仅差异").Disabled(m.result == nil && !m.onlyDiff).Tooltip("只查找全文的变更行").Changed() {
		changed = true
	}
	if changed {
		m.resetFind()
		m.fieldFocus = true
		if m.query != "" {
			m.find(1)
		}
	}
}

// 只取命中附近的片段，即使原文或匹配长达数十 MiB 也不复制整行。
func matchPreview(line string, index core.Index, h core.Span) (string, string, string) {
	start := max(0, h.Start-22)
	end := min(len(line), h.Start+100)
	for start < h.Start && !utf8.RuneStart(line[start]) {
		start++
	}
	for end < len(line) && !utf8.RuneStart(line[end]) {
		end++
	}
	start = clusterBoundary(line, index, start, true)
	end = clusterBoundary(line, index, end, false)
	clean := func(t string) string { return strings.ReplaceAll(t, "\t", "  ") }
	before, hit, after := clean(line[start:h.Start]), clean(line[h.Start:min(end, h.Stop)]), clean(line[min(end, h.Stop):end])
	if start > 0 {
		before = "…" + before
	}
	if end < len(line) {
		if h.Stop > end {
			hit += "…"
		} else {
			after += "…"
		}
	}
	return before, hit, after
}

func (m *model) resultKey(e gfx.KeyEvent) gfx.EventResult {
	if !m.resultList || e.Release || e.Modifiers != 0 {
		return gfx.EventResult{}
	}
	switch e.Key {
	case gfx.KeyPageUp:
		m.resultStart = max(0, m.resultStart-resultPageSize)
	case gfx.KeyPageDown:
		if m.resultStart+resultPageSize < m.matches.Len() {
			m.resultStart += resultPageSize
		}
	default:
		return gfx.EventResult{}
	}
	return handled
}

func (m *model) chooseResult(index int) {
	m.showMatch(index)
	m.resultList = false
	m.fieldFocus = true
}

func (m *model) resultsButton() {
	total := m.matches.Len()
	b := ui.Button("结果").Ghost().Small().Label("查找结果").Disabled(total == 0).Tooltip("查看全部匹配")
	if b.Clicked() {
		m.resultList = !m.resultList
		m.resultNumber, m.resultError = "", ""
		m.resultStart = (m.matchNumber - 1) / resultPageSize * resultPageSize
	}
	if ui.Popover(b, &m.resultList, ui.PopoverSpec{Title: "查找结果", Width: 548}, func() {
		ui.Column().FillWidth().Gap(4).Children(func() {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				for i := range 2 {
					if m.searches(i) {
						ui.Textf("%s %d", sides[i], m.matches.count(i)).FontSize(13).Bold().Color(m.accent(i))
					}
				}
				ui.Spacer()
				field := ui.TextField(&m.resultNumber, "匹配序号", "匹配序号").Width(112).Height(30).FontSize(13).OnKey(m.resultKey)
				if ui.Button("跳转").Small().Clicked() || field.Submitted() {
					n, err := strconv.Atoi(strings.TrimSpace(m.resultNumber))
					if err != nil || n < 1 || n > total {
						m.resultError = fmt.Sprintf("请输入 1 至 %d 的匹配序号", total)
					} else {
						m.chooseResult(n - 1)
					}
				}
			})
			if m.resultError != "" {
				statusText(m.resultError).Color(m.palette.Danger).FontSize(12)
			}
			for j := m.resultStart; j < min(total, m.resultStart+resultPageSize); j++ {
				ui.KeyInt(j)
				side, h := m.matches.at(j)
				line, _ := m.docs[side].doc.Line(h.Line)
				kind := "原文"
				if m.result != nil {
					kind = kinds[m.row(m.full(position{side, h.Line})).Kind]
				}
				idx := m.docs[side].doc.Long[h.Line]
				span := displaySpan(line, idx, h.Span)
				before, hit, after := matchPreview(line, idx, span)
				column := idx.Column(line, span.Start) + 1
				entry := ui.Button(fmt.Sprintf("匹配 %d，%s第 %d 行，%s", j+1, sides[side], h.Line, kind)).Ghost().FillWidth().Height(48)
				if m.matchNumber == j+1 {
					entry.Background(alpha(m.accent(side), .1))
				}
				entry.Children(func() {
					ui.Column().FillWidth().Gap(3).Children(func() {
						ui.Row().FillWidth().Gap(12).Children(func() {
							ui.Textf("%s  第 %d 行  第 %d 列", sides[side], h.Line, column).FontSize(13).Bold().Color(m.accent(side))
							ui.Text(kind).Muted().FontSize(13)
							ui.Spacer()
							ui.Textf("#%d", j+1).Mono().FontSize(12).Muted()
						})
						ui.Row().FillWidth().Items(ui.Center).Gap(0).Children(func() {
							if before != "" {
								ui.Text(before).Mono().FontSize(13)
							}
							ui.Text(hit).Mono().FontSize(13).Bold().Color(m.accent(side)).Background(alpha(m.accent(side), .15)).Shrink(1).Ellipsis()
							if after != "" {
								ui.Text(after).Mono().FontSize(13).Muted().Ellipsis().Grow(1)
							}
						})
					})
				})
				if entry.Clicked() {
					m.chooseResult(j)
				}
			}
			if total > resultPageSize {
				ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
					if ui.Button("首页").Small().Ghost().Disabled(m.resultStart == 0).Clicked() {
						m.resultStart = 0
					}
					ui.Column().Grow(1).Children(func() { pager(&m.resultStart, resultPageSize, total) })
					if ui.Button("末页").Small().Ghost().Disabled(m.resultStart+resultPageSize >= total).Clicked() {
						m.resultStart = (total - 1) / resultPageSize * resultPageSize
					}
				})
			}
		})
	}) {
		m.fieldFocus = true
	}
}
