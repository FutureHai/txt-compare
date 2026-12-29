package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"txt-compare/internal/core"
)

func numberedRows() string {
	var b strings.Builder
	for j := 1; j <= 200; j++ {
		fmt.Fprintf(&b, "line-%03d\n", j)
	}
	return b.String()
}

func TestPhase8SecondSide(t *testing.T) {
	m, s := workspace(t)
	text := numberedRows()
	m.assignText(1, text)
	waitFor(t, m, func() bool { return m.docs[1].doc != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+f"))
	requireOK(t, s.Frame())
	requireOK(t, s.Type("line-100"))
	requireOK(t, s.Keys("enter"))
	waitFor(t, m, func() bool { return m.hit.Line == 100 })
	requireOK(t, s.Frame())
	s.Driver().SetClipboard(strings.Repeat("extra\n", 80) + text)
	requireOK(t, s.ClickLabel("粘贴到左侧"))
	requireOK(t, s.Frame())
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	row, ok := m.locate(m.full(position{1, 100}))
	if m.hit.Line != 100 || !ok || row < m.top || row >= m.top+m.rows {
		t.Error("补充另一侧后丢失查找目标")
	}
}

func TestPhase8ChangedQuery(t *testing.T) {
	m, s := workspace(t)
	text := numberedRows()
	m.assignText(0, "left\n"+text)
	m.assignText(1, "right\n"+text)
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	m.filter(1)
	finish := holdAlignment(t, m)
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+f"))
	requireOK(t, s.Frame())
	requireOK(t, s.Type("line-100"))
	requireOK(t, s.Keys("enter"))
	waitFor(t, m, func() bool { return m.hit.Line == 101 })
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+a"))
	requireOK(t, s.Type("absent"))
	requireOK(t, s.Keys("enter"))
	waitFor(t, m, func() bool { return m.findMsg == "未找到" })
	requireOK(t, s.Frame())
	finish()
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	if m.mode != 1 {
		t.Error("过期命中改变了显示模式")
	}
}

func TestPhase8SelectDuringComparison(t *testing.T) {
	m, s := workspace(t)
	text := numberedRows()
	m.assignText(0, "left\n"+text)
	m.assignText(1, "right\n"+text)
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	m.filter(1)
	finish := holdAlignment(t, m)
	m.focus = 0
	requireOK(t, s.Frame())
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+a"))
	if m.copyText() != "left\n"+text {
		t.Fatal("未能全选原文")
	}
	finish()
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+c"))
	if m.mode != 0 || s.Driver().Clipboard() != "left\n"+text {
		t.Error("全选后存在不可见的复制内容")
	}
}

func TestPhase8HistoryDelete(t *testing.T) {
	m, s := workspace(t)
	m.editHistory(&historyData{})
	path := saveSample(t, filepath.Join(t.TempDir(), "old.txt"), "old")
	m.assign(0, path)
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	m.clearSide(-1)
	path2 := saveSample(t, filepath.Join(t.TempDir(), "new.txt"), "new")
	m.assign(1, path2)
	deliver := comparisonEvent(t, m)
	m.showHistory()
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("删除第 1 条记录"))
	requireOK(t, s.Frame())
	deliver()
	if m.docs[1].doc == nil {
		t.Fatal("新文件未载入")
	}
	if len(m.history.Files) != 1 || m.history.Files[0].Left.Path != path2 {
		t.Error("删除旧记录导致新记录丢失")
	}
}

func phase8Command(t *testing.T, m *model, title string, enabled bool) func() {
	t.Helper()
	for _, menu := range m.commands() {
		for _, item := range menu.Items {
			if item.Title == title {
				if item.Disabled == enabled {
					t.Fatalf("%s 禁用状态错误，期望可用 %v", title, enabled)
				}
				return func() { item.OnSelect() }
			}
		}
	}
	t.Fatalf("缺少菜单 %s", title)
	return nil
}

func TestPhase8Copy(t *testing.T) {
	m, s := workspace(t)
	phase8Command(t, m, "第一处差异", false)
	phase8Command(t, m, "复制全部差异摘要", false)
	m.assignText(0, "top\n\told \r\nmid\ntail")
	m.assignText(1, "top\n\tnew \rextra\nmid\nadded\ntail")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	phase8Command(t, m, "复制左侧差异", false)
	phase8Command(t, m, "第一处差异", true)()
	copyResult := func(name string) string {
		t.Helper()
		phase8Command(t, m, name, true)()
		waitFor(t, m, func() bool { return m.cancelCopy == nil && !m.writingCopy })
		return s.Driver().Clipboard()
	}
	if copyResult("复制左侧差异") != "\told \r\n" || copyResult("复制右侧差异") != "\tnew \rextra\n" {
		t.Fatal("复制丢失原始行尾或包含未变行")
	}
	both := copyResult("复制左右对照")
	if both != "【左侧 · 2】\n\told \r\n\n【右侧 · 2–3】\n\tnew \rextra\n" {
		t.Fatalf("对照内容不符 %q", both)
	}
	phase8Command(t, m, "最后一处差异", true)()
	if m.current != 1 {
		t.Fatal("未定位到末块")
	}
	phase8Command(t, m, "复制左侧差异", false)
	if copyResult("复制右侧差异") != "added\n" {
		t.Fatal("纯新增块复制错误")
	}
	m.filter(3)
	summary := copyResult("复制全部差异摘要")
	if !strings.Contains(summary, "共 2 处差异") || !strings.Contains(summary, "1\t2\t2–3\t1\t1\t0\t0\n2\t—\t5\t0\t1\t0\t0") || strings.Contains(summary, "added") {
		t.Fatal(summary)
	}
	m.swap()
	waitFor(t, m, func() bool { return m.result != nil })
	phase8Command(t, m, "最后一处差异", true)()
	phase8Command(t, m, "复制右侧差异", false)
	if copyResult("复制左侧差异") != "added\n" {
		t.Fatal("交换后的单侧块错误")
	}
}
func TestPhase8CancelCopy(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "a")
	m.assignText(1, "b")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	for _, how := range []string{"esc", "button", "replace", "newcopy"} {
		s.Driver().SetClipboard("before")
		m.copyDifference(-1, copySummary)
		deliver := comparisonEvent(t, m)
		requireOK(t, s.Frame())
		switch how {
		case "esc":
			requireOK(t, s.Keys("esc"))
		case "button":
			requireOK(t, s.ClickLabel("取消复制"))
		case "replace":
			m.assignText(0, "c")
		case "newcopy":
			m.copyTextNow("before")
		}
		deliver()
		if m.cancelCopy != nil || m.writingCopy || s.Driver().Clipboard() != "before" {
			t.Fatal(how, "取消后仍写入剪贴板")
		}
		waitFor(t, m, func() bool { return m.result != nil })
	}
}
func TestPhase8TextMenu(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "same\nold\r\nend")
	m.assignText(1, "same\nnew\nend")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	r := m.bounds[0]
	x, y := r.X+m.gutter(0)+7, r.Y+1.5*m.lh()
	requireOK(t, s.DoubleClick(x, y))
	requireOK(t, s.Frame())
	if m.copyText() != "old" {
		t.Fatal("没有选中修改行")
	}
	open := func() {
		t.Helper()
		requireOK(t, s.RightClick(x, y))
		requireOK(t, s.Advance(250*time.Millisecond))
		if !m.popup.open || m.popup.row != 1 || m.copyText() != "old" {
			t.Fatalf("右键丢失选区或定位错误 %+v", m.popup)
		}
	}
	open()
	if out := os.Getenv("TXT_COMPARE_QA"); out != "" {
		requireOK(t, s.Screenshot(filepath.Join(out, "text-menu.png")))
	}
	requireOK(t, s.ClickLabel("复制当前行"))
	requireOK(t, s.Frame())
	if s.Driver().Clipboard() != "old\r\n" || m.popup.open {
		t.Fatal("未复制当前行")
	}
	open()
	requireOK(t, s.ClickLabel("复制右侧差异"))
	waitFor(t, m, func() bool { return m.cancelCopy == nil && !m.writingCopy })
	if s.Driver().Clipboard() != "new\n" {
		t.Fatal("未复制右侧对应差异")
	}
	open()
	requireOK(t, s.ClickLabel("查找选中文本"))
	requireOK(t, s.Frame())
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	if !m.findOpen || m.findSide != 0 || m.query != "old" || m.hit.Line != 2 {
		t.Fatal("未按右键侧别查找选中文本")
	}
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("shift+f10"))
	requireOK(t, s.Frame())
	if !m.popup.open {
		t.Fatal("键盘未打开正文菜单")
	}
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	if m.popup.open || m.copyText() != "old" {
		t.Fatal("键盘关闭菜单影响选区")
	}
}
func TestPhase8Context(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, numberedRows())
	m.assignText(1, strings.Replace(numberedRows(), "line-100", "different", 1))
	waitFor(t, m, func() bool { return m.result != nil })
	m.filter(2)
	requireOK(t, s.Frame())
	if m.length() != 9 {
		t.Fatal("默认上下文行数错误", m.length())
	}
	requireOK(t, s.ClickLabel("差异及上下文"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("上下文行数…"))
	requireOK(t, s.Advance(250*time.Millisecond))
	if out := os.Getenv("TXT_COMPARE_QA"); out != "" {
		requireOK(t, s.Screenshot(filepath.Join(out, "context.png")))
	}
	edit := func(value string) {
		requireOK(t, s.ClickLabel("上下文行数"))
		requireOK(t, s.Keys("cmd+a"))
		requireOK(t, s.Type(value))
		requireOK(t, s.Keys("enter"))
		requireOK(t, s.Frame())
	}
	edit("101")
	if !m.linesOpen || m.linesError == "" || m.contextLines != 3 {
		t.Fatal("越界行数未拦截")
	}
	edit("0")
	if m.linesOpen || m.length() != 3 || m.contextLines != 0 {
		t.Fatal("零行上下文未生效", m.length(), m.linesInput)
	}
	n := newModel()
	defer n.shutdown()
	n.loadPreferences(m.prefDir)
	if n.contextLines != 0 {
		t.Fatal("未保存零行偏好")
	}
	m.setContextLines(5)
	if m.length() != 13 || m.mode != 2 {
		t.Fatal("上下文未立即刷新")
	}
	m.compare()
	waitFor(t, m, func() bool { return m.result != nil })
	if m.length() != 13 {
		t.Fatal("重算后上下文行数丢失")
	}
	m.restorePreferences()
	if m.contextLines != 3 || m.length() != 9 {
		t.Fatal("未恢复三行默认值")
	}
}
func TestPhase8Inline(t *testing.T) {
	m, s := workspace(t)
	prefix := strings.Repeat("中文", 4000)
	m.assignText(0, prefix+"x-keep-y\nfixed\nend")
	m.assignText(1, prefix+"A-keep-B\nfixed\nnew")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Frame())
	if m.current != 0 || m.x[0] < 1000 || m.x[1] < 1000 || len(m.changeCursor.spans[0]) != 2 || m.changeCursor.spans[0][0].Start != len(prefix) {
		t.Fatal("未定位长行首个变化", m.x, m.changeCursor)
	}
	requireOK(t, s.Keys("f8"))
	requireOK(t, s.Frame())
	if m.changeCursor.index != 1 || m.current != 0 {
		t.Fatal("未定位行内第二处变化")
	}
	if out := os.Getenv("TXT_COMPARE_QA"); out != "" {
		requireOK(t, s.Screenshot(filepath.Join(out, "inline.png")))
	}
	requireOK(t, s.Keys("shift+f8"))
	if m.changeCursor.index != 0 {
		t.Fatal("反向行内定位失败")
	}
	requireOK(t, s.Keys("shift+f8"))
	if m.changeCursor.index != 1 {
		t.Fatal("行内定位未循环")
	}
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Frame())
	if m.current != 1 || m.changeCursor.row != 2 || m.x[0] != 0 {
		t.Fatal("未定位到下一差异块")
	}
}

