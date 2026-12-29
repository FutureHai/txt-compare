package main

import (
	"github.com/vivaui/viva/ui"

	"txt-compare/internal/icons"
)

func (m *model) welcome() {
	ui.Column().FillWidth().Grow(1).Background(m.palette.Muted).Center().Gap(10).DrawOver(func(d *ui.DrawContext) {
		// 首次加载两份文件前，按正文实际可用高度准备预览。
		m.rows = m.viewportRows(d.Rect.Height - 46 - footerHeight - textTopInset)
	}).Children(func() {
		ui.Row().Size(320, 156).DrawOver(m.spread)
		ui.Text("比较两份文本").Bold().FontSize(26).Color(m.title)
		ui.Text("拖入文件或粘贴文本，两侧内容均为只读。").Muted().FontSize(14)
		b := ui.Button("打开文件").Height(42).Width(180).MarginTop(14).Radius(9).Background(m.accent(0))
		b.Children(func() {
			ui.Icon(icons.FolderOpen).Size(18, 18).Color(ui.PageTheme().Background)
			ui.Text("选择文件").Bold().Color(ui.PageTheme().Background)
		})
		if b.Clicked() {
			ui.After(func() { m.pick(-1) })
		}
		ui.Row().Items(ui.Center).Gap(10).Children(func() {
			for i := range 2 {
				if i == 1 {
					ui.Row().Size(1, 14).Background(ui.PageTheme().Border)
				}
				b := tool("选择"+sides[i]+"文件", icons.Folder, false)
				if m.focus == i {
					b.RequestFocus()
					m.focus = -1
				}
				if b.State().Focused {
					m.picker = i
				}
				if b.Clicked() {
					ui.After(func() { m.pick(i) })
				}
				m.pasteButton(i)
			}
		})
		ui.Row().Items(ui.Center).Gap(8).Children(func() {
			if ui.Button("最近记录").Ghost().Small().Clicked() {
				m.showHistory()
			}
			if m.history != nil && len(m.history.Pairs) > 0 && ui.Button("重新打开上次比较").Ghost().Small().Clicked() {
				ui.After(m.reopenLast)
			}
		})
	})
}

func (m *model) pasteButton(i int) {
	label := "粘贴到" + sides[i]
	if ui.Button(label).Ghost().Height(32).Color(m.accent(i)).Clicked() {
		ui.After(func() { m.paste(i) })
	}
}

func (m *model) spread(d *ui.DrawContext) {
	c, x, y := d.Canvas, d.Rect.X, d.Rect.Y
	for side := range 2 {
		left := x + 18 + float32(side)*158
		ink := m.accent(side)
		c.Rounded(box(left+5, y+10, 126, 136), 12, alpha(ink, .13))
		c.RoundedBorder(box(left, y+4, 126, 136), 12, 1, alpha(ink, .32), d.Theme.Background)
		for j, w := range []float32{45, 88, 73, 54, 92, 78, 42} {
			yy := y + 23 + float32(j)*15
			color := alpha(ink, .20)
			if j == 0 {
				color = ink
			}
			if j == 3 || j == 4 {
				c.Rounded(box(left+8, yy-4, 110, 13), 3, alpha(ink, .12))
				color = ink
				if side == 1 {
					w = 149 - w
				}
			}
			c.Rounded(box(left+17, yy, w, 5), 2, color)
		}
	}
	c.Rounded(box(x+140, y+57, 40, 40), 12, m.accent(0))
	c.DrawIcon(icons.ArrowLeftRight, box(x+149, y+66, 22, 22), d.Theme.Background)
}
