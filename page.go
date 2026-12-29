package main

import (
	"fmt"
	"github.com/rivo/uniseg"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"txt-compare/internal/core"
	"txt-compare/internal/icons"
)

var sides = [2]string{"左侧", "右侧"}
var modes = []string{"显示全部", "仅显示差异", "差异及上下文", "仅显示相同"}
var rules = []string{"忽略大小写", "忽略行首尾空白", "忽略空白行", "忽略换行符类型"}
var kinds = []string{"相同", "修改", "新增", "删除", "换行"}
var themes = []string{"跟随系统", "浅色", "深色"}

func rgb(n int) gfx.Color { return ui.RGB(byte(n>>16), byte(n>>8), byte(n)) }
func tool(label string, ic gfx.Icon, short bool) ui.Box {
	if short {
		return ui.Button("").Ghost().Icon(ic).IconOnly().Size(32, 32).Label(label).Tooltip(label)
	}
	return ui.Button(label).Ghost().Icon(ic).Height(32).FontSize(13).PadX(10)
}
func (m *model) page() {
	if m.overlay() {
		m.stopDrag()
	}
	if m.focus < 0 && !m.overlay() {
		if m.picker >= 0 && m.docs[m.picker].doc != nil {
			m.focus = m.picker
		}
		if m.pane >= 0 && m.docs[m.pane].doc == nil {
			m.focus = m.pane
		}
	}
	m.pane, m.picker, m.opener = -1, -1, nil
	narrow := ui.PageBounds().Width < 1060
	t := ui.PageTheme()
	ui.Column().Fill().Children(func() {
		if runtime.GOOS != "darwin" {
			m.menubar()
		}
		m.toolbar(narrow)
		if m.note != "" {
			ui.Row().FillWidth().PadX(14).Items(ui.Center).Background(t.Muted).Children(func() {
				ui.Text(m.note).FontSize(13).Ellipsis().Grow(1).EllipsisTooltip(true)
				if tool("关闭提示", icons.X, true).Clicked() {
					m.note = ""
				}
			})
		}
		if m.result != nil && m.mode != 0 && m.order.Len() == 0 {
			if ui.Button("显示全部").Small().Clicked() {
				m.filter(0)
			}
		}
		if m.findOpen {
			m.searchbar()
		}

		if m.empty() {
			m.welcome()
			return
		}
		ui.Column().FillWidth().Grow(1).Background(m.panel).PadX(paneInset).PadTop(6).PadBottom(5).Draw(m.drawPanes).Children(m.comparisonPanes)
		m.footer()
	})
	m.dialogs()
	m.refreshMenu()
}

func (m *model) drawPanes(d *ui.DrawContext) {
	x := d.Rect.X + paneInset
	for i := 0; i < 2; i++ {
		w := m.width(i)
		d.Canvas.RoundedBorder(box(x-4, d.Rect.Y+4, w+8, d.Rect.Height-6), 12, 1, d.Theme.Border, d.Theme.Background)
		x += w + swapWidth
	}
}

