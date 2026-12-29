package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"txt-compare/internal/core"
)

func TestPhase10Results(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "port 80\nport 81\nPORT 82\nport 83\nport 84\nport 85\nport 86")
	m.assignText(1, "port 80\nport 91\nport 92\nport 93\nport 94\nport 95\nport 96")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+f"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("查找侧别"))
	requireOK(t, s.ClickLabel("双侧"))
	requireOK(t, s.Frame())
	if m.findSide != bothSides {
		t.Fatal("未选中双侧")
	}
	for _, label := range []string{"忽略大小写", "全词", "正则", "仅差异"} {
		requireOK(t, s.ClickLabel(label))
		requireOK(t, s.Frame())
	}
	expectFocus(t, s, "查找原文")
	requireOK(t, s.Type(`port [0-9]+`))
	requireOK(t, s.Keys("enter"))
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	requireOK(t, s.Frame())
	if m.matches.Len() != 12 || m.hitSide != 0 || m.hit.Line != 2 || m.current != -1 {
		t.Fatal(m.findMsg, m.hitSide, m.hit)
	}
	requireOK(t, s.ClickLabel("查找结果"))
	requireOK(t, s.Advance(250*time.Millisecond))
	requireOK(t, s.ClickLabel("下一页"))
	requireOK(t, s.Frame())
	if m.resultStart != 5 {
		t.Fatal(m.resultStart)
	}
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "results.png")))
	}
	requireOK(t, s.ClickLabel("匹配 7，右侧第 2 行，修改"))
	requireOK(t, s.Frame())
	if m.hitSide != 1 || m.hit.Line != 2 || m.matchNumber != 7 || m.resultList || m.current != -1 {
		t.Fatal("结果跳转错误", m.hitSide, m.hit, m.findMsg)
	}
	expectFocus(t, s, "查找原文")
	requireOK(t, s.Keys("shift+enter"))
	requireOK(t, s.Frame())
	if m.hitSide != 0 || m.hit.Line != 7 {
		t.Fatal(m.hitSide, m.hit)
	}
	requireOK(t, s.Keys("enter"))
	requireOK(t, s.Frame())
	requireOK(t, s.Advance(300*time.Millisecond))
	requireOK(t, s.Resize(1280, 760))
	requireOK(t, s.Frame())
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "search.png")))
	}
	requireOK(t, s.Keys("esc"))
	expectFocus(t, s, "右侧原文")
}