func TestPhase8DistantEdits(t *testing.T) {
	m, s := workspace(t)
	middle := strings.Repeat("SQL字段 ", 1000)
	m.assignText(0, "A"+middle+"x\nhead\nthird\n")
	m.assignText(1, "B"+middle+"y\nhead\nchanged\n")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	r := m.bounds[0]
	requireOK(t, s.Click(r.X+m.gutter(0)+2, r.Y+6))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("f8"))
	requireOK(t, s.Keys("f8"))
	requireOK(t, s.Frame())
	if len(m.changeCursor.spans[0]) != 2 || m.x[0] < 1000 || m.x[1] < 1000 {
		t.Error("远距变化未分开定位", m.changeCursor, m.x)
	}
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Keys("f8"))
	requireOK(t, s.Frame())
	if m.current != 1 || m.changeCursor.row != 2 {
		t.Error("F7 后的行内跳转回到旧光标")
	}
}
func TestPhase8Graphemes(t *testing.T) {
	prefix := strings.Repeat("a", 6000)
	for _, pair := range [][2]string{{"👨🏻‍💻", "👨🏽‍💻"}, {"é", "è"}, {"", "插入"}, {"🇨🇳", "🇨🇦"}} {
		var lines [2]string
		var indices [2]core.Index
		for i, body := range pair {
			lines[i] = prefix + body + "尾"
			indices[i] = core.FromText(lines[i]).Long[1]
		}
		changes := navigationSpans(lines, indices, core.Rules{})
		for i := range lines {
			if len(changes[i]) != 1 || changes[i][0].Start != len(prefix) || changes[i][0].Stop != len(prefix)+len(pair[i]) {
				t.Fatal("导航拆开了完整字素", pair, changes)
			}
		}
	}
}
func TestPhase8HistoryDeleteSame(t *testing.T) {
	m, _ := workspace(t)
	m.editHistory(&historyData{})
	p := saveSample(t, filepath.Join(t.TempDir(), "sample.txt"), "text")
	m.assign(0, p)
	m.assign(1, p)
	waitFor(t, m, func() bool { return m.result != nil })
	m.read(0, "", nil)
	deliver := comparisonEvent(t, m)
	m.historySingles = true
	m.deleteHistory(0)
	m.historySingles = false
	m.deleteHistory(0)
	deliver()
	waitFor(t, m, func() bool { return m.result != nil })
	if len(m.history.Files) != 0 || len(m.history.Pairs) != 0 {
		t.Fatal("迟到读取恢复了已删除的记录")
	}
	m.read(0, "", nil)
	waitFor(t, m, func() bool { return m.result != nil })
	if len(m.history.Files) != 1 || len(m.history.Pairs) != 1 {
		t.Fatal("重新读取后仍被排除")
	}
}
func TestPhase8CopyOriginalBoundaries(t *testing.T) {
	m, s := workspace(t)
	m.options[2] = true
	m.assignText(0, "same\n甲\n \r\n乙\r\nend")
	m.assignText(1, "same\n丙\n丁\nend")
	waitFor(t, m, func() bool { return m.result != nil })
	m.filter(1)
	m.copyDifference(0, copyLeft)
	waitFor(t, m, func() bool { return m.cancelCopy == nil && !m.writingCopy })
	if s.Driver().Clipboard() != "甲\n \r\n乙\r\n" {
		t.Fatal("块内空白行或换行符丢失")
	}
	m.assignText(0, "tail")
	m.assignText(1, "tail\r\n")
	waitFor(t, m, func() bool { return m.result != nil })
	for i, want := range []string{"tail", "tail\r\n"} {
		m.copyDifference(0, i)
		waitFor(t, m, func() bool { return m.cancelCopy == nil && !m.writingCopy })
		if s.Driver().Clipboard() != want {
			t.Fatal("纯换行块复制改变了原文")
		}
	}
}