func (m *model) comparisonPanes() {
	t := ui.PageTheme()
	ui.Row().FillWidth().Height(46).Children(func() {
		m.header(0)
		ui.Row().Width(swapWidth).Height(44).Center().Children(func() {
			if tool("交换左右", icons.ArrowLeftRight, true).Radius(8).Background(alpha(m.accent(0), .10)).Color(m.accent(0)).Clicked() {
				m.swap()
			}
		})
		m.header(1)
	})
	if m.docs[0].msg != "" || m.docs[1].msg != "" {
		ui.Row().FillWidth().Height(34).Gap(swapWidth).Children(func() {
			for i, s := range m.docs {
				ui.KeyInt(i)
				ui.Row().Width(m.width(i)).Background(t.Muted).PadX(12).Items(ui.Center).Children(func() {
					if s.msg != "" {
						statusText(sides[i] + " · " + s.msg).FontSize(12).Ellipsis().EllipsisTooltip(true).Grow(1)
						if s.retryEncoding != "" {
							if ui.Button("重新预览").Small().Label(sides[i] + "重新预览").Clicked() {
								m.encoding(i)
							}
						} else if ui.Button("重载").Small().Label(sides[i] + "重新加载").Disabled(s.busy).Clicked() {
							m.focus = i
							m.read(i, s.mode, nil)
						}
					}
				})
			}
		})
	}
	m.paneWidth = [2]float32{m.width(0), m.width(1)}
	ui.Row().FillWidth().Grow(1).PadTop(textTopInset).Children(func() {
		for i, s := range m.docs {
			ui.KeyInt(i)
			if s.doc == nil {
				ui.Column().Width(m.width(i)).FillHeight().Gap(10).Center().Children(func() {
					ui.Row().Size(128, 100).DrawOver(func(d *ui.DrawContext) { m.documentMark(d, i) })
					ui.Text([2]string{"左侧原文", "右侧原文"}[i]).Bold().FontSize(20)
					msg := [2]string{"可一次拖入两个文件，自动开始比较", "只读查看，原文件不会被修改"}[i]
					if m.docs[1-i].doc != nil {
						msg = "载入后将自动与" + sides[1-i] + "内容比较"
					}
					if s.path != "" {
						msg = s.msg
					}
					if s.busy {
						msg = sides[i] + "正在读取…"
					}
					ui.Text(msg).FontSize(13).Muted().Ellipsis()
					b := ui.Button("选择文件…").Icon(icons.FolderOpen).Height(36).MarginTop(8).Label("选择" + sides[i] + "文件")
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
					if s.empty() {
						m.pasteButton(i)
					}
				})
			} else {
				b := ui.Control(sides[i]+"原文", &m.handlers[i]).Width(m.width(i)).FillHeight().Clip().Draw(func(d *ui.DrawContext) { m.paint(d, i) })
				m.textMenu(b, i)
				if m.focus == i {
					b.RequestFocus()
					m.focus = -1
				}
			}
			if i == 0 {
				ui.Control("调整分栏", &m.divider).Width(swapWidth).FillHeight().Draw(m.drawDivider)
			}
		}
	})
}

const paneInset = 14
const paneSpacing = 2*paneInset + swapWidth

