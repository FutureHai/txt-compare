package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"txt-compare/internal/core"
)

func TestPhase12ExportUI(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	phase8Command(t, m, "导出差异报告…", false)
	m.assignText(0, "a\nsame\ndel\nb\nlast\n")
	m.assignText(1, "x\nextra\r\nsame\nb\nlast\r\n")
	waitFor(t, m, func() bool { return m.result != nil })
	m.kindMask = 1<<core.Add | 1<<core.End
	m.filter(2)
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	open := func() {
		phase8Command(t, m, "导出差异报告…", true)()
		requireOK(t, s.Frame())
		requireOK(t, s.Advance(300*time.Millisecond))
		if !m.report.open {
			t.Fatal("未打开导出")
		}
	}
	click := func(label string) { t.Helper(); requireOK(t, s.ClickLabel(label)); requireOK(t, s.Frame()) }
	closePanel := func() { requireOK(t, s.Advance(300*time.Millisecond)) }
	open()
	if p := os.Getenv("TXT_COMPARE_QA"); p != "" {
		requireOK(t, s.Screenshot(filepath.Join(p, "export.png")))
	}
	requireOK(t, s.Keys("esc"))
	closePanel()
	if m.report.open {
		t.Fatal("Esc 未关闭导出")
	}
	open()
	requireOK(t, s.Driver().QueueSaveFile("", app.ErrCanceled))
	click("选择保存位置…")
	closePanel()
	if m.exporting != nil || m.note != "" {
		t.Fatal("取消保存改变界面", m.note)
	}
	open()
	click("报告上下文行数")
	requireOK(t, s.Keys("cmd+a"))
	requireOK(t, s.Type("101"))
	requireOK(t, s.Frame())
	if !s.HasText("请输入 0–100 的整数") {
		t.Fatal(s.Texts())
	}
	requireOK(t, s.Keys("cmd+a"))
	requireOK(t, s.Type("1"))
	requireOK(t, s.Frame())
	path := filepath.Join(dir, "对照 结果.html")
	requireOK(t, s.Driver().QueueSaveFile(path, nil))
	click("选择保存位置…")
	waitFor(t, m, func() bool { return m.exporting == nil })
	closePanel()
	body, e := os.ReadFile(path)
	requireOK(t, e)
	if !bytes.Contains(body, []byte("<code>extra</code>")) || bytes.Contains(body, []byte("<code>del</code>")) || !strings.Contains(string(body), "前后各 1 行上下文") {
		t.Fatal("筛选范围错误")
	}
	open()
	click("CSV 差异摘要")
	click("仅导出当前筛选")
	path = filepath.Join(dir, "report.csv")
	requireOK(t, s.Driver().QueueSaveFile(path, nil))
	click("选择保存位置…")
	waitFor(t, m, func() bool { return m.exporting == nil })
	body, e = os.ReadFile(path)
	requireOK(t, e)
	records, e := csv.NewReader(bytes.NewReader(body)).ReadAll()
	requireOK(t, e)
	if len(records) != 5 || records[2][0] != "2" || records[1][5] != "1" || records[1][6] != "1" || records[4][0] != "合计 3 处" {
		t.Fatal(records)
	}
}