func TestPhase10Types(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "a\nsame\ndel\nb\nlast\n")
	m.assignText(1, "x\nextra\nsame\nb\nlast\r\n")
	waitFor(t, m, func() bool { return m.result != nil })
	r := m.result
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	m.filter(2)
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("差异及上下文"))
	requireOK(t, s.ClickLabel("差异类型…"))
	requireOK(t, s.Advance(300*time.Millisecond))
	requireOK(t, s.ClickLabel("清空"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("新增"))
	requireOK(t, s.ClickLabel("换行"))
	requireOK(t, s.Frame())
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "types.png")))
	}
	requireOK(t, s.ClickLabel("应用筛选"))
	requireOK(t, s.Frame())
	requireOK(t, s.Advance(300*time.Millisecond))
	if m.mode != 2 || m.kindMask != 1<<core.Add|1<<core.End || m.result != r {
		t.Fatal(m.mode, m.kindMask)
	}
	for j := range r.Len() {
		row := r.Row(j)
		_, ok := m.locate(j)
		if ok != (row.Kind != core.Edit && row.Kind != core.Remove) {
			t.Fatal(j, row.Kind, ok)
		}
	}
	for _, n := range []int{0, 2, 0} {
		requireOK(t, s.Keys("f7"))
		requireOK(t, s.Frame())
		if m.current != n || m.kindMask == 0 || m.inlineRow() != -1 {
			t.Fatal(n, m.current, m.kindMask)
		}
	}
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "filtered.png")))
	}
	m.compare()
	waitFor(t, m, func() bool { return m.result != nil })
	if _, ok := m.locate(0); ok || m.kindMask == 0 {
		t.Fatal("重算后未保留筛选")
	}
	m.jump(1)
	if m.current != 1 || m.kindMask != 0 || m.mode != 2 {
		t.Fatal("目录显式定位失败")
	}
}
func TestPhase10InvalidAndEmpty(t *testing.T) {
	m, s := workspace(t)
	m.assignText(1, "abc")
	waitFor(t, m, func() bool { return m.docs[1].doc != nil })
	m.startSearch(false)
	m.query = "["
	m.useRegex = true
	m.find(1)
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	if m.matches != nil || m.findMsg != "正则有误" {
		t.Fatal(m.findMsg)
	}
	requireOK(t, s.Frame())
	m.query = "^"
	m.find(1)
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	if m.findMsg != "未找到" {
		t.Fatal(m.findMsg)
	}
	m.resetFind()
	m.query = "a"
	m.findSide = bothSides
	m.find(-1)
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	if m.hitSide != 1 || m.hit.Line != 1 {
		t.Fatal(m.hitSide, m.hit)
	}
	m.clearSide(-1)
	requireOK(t, s.Frame())
	if m.matches != nil || m.findOpen {
		t.Fatal("清空未清理双侧结果")
	}
}
func TestPhase10StaleSearch(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "aa\nbb")
	m.assignText(1, "cc\nbb")
	waitFor(t, m, func() bool { return m.result != nil })
	for _, how := range []string{"重算", "交换", "替换", "关闭", "停止"} {
		m.startSearch(false)
		m.findSide = bothSides
		m.onlyDiff = true
		m.useRegex = true
		m.query = "[a-z]+"
		m.find(1)
		deliver := comparisonEvent(t, m)
		requireOK(t, s.Frame())
		switch how {
		case "重算":
			m.compare()
		case "交换":
			m.swap()
		case "替换":
			m.assignText(1, "dd")
		case "关闭":
			m.endSearch()
		case "停止":
			requireOK(t, s.ClickLabel("停止查找"))
		}
		deliver()
		if m.hit.Line != 0 || m.matches != nil || m.cancelFind != nil {
			t.Fatal(how, "迟到结果生效")
		}
		waitFor(t, m, func() bool { return m.result != nil })
	}
}
func TestPhase10WrappedHiddenMatch(t *testing.T) {
	m, s := workspace(t)
	prefix := strings.Repeat("abc ", 3600)
	m.assignText(0, "base\n"+prefix+"port 80\n")
	m.assignText(1, "base\n"+prefix+"port 90\n")
	waitFor(t, m, func() bool { return m.result != nil })
	m.toggleWrap()
	m.kindMask = 1 << core.Add
	m.filter(1)
	m.next(1)
	if m.canNavigate() || m.current != -1 || m.order.Len() != 0 {
		t.Fatal("空分类仍能导航")
	}
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	m.startSearch(false)
	m.findSide = bothSides
	m.query = `port \d+`
	m.useRegex = true
	m.onlyDiff = true
	m.find(-1)
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	requireOK(t, s.Frame())
	if m.mode != 0 || m.matches.Len() != 2 || m.hitSide != 1 || m.sub == 0 || !strings.Contains(strings.Join(s.Texts(), ""), "90") {
		t.Fatal(m.mode, m.findMsg, m.hitSide, m.sub)
	}
}

func TestPhase10ScopeChange(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "word\nword")
	m.assignText(1, "word2")
	waitFor(t, m, func() bool { return m.result != nil })
	m.startSearch(false)
	m.findSide = 0
	m.query = "word"
	requireOK(t, s.Frame())
	m.find(1)
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	requireOK(t, s.Frame())
	for _, side := range []string{"双侧", "右侧", "左侧"} {
		requireOK(t, s.ClickLabel("查找侧别"))
		requireOK(t, s.ClickLabel(side))
		requireOK(t, s.Frame())
		if m.hit.Line != 0 || m.matches != nil {
			t.Fatal("旧侧别命中未清除", side, m.findMsg)
		}
		requireOK(t, s.ClickLabel("下一个匹配"))
		waitFor(t, m, func() bool { return m.cancelFind == nil })
		if m.matches.Len() != map[string]int{"双侧": 3, "右侧": 1, "左侧": 2}[side] {
			t.Fatal(side, m.findMsg)
		}
	}
}
func TestPhase10QueuedBoth(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "x x")
	m.assignText(1, "x x x")
	waitFor(t, m, func() bool { return m.result != nil })
	m.startSearch(false)
	m.findSide = bothSides
	m.query = "x"
	m.useRegex = true
	m.find(1)
	deliver := comparisonEvent(t, m)
	for range 3 {
		m.find(1)
	}
	deliver()
	requireOK(t, s.Frame())
	if m.matchNumber != 4 || m.hitSide != 1 || m.hit.Start != 2 {
		t.Fatal(m.findMsg, m.hit)
	}
	requireOK(t, s.ClickLabel("查找结果"))
	requireOK(t, s.Advance(300*time.Millisecond))
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Advance(300*time.Millisecond))
	if !m.findOpen || m.resultList || m.hit.Start != 2 {
		t.Fatal("关闭结果浮层影响当前查找")
	}
	m.assignText(0, "changed")
	if m.matches != nil || m.hit.Line != 0 {
		t.Fatal("替换另一侧后双侧命中仍有效")
	}
}
