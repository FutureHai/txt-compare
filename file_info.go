package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"txt-compare/internal/core"
)

func (m *model) showFileInfo(i int) {
	s := m.docs[i]
	path, err := filepath.Abs(s.path)
	if err != nil {
		m.note = "无法解析文件位置"
		return
	}
	m.info, m.infoTitle, m.infoSlot = path, sides[i]+"文件信息", s
	m.infoMessage = ""
}

func (m *model) revealFile() {
	if m.revealing {
		return
	}
	m.revealing = true
	path, slot := m.info, m.infoSlot
	go func() {
		err := app.RevealPath(path)
		m.post(func() {
			m.revealing = false
			if slot == m.infoSlot && err != nil {
				m.infoMessage = "无法显示文件，请检查文件是否仍存在"
			}
		})
	}()
}

func (m *model) fileInfoDialog() {
	open := true
	s := m.infoSlot
	ui.Modal(&open, m.infoTitle, ui.ModalSpec{Width: 550}, func() {
		ui.Column().FillWidth().Gap(9).DrawOver(dialogHeading(m.infoTitle)).Children(func() {
			ui.Text(filepath.Base(m.info)).Bold().FontSize(16).FillWidth().Ellipsis()
			ui.Paragraph(m.info, 3).FontSize(12).Muted().Hit(ui.ID(), m.info).Tooltip(m.info)
			ui.Row().FillWidth().Height(1).Background(m.palette.Border)
			d := s.doc
			if d == nil {
				if s.busy {
					statusText("正在读取文件")
				} else {
					statusText(s.msg)
				}
			} else {
				if s.stale || s.busy {
					statusText("以下为此前载入的文件信息").Color(m.ink(core.Edit))
				}
				field := func(name, value string) {
					ui.Row().FillWidth().Items(ui.Center).Children(func() {
						ui.Text(name).Width(114).Muted().FontSize(13)
						ui.Text(value).FontSize(13)
					})
				}
				size := fmt.Sprintf("%d 字节", d.Size)
				if d.Size >= 1024 {
					size = sizeText(d.Size) + "（" + size + "）"
				}
				field("文件大小", size)
				mode := "手动选择"
				if s.mode == "" || s.mode == core.Encodings[0] {
					mode = "自动识别"
				}
				field("文本编码", d.Encoding+"（"+mode+"）")
				yesNo := func(v bool) string {
					if v {
						return "有"
					}
					return "无"
				}
				field("BOM", yesNo(d.BOM))
				field("物理行数", fmt.Sprint(d.Count()))
				field("换行符", fmt.Sprintf("LF  %d     CRLF  %d     CR  %d", d.LF, d.CRLF, d.CR))
				_, end := d.Line(d.Count())
				field("末尾换行", yesNo(end != ""))
				field("快照载入时间", s.loadedAt.Format(time.DateTime))
				if m.result != nil {
					field("比较完成时间", m.comparedAt.Format(time.DateTime))
				}
				field("修改时间", d.Modified().Local().Format("2006-01-02 15:04:05"))
			}
			if m.infoMessage != "" {
				statusText(m.infoMessage).FontSize(13)
			}
		})
	}, func() {
		if ui.Button("复制路径").Ghost().Disabled(m.writingCopy).Clicked() {
			m.cancelDifferenceCopy()
			if err := app.SetClipboardText(m.info); err != nil {
				m.infoMessage = "无法复制路径"
			} else {
				m.infoMessage = "已复制完整路径"
			}
		}
		if ui.Button("在文件管理器中显示").Ghost().Disabled(m.revealing).Clicked() {
			m.revealFile()
		}
		if ui.Button("关闭").Clicked() {
			open = false
		}
	})
	if !open {
		m.infoSlot = nil
		m.info, m.infoMessage = "", ""
		ui.After(m.advance)
	}
}
