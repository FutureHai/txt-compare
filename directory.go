package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/ui"
	"txt-compare/internal/core"
	"txt-compare/internal/icons"
)

func lineRange(first, last int32) string {
	if first == 0 {
		return "—"
	}
	if first == last {
		return fmt.Sprint(first)
	}
	return fmt.Sprintf("%d–%d", first, last)
}

// 目录只截取首个变更行的短片段，不把整条超长行传给布局引擎。
func excerpt(d *core.Document, line int32) string {
	s, _ := d.Line(int(line))
	if len(s) > 144 {
		n := 144
		for !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n] + "…"
	}
	if s == "" {
		return "（空行）"
	}
	return strings.ReplaceAll(s, "\t", "  ")
}

func (m *model) differenceList(n int) {
	const size = 5
	const follow = -1
	b := ui.Button("差异目录").Ghost().Height(30).Background(alpha(m.accent(0), .12)).Tooltip("展开差异目录")
	b.Children(func() {
		status := m.status()
		if m.kindMask != 0 {
			status = fmt.Sprintf("筛选 %d / %d 处", m.order.BlockCount(), n)
		}
		if m.docs[0].stale || m.docs[1].stale {
			if m.kindMask == 0 {
				status = fmt.Sprintf("%d 处差异", n)
			}
			status = "此前快照 · " + status
		}
		statusText(status).Bold().FontSize(13).Color(m.accent(0))
		ui.Icon(icons.ArrowUp).Size(14, 14).Color(m.accent(0))
	})
	if b.State().Focused {
		m.opener = &m.diffOpen
	}
	if !m.diffOpen {
		m.diffStart = max(0, m.current) / size * size
		m.diffKind, m.diffNumber, m.diffError = 0, "", ""
		if m.kindMask != 0 {
			m.diffKind = follow
			m.diffStart = m.order.BlockRank(max(0, m.current)) / size * size
		}
	}
	if b.Clicked() {
		m.diffOpen = !m.diffOpen
	}
	ui.Popover(b, &m.diffOpen, ui.PopoverSpec{Title: "差异目录", Width: 580}, func() {
		ui.Column().FillWidth().Gap(6).Children(func() {
			ui.Textf("比较 %s    左侧快照 %s    右侧快照 %s", m.comparedAt.Format("01-02 15:04:05"), m.docs[0].loadedAt.Format("15:04:05"), m.docs[1].loadedAt.Format("15:04:05")).Muted().FontSize(12)
			ui.Row().FillWidth().Gap(4).Items(ui.Center).Children(func() {
				tabButton := func(i int, name string, disabled bool) {
					tab := ui.Button(name).Ghost().Small().Disabled(disabled)
					if m.diffKind == i {
						tab.Background(alpha(m.accent(0), .12)).Color(m.accent(0))
					}
					if tab.Clicked() {
						m.diffKind = i
						m.diffStart = 0
						m.diffError = ""
					}
				}
				if m.kindMask != 0 {
					tabButton(follow, "跟随筛选", false)
				}
				for i, name := range []string{"全部", "修改", "新增", "删除", "换行"} {
					tabButton(i, name, m.result.CategorySize(core.Kind(i)) == 0)
				}
				ui.Spacer()
				field := ui.TextField(&m.diffNumber, "差异序号", "全文序号").Width(98).Height(30).FontSize(13)
				if ui.Button("跳转").Small().Clicked() || field.Submitted() {
					number, err := strconv.Atoi(strings.TrimSpace(m.diffNumber))
					if err != nil || number < 1 || number > n {
						m.diffError = fmt.Sprintf("请输入 1 至 %d 的全文差异序号", n)
					} else {
						m.jump(number - 1)
						m.diffOpen = false
					}
				}
			})
			if m.diffError != "" {
				statusText(m.diffError).FontSize(12).Color(m.palette.Danger)
			}
			if !m.diffOpen {
				return
			}
			mask := core.KindMask(0)
			var total int
			if m.diffKind == follow {
				mask = m.kindMask
				total = m.order.BlockCount()
				if total == 0 {
					ui.Text("所选类型没有差异").Muted().FontSize(13)
				}
			} else {
				total = m.result.CategorySize(core.Kind(m.diffKind))
			}
			for j := m.diffStart; j < min(total, m.diffStart+size); j++ {
				var index int
				if m.diffKind == follow {
					index = m.order.BlockIndex(j)
				} else {
					index = m.result.BlockIndex(core.Kind(m.diffKind), j)
				}
				ui.KeyInt(index)
				m.directoryRow(index, mask)
			}
			pager(&m.diffStart, size, total)
		})
	})
}

func (m *model) directoryRow(index int, mask core.KindMask) {
	info := m.result.FilteredBlockInfo(context.Background(), index, mask)
	side := 0
	if info.First[0] == 0 {
		side = 1
	}
	label := fmt.Sprintf("定位差异 %d，%s第 %d 行", index+1, sides[side], info.First[side])
	var stats []string
	for k := core.Edit; k <= core.End; k++ {
		if info.Counts[k] > 0 {
			stats = append(stats, fmt.Sprintf("%s %d 行", kinds[k], info.Counts[k]))
		}
	}
	b := ui.Button(label).Ghost().FillWidth().Height(54).Radius(6)
	if m.current == index {
		b.Background(alpha(m.accent(0), .12))
	}
	b.Children(func() {
		ui.Row().Width(4).Height(36).Radius(2).Background(m.ink(m.row(m.result.BlockTarget(index, mask)).Kind))
		ui.Column().Grow(1).Gap(3).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
				ui.Textf("#%d", index+1).Mono().Bold().FontSize(13).Color(m.accent(0))
				ui.Text(strings.Join(stats, "  ")).FontSize(13).Bold()
				ui.Spacer()
				ui.Textf("左 %s    右 %s", lineRange(info.First[0], info.Last[0]), lineRange(info.First[1], info.Last[1])).FontSize(12).Muted()
			})
			summary := excerpt(m.docs[side].doc, info.First[side])
			if info.Counts[core.Edit] > 0 {
				summary += " → " + excerpt(m.docs[1].doc, info.First[1])
			}
			if info.Counts[core.End] > 0 {
				_, a := m.docs[0].doc.Line(int(info.First[0]))
				_, b := m.docs[1].doc.Line(int(info.First[1]))
				summary = m.endingLabel(core.End, a) + " → " + m.endingLabel(core.End, b) + "   " + summary
			}
			ui.Text(summary).Mono().FontSize(12).Muted().FillWidth().Ellipsis()
		})
	})
	if b.Clicked() {
		m.jump(index)
		m.diffOpen = false
	}
}
