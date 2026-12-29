package main

import (
	"github.com/vivaui/viva/ui"
	"strconv"
	"strings"
)

const maxContextLines = 100

func (m *model) setContextLines(n int) {
	if m.contextLines == n {
		return
	}
	m.contextLines = n
	if m.mode == 2 && m.result != nil {
		m.filter(2)
	}
}
func (m *model) editContextLines() {
	m.linesOpen = true
	m.linesInput = strconv.Itoa(m.contextLines)
	m.linesError = ""
}
func (m *model) contextDialog() {
	ui.Modal(&m.linesOpen, "上下文行数", ui.ModalSpec{Width: 360}, func() {
		ui.Column().FillWidth().Gap(10).DrawOver(dialogHeading("上下文行数")).Children(func() {
			ui.Text("在每处差异前后各保留 0 至 100 行").FontSize(14)
			field := ui.TextField(&m.linesInput, "上下文行数", "默认 3 行").FillWidth()
			if m.linesError != "" {
				statusText(m.linesError).Color(m.palette.Danger)
			}
			ui.Row().FillWidth().Gap(8).Children(func() {
				ui.Spacer()
				if ui.Button("取消").Ghost().Clicked() {
					m.linesOpen = false
					return
				}
				if ui.Button("确定").Clicked() || field.Submitted() {
					n, err := strconv.Atoi(strings.TrimSpace(m.linesInput))
					if err != nil || n < 0 || n > maxContextLines {
						m.linesError = "请输入 0 至 100 的整数"
						field.RequestFocus()
						return
					}
					m.setContextLines(n)
					m.saveReading()
					m.linesOpen = false
				}
			})
		})
	}, nil)
	if !m.linesOpen {
		ui.After(m.advance)
	}
}
