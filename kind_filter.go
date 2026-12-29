package main

import (
	"github.com/vivaui/viva/ui"
	"strings"
	"txt-compare/internal/core"
)

func (m *model) editKinds() {
	if m.result == nil {
		return
	}
	m.kindsOpen = true
	for k := core.Edit; k <= core.End; k++ {
		m.selectedKinds[k] = m.kindMask.Includes(k)
	}
}
func (m *model) kindNames() string {
	var names []string
	for k := core.Edit; k <= core.End; k++ {
		if m.kindMask.Includes(k) {
			names = append(names, kinds[k])
		}
	}
	return strings.Join(names, "、")
}

func (m *model) kindDialog() {
	ui.Modal(&m.kindsOpen, "差异类型", ui.ModalSpec{Width: 384}, func() {
		ui.Column().FillWidth().Gap(12).DrawOver(dialogHeading("差异类型")).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Text("选择正文显示的变更行").Muted().FontSize(13)
				ui.Spacer()
				for j, label := range []string{"全选", "清空"} {
					if ui.Button(label).Small().Ghost().Clicked() {
						for k := core.Edit; k <= core.End; k++ {
							m.selectedKinds[k] = j == 0
						}
					}
				}
			})
			var mask core.KindMask
			for k := core.Edit; k <= core.End; k++ {
				ui.KeyInt(int(k))
				ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
					ui.Row().Size(4, 18).Radius(2).Background(m.ink(k))
					ui.Checkbox(&m.selectedKinds[k], kinds[k])
					ui.Spacer()
					ui.Textf("%d 行", m.result.Counts[k]).Mono().Muted().FontSize(13)
				})
				if m.selectedKinds[k] {
					mask |= 1 << k
				}
			}
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				if mask == 0 {
					ui.Text("请至少选择一项").Color(m.palette.Danger).FontSize(13)
				}
				ui.Spacer()
				if ui.Button("取消").Ghost().Clicked() {
					m.kindsOpen = false
				}
				if ui.Button("应用筛选").Disabled(mask == 0).Clicked() {
					if mask == 1<<core.Edit|1<<core.Add|1<<core.Remove|1<<core.End {
						mask = 0
					}
					m.kindMask = mask
					mode := 1
					if m.mode == 2 {
						mode = 2
					}
					m.filter(mode)
					m.kindsOpen = false
				}
			})
		})
	}, nil)
	if !m.kindsOpen {
		ui.After(m.advance)
	}
}