func TestPhase12Report(t *testing.T) {
	m, _ := workspace(t)
	dir := t.TempDir()
	a := saveSample(t, filepath.Join(dir, "left & 1.html"), "H\nold\nsame\ndel\nb\nlast\n")
	b := saveSample(t, filepath.Join(dir, "right.csv"), "H\nnew\n<script>alert('&')</script>\r\nsame\nb\nlast\r\n")
	m.assign(0, a)
	m.assign(1, b)
	waitFor(t, m, func() bool { return m.result != nil })
	m.kindMask = 1<<core.Add | 1<<core.End
	m.filter(2)
	for _, asCSV := range []bool{false, true} {
		r := m.reportSnapshot(asCSV, true, false, 1)
		var buf bytes.Buffer
		requireOK(t, r.write(t.Context(), &buf, func(int) {}))
		body := buf.String()
		if strings.Contains(body, dir) || strings.Contains(body, "<script>") {
			t.Fatal("泄露路径或原始标记")
		}
		if asCSV {
			rows, e := csv.NewReader(&buf).ReadAll()
			requireOK(t, e)
			if len(rows) != 4 || strings.Join(rows[1][:9], ",") != "1,,,3,3,0,1,0,0" || rows[2][0] != "3" || rows[3][0] != "合计 2 处" || strings.Contains(body, "alert") {
				t.Fatal(rows)
			}
		} else {
			for _, v := range []string{"&lt;script&gt;", "left &amp; 1.html", "<code>same</code>", "#3 换行", "CRLF", "</html>"} {
				if !strings.Contains(body, v) {
					t.Fatal(v)
				}
			}
			for _, v := range []string{"<code>old", "<code>new", "<code>del", "<code>H"} {
				if strings.Contains(body, v) {
					t.Fatal(v)
				}
			}
			r.pathsVisible = true
			buf.Reset()
			requireOK(t, r.write(t.Context(), &buf, func(int) {}))
			if !strings.Contains(buf.String(), dir) {
				t.Fatal("授权后缺少路径")
			}
		}
	}
	r := m.reportSnapshot(false, false, false, 0)
	save := func(p string) error { return r.save(t.Context(), p, func(int) {}, func() bool { return true }) }
	alias := filepath.Join(dir, "alias.html")
	requireOK(t, os.Link(a, alias))
	for _, p := range []string{a, b, alias} {
		if !errors.Is(save(p), errSource) {
			t.Fatal("源文件保护失败")
		}
	}
	if link := filepath.Join(dir, "sym.html"); os.Symlink(a, link) == nil && save(link) == nil {
		t.Fatal("链接保护失败")
	}
	path := saveSample(t, filepath.Join(dir, "old.html"), "unchanged")
	ctx, cancel := context.WithCancel(t.Context())
	if err := r.save(ctx, path, func(int) { cancel() }, func() bool { return true }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := r.save(t.Context(), path, func(int) {}, func() bool { return false }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if data, e := os.ReadFile(path); e != nil || string(data) != "unchanged" {
		t.Fatal("取消覆盖目标")
	}
	if err := r.save(t.Context(), path, func(int) { requireOK(t, os.WriteFile(path, []byte("external changed"), 0600)) }, func() bool { return true }); !errors.Is(err, errDestination) {
		t.Fatal("并发改写未拦截", err)
	}
	if files, _ := filepath.Glob(filepath.Join(dir, ".txt-compare-*")); len(files) > 0 {
		t.Fatal("残留临时文件")
	}
	if err := r.write(t.Context(), failedWriter{}, func(int) {}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatal("写错误未返回", err)
	}
	requireOK(t, save(path))
	if data, _ := os.ReadFile(a); !strings.HasPrefix(string(data), "H\nold") {
		t.Fatal("改写源文件")
	}
}

type failedWriter struct{}

func (failedWriter) Write(p []byte) (int, error) { return 0, io.ErrShortWrite }

func TestPhase12CancelExport(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	m.assignText(0, strings.Repeat("left\nsame\n", 35000))
	m.assignText(1, strings.Repeat("right\nsame\n", 35000))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	for _, how := range []string{"button", "esc", "swap", "restart"} {
		path := saveSample(t, filepath.Join(dir, "cancel.html"), "old")
		m.startReport(path, m.reportSnapshot(false, false, false, 3))
		phase8Command(t, m, "导出差异报告…", false)
		switch how {
		case "button":
			requireOK(t, s.Frame())
			requireOK(t, s.ClickLabel("取消导出"))
		case "esc":
			requireOK(t, s.Keys("esc"))
		case "swap":
			m.swap()
		case "restart":
			m.compare()
		}
		waitFor(t, m, func() bool { return m.exporting == nil && m.result != nil })
		if data, e := os.ReadFile(path); e != nil || string(data) != "old" {
			t.Fatal(how, "取消未保留目标")
		}
		if files, _ := filepath.Glob(filepath.Join(dir, ".txt-compare-*")); len(files) > 0 {
			t.Fatal("临时文件未清除")
		}
	}
}
