package main

import (
	"context"
	"fmt"
	"github.com/rivo/uniseg"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"path/filepath"
	"strconv"
	"strings"
	"txt-compare/internal/core"
	"txt-compare/internal/icons"
	"unicode"
	"unicode/utf8"
)

func (m *model) encoding(i int) {
	if m.docs[i].busy || m.docs[i].path == "" {
		return
	}
	m.encOpen = true
	m.encSide = i
	m.candidate = core.Encodings[0]
	if d := m.docs[i].doc; d != nil {
		m.candidate = d.Encoding
	}
	if mode := m.docs[i].retryEncoding; mode != "" {
		m.candidate = mode
	}
	m.previewEncoding()
}
func (m *model) expireEncoding() {
	m.encodingID++
	m.sample = nil
	m.encError = "文件已变化或不可读，请重新预览"
}
func (m *model) previewEncoding() {
	m.encodingID++
	id := m.encodingID
	m.sample = nil
	m.encError = ""
	path, mode := m.docs[m.encSide].path, m.candidate
	m.run(3, func() {
		d, e := core.Read(path, mode, nil)
		m.post(func() {
			if id != m.encodingID || !m.encOpen {
				return
			}
			if e != nil {
				m.encError = e.Error()
			} else {
				m.sample = d
			}
		})
	})
}
func sample(d *core.Document) string {
	if d == nil {
		return "尚未载入"
	}
	// 只在完整字素间截断。异常控制符用码位显示，不交给文本布局执行。
	var b strings.Builder
	text := d.Text
	// 多读一个码点判断边界，避免异常长的连续组合符阻塞每帧预览。
	const limit = 520
	if len(text) > limit {
		end := limit
		for !utf8.RuneStart(text[end]) {
			end--
		}
		_, size := utf8.DecodeRuneInString(text[end:])
		text = text[:end+size]
	}
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		_, end := g.Positions()
		if end > limit {
			b.WriteString("…")
			break
		}
		for _, r := range g.Str() {
			if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
				fmt.Fprintf(&b, "⟦%U⟧", r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// ViVa 的系统对话框标题未出现在内容辅助树中，为正文声明可读取的标题。
func dialogHeading(title string) func(*ui.DrawContext) {
	return func(d *ui.DrawContext) { d.Canvas.Container(d.Rect, gfx.RoleHeading, title) }
}

func (m *model) dialogs() {
	if m.report.open && m.result != nil {
		m.reportDialog()
		return
	}
	if m.kindsOpen && m.result != nil {
		m.kindDialog()
		return
	}
	if m.linesOpen {
		m.contextDialog()
		return
	}
	if m.historyOpen {
		m.historyDialog()
		return
	}
	if m.replacing() {
		open := true
		target := -1
		name := filepath.Base(m.replace)
		if m.pendingText != "" {
			name = "剪贴板文本"
		}
		title := "选择替换位置"
		if m.pendingText != "" && m.pasteTarget >= 0 {
			title = "替换" + sides[m.pasteTarget] + "文本？"
			name = "原来的粘贴内容将从窗口移除。"
		}
		ui.Modal(&open, title, ui.ModalSpec{Width: 420}, func() {
			ui.Wrap(name).DrawOver(dialogHeading(title))
		}, func() {
			if ui.Button("取消").Ghost().Clicked() {
				open = false
			}
			for i := range 2 {
				if m.pendingText != "" && m.pasteTarget >= 0 && i != m.pasteTarget {
					continue
				}
				if ui.Button("替换" + sides[i]).Clicked() {
					target = i
					open = false
				}
			}
		})
		if !open {
			p, text, mode := m.replace, m.pendingText, m.replaceMode
			m.replaceMode = ""
			m.replace, m.pendingText = "", ""
			m.pasteTarget = -1
			if target >= 0 {
				if text != "" {
					m.assignText(target, text)
				} else if e := core.Check(p); e == nil {
					m.assignFile(target, fileRef{Path: p, Mode: mode})
				} else {
					m.note = sides[target] + " · " + filepath.Base(p) + " · " + e.Error()
				}
			}
			ui.After(m.advance)
		}
	}
	if m.infoSlot != nil {
		m.fileInfoDialog()
		return
	}
	if m.info != "" {
		open := true
		ui.Modal(&open, m.infoTitle, ui.ModalSpec{Width: 490}, func() {
			if m.infoTitle == "关于 Txt Compare" {
				ui.Image(m.logo).Size(68, 68)
			}
			ui.Wrap(m.info).DrawOver(dialogHeading(m.infoTitle))
		}, nil)
		if !open {
			m.info = ""
			ui.After(m.advance)
		}
	}
	if !m.encOpen {
		return
	}
	i := m.encSide
	s := m.docs[i]
	ui.Modal(&m.encOpen, sides[i]+"编码预览", ui.ModalSpec{Width: 660, Description: filepath.Base(s.path)}, func() {
		ui.Column().FillWidth().Gap(12).DrawOver(dialogHeading(sides[i] + "编码预览")).Children(func() {
			old := m.candidate
			ui.Select(&m.candidate, core.Encodings, func(v string) string { return v }).Width(200).Label("候选编码")
			if old != m.candidate {
				m.previewEncoding()
			}
			if m.encError != "" {
				statusText(sides[i] + "预览失败 · " + m.encError).Color(m.palette.Danger)
				if ui.Button("重新预览").Small().Clicked() {
					m.previewEncoding()
				}
				return
			}
			if m.sample == nil {
				statusText(sides[i] + "正在预览…")
				return
			}
			ui.Row().Gap(10).FillWidth().Children(func() {
				for j, d := range []*core.Document{s.doc, m.sample} {
					if d != nil {
						ui.Column().Width(290).Gap(5).Children(func() {
							name := []string{"当前", "候选"}[j]
							ui.Text(name + " · " + d.Encoding).Bold()
							count := fmt.Sprintf("全文 U+FFFD %d · 控制字符 %d", d.Replacement, d.Controls)
							if d.Controls+d.Replacement > 0 {
								statusText(count).FontSize(13).Color(m.palette.Danger)
							} else {
								ui.Text(count).FontSize(13).Muted()
							}
							ui.Paragraph(sample(d), 7).Mono().FontSize(float32(m.font))
						})
					}
				}
			})
			if m.sample.Controls+m.sample.Replacement > 0 {
				statusText("候选文本含替换字符或控制字符，请核对编码。").FontSize(13)
			}
		})
	}, func() {
		if ui.Button("取消").Ghost().Clicked() {
			m.encOpen = false
		}
		if ui.Button("确认编码").Disabled(m.sample == nil).Clicked() {
			m.encOpen = false
			m.focus = i
			m.read(i, m.candidate, m.sample)
		}
	})
	if !m.encOpen {
		m.encError = ""
		m.sample = nil
		m.encodingID++
		ui.After(m.advance)
	}
}
func (m *model) resetFind() {
	if m.hit.Line > 0 {
		m.pendingTarget = position{}
	}
	m.findID++
	if m.cancelFind != nil {
		m.cancelFind()
		m.cancelFind = nil
	}
	m.hit = core.Hit{}
	m.matches = nil
	m.resultList = false
	m.matchNumber, m.pendingMoves = 0, 0
	m.findMsg, m.regexError = "", ""
}
func (m *model) startSearch(line bool) {
	if m.docs[0].doc == nil && m.docs[1].doc == nil {
		m.note = "请先打开文本文件"
		return
	}
	m.findSide = max(0, m.pane)
	if m.docs[m.findSide].doc == nil {
		m.findSide = 1 - m.findSide
	}
	if m.gotoLine != line {
		m.query = ""
	}
	m.findOpen = true
	m.gotoLine = line
	m.ignoreCase, m.useRegex, m.wholeWord, m.onlyDiff = false, false, false, false
	m.fieldFocus = true
	m.resetFind()
}
func (m *model) endSearch() {
	// 关闭查找只撤掉命中标记。补齐另一侧时仍要跟随正在阅读的原始行。
	p := m.pendingTarget
	m.findOpen = false
	if m.findSide == bothSides {
		m.findSide = m.hitSide
		if m.hit.Line == 0 {
			m.findSide = m.active
		}
	}
	m.resetFind()
	m.pendingTarget = p
	if m.docs[m.findSide].doc == nil && m.docs[1-m.findSide].doc != nil {
		m.findSide = 1 - m.findSide
	}
	m.focus = m.findSide
}
func (m *model) searchbar() {
	narrow := ui.PageBounds().Width < 1040 && !m.gotoLine
	ui.Row().FillWidth().Height(44).PadX(16).Gap(8).Items(ui.Center).Background(m.panel).Children(func() {
		q, s := m.query, m.findSide
		choices := []int{0, 1}
		if !m.gotoLine {
			choices = append(choices, bothSides)
		}
		side := ui.Select(&m.findSide, choices, func(i int) string {
			if i == bothSides {
				return "双侧"
			}
			return sides[i]
		}).Width(84).Label("查找侧别")
		_, m.sideOpen = side.Popup()
		hint := "查找原文"
		if m.gotoLine {
			hint = "定位到行"
		}
		input := ui.TextField(&m.query, hint, hint).Grow(1).Height(32).FontSize(14).Radius(7)
		if !m.gotoLine {
			input.OnKey(func(e gfx.KeyEvent) gfx.EventResult {
				if !e.Release && e.Key == gfx.KeyEnter && e.Modifiers == gfx.ModifierShift && !m.overlay() {
					m.find(-1)
					return handled
				}
				return gfx.EventResult{}
			})
		}
		if m.fieldFocus {
			input.RequestFocus()
			m.fieldFocus = false
		}
		if !narrow && !m.gotoLine {
			m.searchOptions()
		}
		if s != m.findSide {
			m.fieldFocus = true
		}
		if q != m.query || s != m.findSide {
			m.resetFind()
		}
		msg := m.findMsg
		if m.regexError != "" {
			msg += " · " + m.regexError
		}
		message := ui.Text(msg).FontSize(12).DrawOver(func(d *ui.DrawContext) {
			label := msg
			if m.hit.Line > 0 {
				label = fmt.Sprintf("%s第 %d 行，第 %d 个匹配，共 %d 个", sides[m.hitSide], m.hit.Line, m.matchNumber, m.matches.Len())
			}
			announce(d, label)
		})
		if m.findMsg == "未找到" || m.findMsg == "无效行号" || m.findMsg == "正则有误" {
			message.Color(m.ink(core.Edit))
		} else {
			message.Muted()
		}
		if m.cancelFind != nil {
			if ui.Button("停止查找").Small().Clicked() {
				m.resetFind()
				m.findMsg = "已停止查找"
				m.fieldFocus = true
			}
		}
		if !m.gotoLine {
			m.resultsButton()
		}
		if !m.gotoLine && tool("上一个匹配", icons.ArrowUp, true).Clicked() {
			m.find(-1)
		}
		action := "下一个匹配"
		if m.gotoLine {
			action = "定位到行号"
		}
		if tool(action, icons.ArrowDown, true).Clicked() || input.Submitted() {
			m.find(1)
		}
		if tool("关闭查找", icons.X, true).MarginLeft(4).Clicked() {
			m.endSearch()
		}
	})
	if narrow {
		ui.Row().FillWidth().Height(34).PadX(16).Gap(18).Items(ui.Center).Background(m.panel).Children(m.searchOptions)
	}
}
func (m *model) find(step int) {
	side := m.findSide
	docs := [2]*core.Document{m.docs[0].doc, m.docs[1].doc}
	if side != bothSides && docs[side] == nil || side == bothSides && docs[0] == nil && docs[1] == nil {
		m.findMsg = "请先打开文件"
		return
	}
	if m.gotoLine {
		n, err := strconv.Atoi(m.query)
		if err != nil || n <= 0 || n > docs[side].Count() {
			m.findMsg = "无效行号"
			return
		}
		m.aimAt(side, n, 0)
		m.revealOriginal(position{side, n})
		m.x[side] = 0
		m.endSearch()
		return
	}
	if m.query == "" {
		m.resetFind()
		return
	}
	if m.onlyDiff && m.result == nil {
		m.findMsg = "请先完成比较"
		return
	}
	if m.matches != nil {
		m.showMatch(m.matchNumber - 1 + step)
		return
	}
	// 计数期间连续按键只累积位移，不重启同一查询。
	if m.cancelFind != nil {
		m.pendingMoves += step
		return
	}
	m.resetFind()
	if step < 0 {
		m.pendingMoves = -1
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelFind = cancel
	id, q := m.findID, m.query
	options := core.SearchOptions{Fold: m.ignoreCase, Whole: m.wholeWord, Regex: m.useRegex}
	if m.onlyDiff {
		options.Differences = m.result
	}
	m.findMsg = "查找中…"
	m.run(5, func() {
		var matches searchResults
		var err error
		for i, d := range docs {
			if d == nil || side != bothSides && side != i {
				continue
			}
			options.Side = i
			matches[i], err = core.SearchWithOptions(ctx, d, q, options)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				break
			}
		}
		// 队列满时也能及时取消。已排入队列的回调由请求序号隔离。
		select {
		case <-ctx.Done():
		case m.events <- func() {
			if id != m.findID {
				return
			}
			cancel()
			m.cancelFind = nil
			if err != nil {
				m.findMsg = "正则有误"
				m.regexError = regexReason(err)
				return
			}
			m.matches = &matches
			m.showMatch(m.pendingMoves)
		}:
			m.wake.Invalidate()
		}
	})
}

func (m *model) showMatch(index int) {
	total := m.matches.Len()
	if total == 0 {
		m.findMsg = "未找到"
		return
	}
	m.matchNumber = (index%total+total)%total + 1
	m.hitSide, m.hit = m.matches.at(m.matchNumber - 1)
	m.findMsg = fmt.Sprintf("%d / %d", m.matchNumber, total)
	side := m.hitSide
	if m.findSide == bothSides {
		m.findMsg = sides[side] + " " + m.findMsg
	}
	d := m.docs[side].doc
	line, _ := d.Line(m.hit.Line)
	idx := d.Long[m.hit.Line]
	span := displaySpan(line, idx, m.hit.Span)
	col := idx.Column(line, span.Start)
	m.aimAt(side, m.hit.Line, col)
	m.aim[side].last = max(col, idx.Column(line, span.Stop)-1)
	m.revealOriginal(position{side, m.hit.Line})
	if !m.geo.wrap {
		m.x[side] = max(0, float32(col-4)*m.cell)
	}
}

func (m *model) revealOriginal(p position) {
	if m.result == nil {
		m.pendingTarget = p
	}
	m.reveal(m.full(p), 0)
}