func (m *model) width(i int) float32 {
	w := ui.PageBounds().Width - paneSpacing
	a := max(float32(300), min(w-300, float32(int(w*m.split))))
	if i == 0 {
		return a
	}
	return w - a
}
func (m *model) accent(i int) gfx.Color {
	if i == 0 {
		return m.palette.Primary
	}
	if m.dark {
		return rgb(0x58d5d8)
	}
	return rgb(0x006e75)
}
func (m *model) toolbar(small bool) {
	l, r := ui.TitlebarInsets()
	if runtime.GOOS == "darwin" {
		l = max(l, 80)
	} else {
		l = 0
		r = 0
	}
	ui.Row().FillWidth().Height(48).PadLeft(l + 16).PadRight(r + 16).Gap(6).Items(ui.Center).MovesWindow().Background(m.panel).Children(func() {
		ui.Image(m.logo).Size(30, 30)
		if !small {
			ui.Text("Txt Compare").FontSize(15).Bold().Color(m.title)
			if ui.PageBounds().Width >= 1150 {
				ui.Text("v" + appVersion).FontSize(12).Muted()
			}
		}
		if !m.empty() {
			ui.Row().Size(1, 18).Background(ui.PageTheme().Border).MarginX(8)
			if tool("打开文件", icons.FolderOpen, small).Color(m.accent(0)).Tooltip("选择一个或两个文件").Clicked() {
				ui.After(func() { m.pick(-1) })
			}
			if m.docs[0].path != "" && m.docs[1].path != "" {
				if tool("重载两侧", icons.RotateCw, true).Disabled(m.docs[0].busy || m.docs[1].busy).Clicked() {
					ui.After(m.reloadBoth)
				}
			}
		}
		ui.Spacer()
		if !m.empty() {
			n := 0
			if m.result != nil {
				n = len(m.result.Blocks)
			}
			m.navigation(n)
			ui.Spacer()
		}
		var enabled []string
		for i, v := range m.options {
			if v {
				enabled = append(enabled, rules[i])
			}
		}
		label := "忽略规则"
		if len(enabled) > 0 {
			label += fmt.Sprintf(" · %d", len(enabled))
		}
		compact := ui.PageBounds().Width < 820 && m.result != nil && len(m.result.Blocks) >= 10000
		b := tool(label, icons.SlidersHorizontal, compact)
		if len(enabled) > 0 {
			b.Color(m.accent(0)).Background(alpha(m.accent(0), .10)).Tooltip(strings.Join(enabled, "、"))
		}
		if b.State().Focused {
			m.opener = &m.ruleOpen
		}
		if b.Clicked() {
			m.ruleOpen = !m.ruleOpen
		}
		ui.Popover(b, &m.ruleOpen, ui.PopoverSpec{Title: "忽略规则", Width: 232}, func() {
			ui.Column().Gap(10).Children(func() {
				for i, name := range rules {
					if ui.Checkbox(&m.options[i], name).Changed() {
						m.compare()
					}
				}
			})
		})
		mode := m.mode
		if m.result == nil {
			mode = 0
		}
		modeName := modes[mode]
		if m.result != nil && m.kindMask != 0 {
			modeName = "分类差异"
			if mode == 2 {
				modeName = "分类及上下文"
			}
		}
		btn := tool(modeName, icons.ChevronDown, false).Disabled(m.docs[0].doc == nil && m.docs[1].doc == nil)
		if m.kindMask != 0 && m.result != nil {
			btn.Color(m.accent(0)).Background(alpha(m.accent(0), .10)).Tooltip(m.kindNames())
		}
		if btn.State().Focused {
			m.opener = &m.viewOpen
		}
		if btn.Clicked() {
			m.viewOpen = !m.viewOpen
		}
		ui.Menu(btn, &m.viewOpen, func(a *ui.MenuItems) {
			for i, label := range modes {
				if a.Item(label).Disabled(m.result == nil).Checked(i == mode).Clicked() {
					m.filter(i)
				}
			}
			a.Separator()
			if a.Item("差异类型…").Checked(m.kindMask != 0).Disabled(m.result == nil).Clicked() {
				ui.After(m.editKinds)
			}
			if a.Item("自动换行").Checked(m.wrap).Clicked() {
				m.toggleWrap()
			}
			if a.Item("上下文行数…").Clicked() {
				ui.After(m.editContextLines)
			}
		})
		ui.Row().Size(1, 18).Background(ui.PageTheme().Border).MarginX(4)
		if tool("查找", icons.Search, true).Clicked() {
			m.startSearch(false)
		}
		theme := tool("主题", []gfx.Icon{icons.Monitor, icons.Sun, icons.Moon}[m.theme], true)
		if theme.State().Focused {
			m.opener = &m.themeOpen
		}
		if theme.Clicked() {
			m.themeOpen = !m.themeOpen
		}
		ui.Menu(theme, &m.themeOpen, func(a *ui.MenuItems) {
			for i, label := range themes {
				if a.Item(label).Checked(i == m.theme).Clicked() {
					m.setTheme(i)
				}
			}
		})
	})
	ui.Row().FillWidth().Height(1).Background(ui.PageTheme().Border)
}

const swapWidth = 36
const textTopInset = 8
const footerHeight = 38

// 按实际字宽保留文件名首尾，避免拆开组合字符和 emoji。
func middleName(name string, width float32, measure func(string) float32) string {
	if measure(name) <= width {
		return name
	}
	ends := []int{0}
	g := uniseg.NewGraphemes(name)
	for g.Next() {
		_, end := g.Positions()
		ends = append(ends, end)
	}
	candidate := func(n int) string { return name[:ends[n/2]] + "…" + name[ends[len(ends)-1-(n+1)/2]:] }
	n := sort.Search(len(ends)-1, func(i int) bool { return measure(candidate(i)) > width })
	return candidate(max(0, n-1))
}

