package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"txt-compare/internal/core"
)

func TestPhase11OpenBatch(t *testing.T) {
	m, _ := workspace(t)
	dir := t.TempDir()
	a := saveSample(t, filepath.Join(dir, "A.txt"), "aa")
	b := saveSample(t, filepath.Join(dir, "B.txt"), "bb")
	alias := filepath.Join(dir, "link.txt")
	if err := os.Symlink(a, alias); err != nil {
		requireOK(t, os.Link(a, alias))
	}
	paths := []string{a, alias}
	lower := filepath.Join(dir, "a.txt")
	if e := core.Check(lower); e == nil {
		paths = append(paths, lower)
	}
	m.accept(append(paths, b, "unreadable-third.txt"))
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[0].path != a || m.docs[1].path != b || !strings.Contains(m.note, "重复项") || !strings.Contains(m.note, "unreadable-third.txt") || strings.Contains(m.note, "B.txt") {
		t.Fatal("同文件重复占槽或未提示溢出", m.note)
	}
	old := m.result
	m.accept([]string{a, filepath.Join(dir, "missing")})
	if m.result != old || !strings.Contains(m.note, "missing") {
		t.Fatal("无效文件影响原会话")
	}
	m.assign(1, alias)
	waitFor(t, m, func() bool { return m.result != nil })
	if len(m.result.Blocks) != 0 || m.docs[1].path != alias {
		t.Fatal("指定侧仍应允许同文件")
	}
}

func TestPhase11Focus(t *testing.T) {
	m, s := workspace(t)
	m.assignText(1, "a a a a a a")
	waitFor(t, m, func() bool { return m.docs[1].doc != nil })
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+f"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("查找侧别"))
	requireOK(t, s.ClickLabel("双侧"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("查找原文"))
	requireOK(t, s.Type("z"))
	requireOK(t, s.Keys("enter"))
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("esc"))
	expectFocus(t, s, "右侧原文")
	requireOK(t, s.Keys("cmd+f"))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+a"))
	requireOK(t, s.Type("a"))
	requireOK(t, s.Keys("enter"))
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("查找结果"))
	requireOK(t, s.Advance(280*time.Millisecond))
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Advance(280*time.Millisecond))
	expectFocus(t, s, "查找原文")
	requireOK(t, s.Keys("enter"))
	requireOK(t, s.Frame())
	if m.matchNumber != 2 || m.resultList {
		t.Fatal("Esc 关闭列表后未继续查找")
	}
}

func TestPhase11Regex(t *testing.T) {
	for _, c := range []struct {
		line, q string
		fold    bool
		want    int
	}{
		{"a+b a+b", "\\Qa+b", false, 2}, {"A+B a+b", "\\Qa+b", true, 2}, {"za-a-a", "a-a", false, 1}, {"za-a-a", "a[-]a", false, 1}, {"猫a-a-a", "a-a", false, 1}, {"aa aa", "^aa", false, 1},
	} {
		m, err := core.SearchWithOptions(t.Context(), core.FromText(c.line), c.q, core.SearchOptions{Regex: true, Whole: true, Fold: c.fold})
		if err != nil || m.Len() != c.want {
			t.Errorf("未正确匹配 %q %q, %v", c.line, c.q, err)
		}
	}
}

