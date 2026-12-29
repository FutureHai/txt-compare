package main

import (
	"context"
	"fmt"
	"github.com/vivaui/viva/app"
	"strings"
	"time"
	"txt-compare/internal/core"
)

const (
	copyLeft = iota
	copyRight
	copyBoth
	copySummary
	copyFilteredLeft
	copyFilteredRight
	copyFilteredSummary
)

var copyNames = [...]string{"复制左侧差异", "复制右侧差异", "复制左右对照", "复制全部差异摘要", "复制筛选后的左侧变更", "复制筛选后的右侧变更", "复制筛选差异摘要"}

// 单侧只取原始物理行，不经过显示筛选、空白标记或换行转换。
func originalLines(d *core.Document, first, last int32) string {
	if first == 0 {
		return ""
	}
	text, end := d.Line(int(last))
	return d.Between(core.Hit{Line: int(first)}, core.Hit{Line: int(last), Span: core.Span{Start: len(text) + len(end)}})
}

func differenceText(ctx context.Context, r *core.Result, docs [2]*core.Document, index, kind int, order core.View, mask core.KindMask) string {
	var b strings.Builder
	if ctx.Err() != nil {
		return ""
	}
	if kind == copyFilteredLeft || kind == copyFilteredRight {
		side := kind - copyFilteredLeft
		return r.ChangedText(ctx, docs[side], side, mask)
	}
	if kind == copySummary || kind == copyFilteredSummary {
		counts := r.Counts
		if kind == copySummary {
			order = r.View(0)
			mask = 0
		} else {
			for k := core.Edit; k <= core.End; k++ {
				if !mask.Includes(k) {
					counts[k] = 0
				}
			}
		}
		// 按常见摘要行长度预留，限制单次预分配，取消后可立即释放。
		b.Grow(min(32<<20, order.BlockCount()*32))
		fmt.Fprintf(&b, "共 %d 处差异 · 修改 %d 行 · 新增 %d 行 · 删除 %d 行 · 换行 %d 行\n", order.BlockCount(), counts[core.Edit], counts[core.Add], counts[core.Remove], counts[core.End])
		if r.Meta {
			b.WriteString("编码或 BOM 不同\n")
		}
		b.WriteString("序号\t左侧行号\t右侧行号\t修改\t新增\t删除\t换行\n")
		for ordinal := range order.BlockCount() {
			j := order.BlockIndex(ordinal)
			v := r.FilteredBlockInfo(ctx, j, mask)
			if ctx.Err() != nil {
				return ""
			}
			fmt.Fprintf(&b, "%d\t%s\t%s\t%d\t%d\t%d\t%d\n", j+1, lineRange(v.First[0], v.Last[0]), lineRange(v.First[1], v.Last[1]), v.Counts[core.Edit], v.Counts[core.Add], v.Counts[core.Remove], v.Counts[core.End])
		}
		return b.String()
	}
	v := r.FilteredBlockInfo(ctx, index, 0)
	if ctx.Err() != nil {
		return ""
	}
	var fragments [2]string
	for i, d := range docs {
		fragments[i] = originalLines(d, v.First[i], v.Last[i])
	}
	if kind != copyBoth {
		return fragments[kind]
	}
	b.Grow(len(fragments[0]) + len(fragments[1]) + 128)
	for i, text := range fragments {
		fmt.Fprintf(&b, "【%s · %s】\n", sides[i], lineRange(v.First[i], v.Last[i]))
		for len(text) > 0 {
			if ctx.Err() != nil {
				return ""
			}
			size := min(len(text), 64<<10)
			b.WriteString(text[:size])
			text = text[size:]
		}
		if i == 0 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func (m *model) cancelDifferenceCopy() {
	if m.copiedTimer != nil {
		m.copiedTimer.Stop()
		m.copiedTimer = nil
	}
	if m.cancelCopy != nil {
		m.cancelCopy()
		m.cancelCopy = nil
		m.copyFiltered = false
	}
}
func (m *model) copyTextNow(text string) {
	m.cancelDifferenceCopy()
	if text == "" || m.writingCopy {
		return
	}
	if err := app.SetClipboardText(text); err != nil {
		m.note = "无法写入剪贴板"
	}
}

// 取消与发布在事件线程裁决。进入系统剪贴板写入后不再接受取消。
func (m *model) copyDifference(index, kind int) {
	r := m.result
	if r == nil || len(r.Blocks) == 0 || m.writingCopy || kind < copySummary && (index < 0 || index >= len(r.Blocks)) {
		return
	}
	m.cancelDifferenceCopy()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelCopy = cancel
	m.copyFiltered = kind > copySummary
	order, mask := m.order, m.kindMask
	docs := [2]*core.Document{m.docs[0].doc, m.docs[1].doc}
	m.run(6, func() {
		value := differenceText(ctx, r, docs, index, kind, order, mask)
		if ctx.Err() != nil {
			return
		}
		m.post(func() {
			if ctx.Err() != nil || r != m.result {
				return
			}
			m.cancelDifferenceCopy()
			if value == "" {
				m.note = "该侧没有可复制的差异"
				return
			}
			m.writingCopy = true
			m.run(6, func() {
				err := app.SetClipboardText(value)
				m.post(func() {
					m.writingCopy = false
					if err != nil {
						m.note = "无法写入剪贴板，请检查系统剪贴板或缩小复制范围"
					} else if m.result == r {
						var timer *time.Timer
						timer = time.AfterFunc(1500*time.Millisecond, func() {
							m.post(func() {
								if m.copiedTimer == timer {
									m.copiedTimer = nil
								}
							})
						})
						m.copiedTimer = timer
					}
				})
			})
		})
	})
}