func (m *model) header(i int) {
	width := m.width(i)
	s := m.docs[i]
	small := width < 440
	padding, gap := float32(14), float32(8)
	if small {
		padding, gap = 6, 2
	}
	ui.Column().Width(width).PadX(padding).Children(func() {
		ui.Row().FillWidth().Height(45).Gap(gap).Items(ui.Center).Children(func() {
			ui.Row().Size(3, 18).Radius(2).Background(m.accent(i))
			if s.empty() {
				if tool("打开"+sides[i]+"文件", icons.FolderOpen, false).Clicked() {
					ui.After(func() { m.pick(i) })
				}
				return
			}
			if s.text != "" {
				ui.Text("剪贴板文本").Bold().FontSize(14).Color(m.title)
				if s.doc != nil && width >= 440 {
					ui.Textf("%s · %d 行", sizeText(s.doc.Size), s.doc.Count()).Muted().FontSize(12)
				}
				ui.Spacer()
				m.pasteButton(i)
			} else {
				name := filepath.Base(s.path)
				file := ui.Button(sides[i] + "文件信息 · " + name).Ghost().MaxWidth(width - 170).PadX(6).Shrink(1).Tooltip(name)
				file.Children(func() {
					style := gfx.TextStyle{Size: 14, Weight: gfx.WeightSemibold, Color: m.title}
					ui.Row().Width(ui.Canvas().TextWidthStyle(name, style) + 2).Height(24).Shrink(1).Clip().Draw(func(d *ui.DrawContext) {
						label := middleName(name, d.Rect.Width, func(v string) float32 { return d.Canvas.TextWidthStyle(v, style) })
						d.Canvas.Label(label, d.Rect, style)
					})
				})
				if file.Clicked() {
					m.showFileInfo(i)
				}
				ui.Spacer()
				enc := "编码"
				if d := s.doc; d != nil {
					enc = d.Encoding
					if d.BOM {
						enc += " BOM"
					}
					if width >= 660 {
						ui.Text(sizeText(d.Size)).Muted().FontSize(12)
					}
				}
				button := ui.Button(sides[i] + "编码 · " + enc).Ghost().Height(30).Tooltip(sides[i] + "编码 · " + enc).Disabled(s.busy)
				if width < 360 {
					button.PadX(2)
				}
				button.Children(func() {
					label := enc
					if width < 360 {
						label = strings.TrimSuffix(enc, " BOM")
						if width < 330 || len(label) > 8 {
							label = "编码"
						}
					}
					ui.Text(label).FontSize(13).Color(m.action)
					ui.Icon(icons.ChevronDown).Size(14, 14).Muted()
				})
				if button.Clicked() {
					m.encoding(i)
				}
				if s.doc != nil && width >= 570 {
					ui.Textf("%d 行", s.doc.Count()).Muted().FontSize(12)
				}
				if tool(sides[i]+"重载", icons.RotateCw, true).Disabled(s.busy).Clicked() {
					m.read(i, s.mode, nil)
				}
			}
			label := "替换" + sides[i]
			replace := ui.Button(label).Ghost().Height(30).Tooltip(label)
			if small {
				replace.Icon(icons.FolderOpen).IconOnly().Width(30)
			} else {
				replace.Children(func() {
					ui.Icon(icons.FolderOpen).Size(16, 16)
					ui.Text("替换").FontSize(13).Color(m.action).Weight(gfx.WeightMedium)
				})
			}
			if replace.Clicked() {
				ui.After(func() { m.pick(i) })
			}
			if tool("清空"+sides[i], icons.X, true).Clicked() {
				ui.After(func() { m.clearSide(i) })
			}
		})
		ui.Row().Height(1).FillWidth().Background(ui.PageTheme().Border)
	})
}
func sizeText(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1<<20 {
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
}
func (m *model) footer() {
	n := 0
	var counts [5]int
	if r := m.result; r != nil {
		n = len(r.Blocks)
		counts = r.Counts
	}
	ui.Row().FillWidth().Height(footerHeight).PadX(16).Gap(8).Background(m.panel).Items(ui.Center).Children(func() {
		gap := float32(16)
		if ui.PageBounds().Width < 900 {
			gap = 8
		}
		compact := ui.PageBounds().Width < 900
		ui.Row().Gap(gap).Items(ui.Center).Shrink(1).Children(func() {
			if n > 0 {
				m.differenceList(n)
			} else {
				statusText(m.status()).FontSize(13).Bold()
			}
			if m.cancelCompare != nil {
				if ui.Button("停止比较").Small().Clicked() {
					m.stopComparison()
				}
			} else if m.stopped {
				if ui.Button("重新比较").Small().Clicked() {
					m.compare()
				}
			} else if m.compareError != "" {
				if ui.Button("重试").Small().Clicked() {
					m.compare()
				}
			}
			if m.exporting != nil {
				m.reportProgress()
			} else if m.cancelCopy != nil {
				statusText("正在准备差异内容…").FontSize(13)
				if ui.Button("取消复制").Small().Clicked() {
					m.cancelDifferenceCopy()
				}
			} else if m.writingCopy {
				statusText("正在写入剪贴板…").FontSize(13)
			} else if m.copiedTimer != nil {
				statusText("已复制到剪贴板").FontSize(13).Color(m.accent(0))
			} else if m.result != nil {
				for k := core.Edit; k <= core.End; k++ {
					if counts[k] == 0 {
						continue
					}
					ui.Row().Gap(6).Items(ui.Center).Children(func() {
						ui.Row().Size(8, 8).Radius(2).Background(m.ink(k))
						label := fmt.Sprintf("%s %d", kinds[k], counts[k])
						if compact && counts[k] >= 10000 {
							ui.Textf("%s%d", []string{"", "改", "增", "删", "换"}[k], counts[k]).FontSize(13).Hit(ui.ID(), label).Tooltip(label)
						} else {
							ui.Text(label).FontSize(13)
						}
					})
				}
				if m.result.Meta {
					label := "编码或 BOM 不同"
					if compact {
						ui.Text("编码差异").FontSize(12).Muted().Hit(ui.ID(), label).Tooltip(label)
					} else {
						ui.Text(label).Muted().FontSize(12)
					}
				}
			}
		})
		ui.Spacer()
		m.zoom()
	})
}

// 使用状态区域让辅助技术在不移动键盘焦点时也能感知异步结果。
func announce(d *ui.DrawContext, label string) {
	if label != "" {
		d.Canvas.ContainerWithOptions(d.Rect, gfx.RoleStatus, label, gfx.HitOptions{Live: gfx.LivePolite})
	}
}
func statusText(label string) ui.Box {
	return ui.Text(label).DrawOver(func(d *ui.DrawContext) { announce(d, label) })
}

func (m *model) navigation(n int) {
	ui.Row().Height(34).Gap(4).Radius(8).Background(ui.PageTheme().Background).Border(1, ui.PageTheme().Border).Items(ui.Center).Children(func() {
		if tool("上一个差异", icons.ArrowUp, true).Disabled(!m.canNavigate()).Clicked() {
			m.next(-1)
		}
		digits := max(2, len(fmt.Sprint(n)))
		ui.Textf("%0*d", digits, m.current+1).Mono().FontSize(14).Weight(gfx.WeightMedium).Color(m.accent(0))
		ui.Textf("/ %0*d", digits, n).Mono().FontSize(14).Muted().DrawOver(func(d *ui.DrawContext) {
			if m.current >= 0 && m.result != nil {
				row := m.row(m.result.Blocks[m.current])
				name := fmt.Sprintf("第 %d 处差异，共 %d 处，%s", m.current+1, n, kinds[row.Kind])
				for i, line := range row.Line {
					if line > 0 {
						name += fmt.Sprintf("，%s第 %d 行", sides[i], line)
					}
				}
				announce(d, name)
			}
		})
		if tool("下一个差异", icons.ArrowDown, true).Disabled(!m.canNavigate()).Clicked() {
			m.next(1)
		}
	})

}
func (m *model) zoom() {
	reset := ui.Button(fmt.Sprintf("重置字号，当前 %d px", m.font)).Ghost().Small().Tooltip("重置字号")
	reset.Children(func() { ui.Textf("%d px", m.font).FontSize(13) })
	if reset.Clicked() {
		m.setFont(defaultFont)
	}
	if tool("缩小", icons.Minus, true).Disabled(m.font <= minFont).Clicked() {
		m.setFont(m.font - 1)
	}
	if tool("放大", icons.Plus, true).Disabled(m.font >= maxFont).Clicked() {
		m.setFont(m.font + 1)
	}
}
