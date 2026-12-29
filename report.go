package main

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"txt-compare/internal/core"
)

//go:embed report_header.html
var reportHeader string

// 只传不可变的快照与筛选参数。后台写入不读取窗口状态。
type reportData struct {
	result            *core.Result
	docs              [2]*core.Document
	paths             [2]string
	loaded            [2]time.Time
	compared          time.Time
	stale             [2]bool
	view              core.View
	mask              core.KindMask
	lines             int
	csv, pathsVisible bool
}

func (m *model) reportSnapshot(csv, filtered, paths bool, lines int) reportData {
	r := reportData{result: m.result, compared: m.comparedAt, csv: csv, lines: lines, pathsVisible: paths}
	r.view = r.result.View(0)
	if filtered {
		r.mask = m.kindMask
		r.view = m.order
	}
	for i, s := range m.docs {
		r.docs[i], r.paths[i], r.loaded[i], r.stale[i] = s.doc, s.path, s.loadedAt, s.stale
	}
	return r
}

func (r reportData) write(ctx context.Context, w io.Writer, progress func(int)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	out := bufio.NewWriterSize(w, 64<<10)
	counts := r.result.Counts
	for k := core.Edit; k <= core.End; k++ {
		if !r.mask.Includes(k) {
			counts[k] = 0
		}
	}
	blocks := r.view.BlockCount()
	if r.csv {
		// 只写固定标题与数字，分开起止行，避免表格软件自动把区间当日期或执行原文公式。
		out.WriteString("\uFEFF全文序号,左侧起始行,左侧结束行,右侧起始行,右侧结束行,修改,新增,删除,换行,快照状态\r\n")
		state := "比较快照"
		if r.stale[0] || r.stale[1] {
			state = "此前快照"
		}
		for j := 0; j < blocks; j++ {
			if j%256 == 0 {
				progress(j * 99 / blocks)
			}
			idx := r.view.BlockIndex(j)
			info := r.result.FilteredBlockInfo(ctx, idx, r.mask)
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(out, "%d,%s,%s,%s,%s,%d,%d,%d,%d,%s\r\n", idx+1, reportLine(info.First[0]), reportLine(info.Last[0]), reportLine(info.First[1]), reportLine(info.Last[1]), info.Counts[core.Edit], info.Counts[core.Add], info.Counts[core.Remove], info.Counts[core.End], state); err != nil {
				return err
			}
		}
		fmt.Fprintf(out, "合计 %d 处,,,,,%d,%d,%d,%d,%s\r\n", blocks, counts[core.Edit], counts[core.Add], counts[core.Remove], counts[core.End], state)
	} else {
		out.WriteString(reportHeader)
		scope := "全部差异"
		if r.mask != 0 {
			scope = "筛选差异"
		}
		fmt.Fprintf(out, "<header><div>TXT COMPARE　/　%s　·　%s</div><h1>文本差异报告</h1><p>%d 处差异　·　修改 %d　新增 %d　删除 %d　换行 %d　·　前后各 %d 行上下文</p>", scope, r.compared.Format(time.DateTime), blocks, counts[core.Edit], counts[core.Add], counts[core.Remove], counts[core.End], r.lines)
		if r.result.Meta {
			out.WriteString("<p>编码或 BOM 不同</p>")
		}
		out.WriteString("</header><table><colgroup><col class=type><col class=num><col><col class=num><col></colgroup><thead><tr><th>差异</th>")
		for i, path := range r.paths {
			name := "粘贴文本"
			if path != "" {
				name = filepath.Base(path)
				if r.pathsVisible {
					name = path
				}
			}
			state := ""
			if r.stale[i] {
				state = " · 此前快照，磁盘文件已变化或不可读"
			}
			fmt.Fprintf(out, "<th colspan=2>%s · %s<small>%s · 快照 %s%s</small></th>", sides[i], html.EscapeString(name), html.EscapeString(r.docs[i].Encoding), r.loaded[i].Format(time.DateTime), state)
		}
		out.WriteString("</tr></thead><tbody>")
		view := r.result.FilteredView(ctx, 2, r.lines, r.mask)
		if blocks == 0 {
			out.WriteString("<tr><td colspan=5>当前范围没有差异</td></tr>")
		}
		block := 0
		for j := 0; j < view.Len(); j++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			if j%256 == 0 {
				progress(j * 99 / view.Len())
			}
			a := view.At(j)
			if a < 0 {
				out.WriteString("<tr class=fold><td colspan=5>···</td></tr>")
				continue
			}
			row := r.result.Row(a)
			label := ""
			if row.Kind != core.Same {
				for block+1 < len(r.result.Blocks) && r.result.Blocks[block+1] <= a {
					block++
				}
				label = fmt.Sprintf("#%d %s", block+1, kinds[row.Kind])
			}
			if _, err := fmt.Fprintf(out, "<tr class=k%d><td>%s</td>", row.Kind, label); err != nil {
				return err
			}
			for i, n := range row.Line {
				if n == 0 {
					out.WriteString("<td></td><td class=gap></td>")
					continue
				}
				text, end := r.docs[i].Line(int(n))
				fmt.Fprintf(out, "<td>%d</td><td><code>", n)
				// 分段转义，超长行写入期间也可取消，不构造整行转义副本。
				for len(text) > 0 {
					if err := ctx.Err(); err != nil {
						return err
					}
					size := min(len(text), 32<<10)
					if _, err := out.WriteString(html.EscapeString(text[:size])); err != nil {
						return err
					}
					text = text[size:]
				}
				out.WriteString("</code>")
				if row.Kind == core.End || row.Kind == core.Edit {
					fmt.Fprintf(out, "<span>%s</span>", endName(end))
				}
				out.WriteString("</td>")
			}
			out.WriteString("</tr>\n")
		}
		out.WriteString("</tbody></table></main></body></html>")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return out.Flush()
}

func reportLine(n int32) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

var errExtension = errors.New("文件扩展名与报告格式不符")
var errSource = errors.New("不能覆盖比较源文件，请选择其他位置")
var errDestination = errors.New("目标文件已变化或不可用，请重新选择")

// 拒绝覆盖源路径、原始文件身份、链接和非普通文件。保存前再次核对目标。
func (r reportData) destination(path string) (os.FileInfo, error) {
	target, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, errDestination
	}
	for i, p := range r.paths {
		if p == "" {
			continue
		}
		src, err := filepath.Abs(p)
		if err != nil {
			return nil, errDestination
		}
		if src == path || r.docs[i].SameFile(target) {
			return nil, errSource
		}
		if current, e := os.Stat(src); e == nil && target != nil && os.SameFile(current, target) {
			return nil, errSource
		}
	}
	if target != nil && !target.Mode().IsRegular() {
		return nil, errDestination
	}
	return target, nil
}

func (r reportData) save(ctx context.Context, path string, progress func(int), commit func() bool) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return errDestination
	}
	old, err := r.destination(path)
	if err != nil {
		return err
	}
	ext := ".html"
	if r.csv {
		ext = ".csv"
	}
	if !strings.EqualFold(filepath.Ext(path), ext) {
		return errExtension
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".txt-compare-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = r.write(ctx, f, progress)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	now, err := r.destination(path)
	if err != nil {
		return err
	}
	if (old == nil) != (now == nil) || old != nil && (!os.SameFile(old, now) || old.Size() != now.Size() || !old.ModTime().Equal(now.ModTime())) {
		return errDestination
	}
	if ctx.Err() != nil || !commit() {
		return context.Canceled
	}
	return os.Rename(f.Name(), path)
}
