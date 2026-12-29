package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type reportOptions struct {
	open, csv, filtered, paths bool
	lines                      string
}
type reportJob struct {
	cancel  context.CancelFunc
	done    chan struct{}
	sealed  atomic.Bool
	percent atomic.Int32
}

func (m *model) openReport() {
	if m.result == nil || m.exporting != nil {
		return
	}
	m.report = reportOptions{open: true, filtered: m.kindMask != 0, lines: strconv.Itoa(m.contextLines)}
}

func (m *model) reportDialog() {
	opts := &m.report
	ui.Modal(&opts.open, "导出差异报告", ui.ModalSpec{Width: 480}, func() {
		ui.Column().FillWidth().Gap(12).DrawOver(dialogHeading("导出差异报告")).Children(func() {
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				for i, name := range []string{"HTML 左右对照", "CSV 差异摘要"} {
					ui.KeyInt(i)
					b := ui.Button(name).Grow(1)
					if opts.csv != (i == 1) {
						b.Ghost()
					} else {
						b.Background(alpha(m.accent(0), .12)).Color(m.accent(0))
					}
					if b.Clicked() {
						opts.csv = i == 1
					}
				}
			})
			n := len(m.result.Blocks)
			ui.Row().FillWidth().Items(ui.Center).Children(func() {
				ui.Checkbox(&opts.filtered, "仅导出当前筛选").Disabled(m.kindMask == 0)
				ui.Spacer()
				if opts.filtered {
					ui.Textf("%s · %d / %d 处", m.kindNames(), m.order.BlockCount(), n).FontSize(13).Muted()
				} else {
					ui.Textf("全部 %d 处", n).FontSize(13).Muted()
				}
			})
			if opts.csv {
				ui.Text("包含原始序号、左右行号和统计，不含路径及正文。").FontSize(13).Muted()
			} else {
				ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Text("差异前后各保留").FontSize(13)
					ui.TextField(&opts.lines, "报告上下文行数", "0–100").Width(86).Height(30)
					ui.Text("行上下文").FontSize(13)
				})
				ui.Checkbox(&opts.paths, "包含完整文件路径").Disabled(m.docs[0].path == "" && m.docs[1].path == "")
				ui.Text("HTML 包含原文片段，可离线打开。分享前请检查内容。").FontSize(13).Muted()
			}
			ui.Row().FillWidth().Height(1).Background(m.palette.Border)
			ui.Text("比较完成于 " + m.comparedAt.Format(time.DateTime)).Muted().FontSize(13)
			for i, s := range m.docs {
				if s.stale {
					statusText(sides[i] + "文件已变化或不可读，将导出此前快照。").FontSize(13).Color(m.palette.Danger)
				}
			}
		})
	}, func() {
		lines, err := strconv.Atoi(strings.TrimSpace(opts.lines))
		invalid := !opts.csv && (err != nil || lines < 0 || lines > maxContextLines)
		if invalid {
			statusText("请输入 0–100 的整数").FontSize(13).Color(m.palette.Danger)
		}
		if ui.Button("取消").Ghost().Clicked() {
			opts.open = false
		}
		if ui.Button("选择保存位置…").Disabled(invalid).Clicked() {
			opts.open = false
			ui.After(func() { m.pickReport(lines) })
		}
	})
	if !opts.open {
		ui.After(m.advance)
	}
}

func (m *model) pickReport(lines int) {
	if m.result == nil || m.picking || m.exporting != nil {
		return
	}
	opts, r := m.report, m.result
	ext := "html"
	if opts.csv {
		ext = "csv"
	}
	m.picking = true
	path, err := app.SaveFile(app.SaveFileOptions{Title: "导出差异报告", SuggestedName: "Txt-Compare." + ext, DefaultExtension: ext, Filters: []app.FileFilter{{Name: strings.ToUpper(ext), Pattern: "*." + ext}}})
	m.picking = false
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		m.note = "无法打开保存对话框"
		return
	}
	if path == "" || m.result != r {
		return
	}
	if filepath.Ext(path) == "" {
		path += "." + ext
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			m.note = "请在保存窗口中指定含扩展名的完整文件名"
			return
		}
	}
	m.startReport(path, m.reportSnapshot(opts.csv, opts.filtered, opts.paths, lines))
}

func (m *model) startReport(path string, data reportData) {
	if m.exporting != nil || data.result != m.result || m.result == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &reportJob{cancel: cancel, done: make(chan struct{})}
	m.exporting = job
	m.note = ""
	go func() {
		progress := func(n int) {
			if job.percent.Swap(int32(n)) != int32(n) {
				m.wake.Invalidate()
			}
		}
		// 最终替换与取消只能有一个成功，避免已保存却提示取消。
		err := data.save(ctx, path, progress, func() bool { return job.sealed.CompareAndSwap(false, true) })
		cancel()
		close(job.done)
		m.post(func() {
			m.exporting = nil
			if data.result != m.result {
				return
			}
			switch {
			case err == nil:
				m.note = "已导出 " + filepath.Base(path)
			case errors.Is(err, context.Canceled):
				m.note = "已取消导出"
			case errors.Is(err, errDestination) || errors.Is(err, errSource) || errors.Is(err, errExtension):
				m.note = err.Error()

			default:
				m.note = "导出失败，请检查文件名、目录权限及剩余空间"
			}
		})
	}()
}
func (m *model) cancelReport() {
	if job := m.exporting; job != nil && job.sealed.CompareAndSwap(false, true) {
		job.cancel()
	}
}

func (m *model) reportProgress() {
	job := m.exporting
	statusText(fmt.Sprintf("正在导出 %d%%", job.percent.Load())).FontSize(13)
	if ui.Button("取消导出").Small().Disabled(job.sealed.Load()).Clicked() {
		m.cancelReport()
	}
}