func TestPhase11ResultPages(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, strings.Repeat("服务\tport 80\n", 9))
	m.assignText(1, strings.Repeat("服务\tport 90\n", 7))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	m.startSearch(false)
	m.findSide = bothSides
	m.query = "port"
	m.find(1)
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("查找结果"))
	requireOK(t, s.Advance(300*time.Millisecond))
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "matches.png")))
	}
	if !s.HasText("左侧 9") || !s.HasText("右侧 7") || !s.HasText("左侧  第 1 行  第 9 列") {
		t.Fatal(s.Texts())
	}
	for _, step := range []struct {
		key   string
		start int
	}{{"pagedown", 5}, {"末页", 15}, {"pageup", 10}, {"首页", 0}} {
		if strings.HasPrefix(step.key, "page") {
			requireOK(t, s.Keys(step.key))
		} else {
			requireOK(t, s.ClickLabel(step.key))
		}
		requireOK(t, s.Frame())
		if m.resultStart != step.start {
			t.Fatalf("%s 错误 %d", step.key, m.resultStart)
		}
	}
	requireOK(t, s.ClickLabel("匹配序号"))
	requireOK(t, s.Keys("pagedown"))
	requireOK(t, s.Frame())
	if m.resultStart != 5 {
		t.Fatal("输入框内未正确翻页", m.resultStart)
	}
	requireOK(t, s.Type("17"))
	requireOK(t, s.Keys("enter"))
	requireOK(t, s.Frame())
	if !m.resultList || m.resultError == "" || m.matchNumber != 1 {
		t.Fatal("无效序号影响当前目标")
	}
	requireOK(t, s.Keys("cmd+a"))
	requireOK(t, s.Type("11"))
	requireOK(t, s.Keys("enter"))
	requireOK(t, s.Frame())
	if m.resultList || m.matchNumber != 11 || m.hitSide != 1 || m.hit.Line != 2 {
		t.Fatal(m.findMsg, m.hit)
	}
	expectFocus(t, s, "查找原文")
	m.resetFind()
	m.query = "["
	m.useRegex = true
	m.find(1)
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	requireOK(t, s.Frame())
	if !s.HasText("正则有误 · 缺少 ]") {
		t.Fatal("没有具体错误信息")
	}
}

func TestPhase11FilteredCopy(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "a\nsame\ndel\nb\nlast\n")
	m.assignText(1, "x\nextra\r\nsame\nb\nlast\r\n")
	waitFor(t, m, func() bool { return m.result != nil })
	m.kindMask = 1<<core.Add | 1<<core.End
	m.filter(2)
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	run := func(name string) string {
		phase8Command(t, m, name, true)()
		waitFor(t, m, func() bool { return m.cancelCopy == nil && !m.writingCopy })
		return s.Driver().Clipboard()
	}
	if run("复制筛选后的左侧变更") != "last\n" || run("复制筛选后的右侧变更") != "extra\r\nlast\r\n" {
		t.Fatal("筛选未按指定行复制")
	}
	value := run("复制筛选差异摘要")
	if !strings.Contains(value, "共 2 处差异 · 修改 0 行 · 新增 1 行 · 删除 0 行 · 换行 1 行") || !strings.Contains(value, "1\t—\t2\t0\t1\t0\t0\n3\t5\t5\t0\t0\t0\t1\n") {
		t.Fatal(value)
	}
	if !strings.Contains(run("复制全部差异摘要"), "共 3 处差异") {
		t.Fatal("全文摘要被筛选")
	}
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("差异目录"))
	requireOK(t, s.Advance(300*time.Millisecond))
	if s.HasText("#2") || !s.HasText("#1") || !s.HasText("#3") || !s.HasText("extra") {
		t.Fatal(s.Texts())
	}
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "directory.png")))
	}
	requireOK(t, s.ClickLabel("全部"))
	requireOK(t, s.Frame())
	if !s.HasText("#2") {
		t.Fatal("目录不能查看全部")
	}
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Advance(300*time.Millisecond))
	m.kindMask = 1 << core.Add
	m.filter(1)
	phase8Command(t, m, "复制筛选后的左侧变更", false)
	for _, how := range []string{"esc", "switch", "new", "swap"} {
		s.Driver().SetClipboard("before")
		phase8Command(t, m, "复制筛选后的右侧变更", true)()
		deliver := comparisonEvent(t, m)
		requireOK(t, s.Frame())
		switch how {
		case "esc":
			requireOK(t, s.Keys("esc"))
		case "switch":
			m.filter(0)
			m.kindMask = 1 << core.Add
			m.filter(1)
		case "new":
			m.copyTextNow("before")
		case "swap":
			m.swap()
		}
		deliver()
		if m.cancelCopy != nil || m.writingCopy || s.Driver().Clipboard() != "before" {
			t.Fatal(how, "旧任务覆盖剪贴板")
		}
	}
}
