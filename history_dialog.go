package main

import (
	"fmt"
	"path/filepath"

	"github.com/vivaui/viva/ui"
	"txt-compare/internal/icons"
)

func (m *model) showHistory() {
	m.historyOpen = true
	m.historySingles = m.history != nil && len(m.history.Pairs) == 0 && len(m.history.Files) > 0
	m.historyStart = 0
}

func (m *model) reopenLast() {
	if m.history == nil || len(m.history.Pairs) == 0 {
		m.showHistory()
		return
	}
	m.reopen(m.history.Pairs[0])
}

func pager(start *int, size, n int) {
	if n <= size {
		return
	}
	ui.Row().FillWidth().Items(ui.Center).Children(func() {
		if tool("上一页", icons.ArrowUp, true).Disabled(*start == 0).Clicked() {
			*start -= size
		}
		ui.Spacer()
		ui.Textf("%d – %d / %d", *start+1, min(n, *start+size), n).Muted().FontSize(13)
		ui.Spacer()
		if tool("下一页", icons.ArrowDown, true).Disabled(*start+size >= n).Clicked() {
			*start += size
		}
	})
}

func (m *model) historyDialog() {
	const size = 5
	var selected *historyEntry
	ui.Modal(&m.historyOpen, "最近记录", ui.ModalSpec{Width: 600}, func() {
		ui.Column().FillWidth().Gap(10).DrawOver(dialogHeading("最近记录")).Children(func() {
			if m.historyError != "" {
				statusText(m.historyError).Color(m.palette.Danger)
			}
			if m.history == nil {
				ui.Wrap("开启后，仅在本机保存最近 20 个文件和 20 组比较的完整路径、左右顺序及编码选择。")
				ui.Wrap("不记录正文、粘贴内容或查找词。关闭时会清除全部记录。").Muted()
				return
			}
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				for j, name := range []string{"最近比较", "最近文件"} {
					b := ui.Button(name).Ghost().Height(32)
					if (j == 1) == m.historySingles {
						b.Background(alpha(m.accent(0), .12)).Color(m.accent(0))
					}
					if b.Clicked() {
						m.historySingles = j == 1
						m.historyStart = 0
					}
				}
				ui.Spacer()
				if ui.Button("清空全部记录").Ghost().Small().Disabled(len(m.history.Files)+len(m.history.Pairs) == 0).Clicked() {
					m.editHistory(&historyData{})
				}
			})
			entries := m.history.Pairs
			if m.historySingles {
				entries = m.history.Files
			}
			if len(entries) == 0 {
				ui.Text("暂无记录").Muted().MarginY(16)
				return
			}
			if m.historyStart >= len(entries) {
				m.historyStart = (len(entries) - 1) / size * size
			}
			for i := m.historyStart; i < min(len(entries), m.historyStart+size); i++ {
				e := entries[i]
				ui.KeyInt(i)
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					name := filepath.Base(e.Left.Path)
					tip := e.Left.Path
					if !m.historySingles {
						name += " → " + filepath.Base(e.Right.Path)
						tip += "\n" + e.Right.Path
					}
					b := ui.Button("打开记录 " + name).Ghost().Grow(1).Height(45).Tooltip(tip)
					b.Children(func() {
						for j, ref := range []fileRef{e.Left, e.Right} {
							if ref.Path == "" {
								continue
							}
							if j == 1 {
								ui.Icon(icons.ArrowLeftRight).Size(14, 14).Muted()
							}
							width := float32(222)
							if m.historySingles {
								width = 460
							}
							ui.Column().Width(width).Gap(2).Children(func() {
								ui.Text(filepath.Base(ref.Path)).Bold().FontSize(13).FillWidth().Ellipsis()
								ui.Text(filepath.Base(filepath.Dir(ref.Path))).Muted().FontSize(12).FillWidth().Ellipsis()
							})
						}
					})
					if b.Clicked() {
						selected = &e
						m.historyOpen = false
					}
					if tool(fmt.Sprintf("删除第 %d 条记录", i+1), icons.X, true).Clicked() {
						m.deleteHistory(i)
					}
				})
			}
			pager(&m.historyStart, size, len(entries))
		})
	}, func() {
		if m.history != nil {
			if ui.Button("关闭并清除记录").Ghost().Clicked() {
				m.editHistory(nil)
			}
		} else if m.historyError != "" {
			if ui.Button("清除记录").Ghost().Clicked() {
				m.editHistory(nil)
			}
		}
		if ui.Button("关闭").Ghost().Clicked() {
			m.historyOpen = false
		}
		if m.history == nil && m.historyError == "" && ui.Button("开启最近记录").Clicked() {
			m.editHistory(&historyData{})
		}
	})
	if !m.historyOpen {
		ui.After(func() {
			if selected != nil {
				m.reopen(*selected)
			}
			m.advance()
		})
	}
}
