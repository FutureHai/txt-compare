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

func TestPhase12Glyphs(t *testing.T) {
	for _, tc := range []struct {
		line, q string
		last    int
	}{{"e\u0301x", "\u0301", 0}, {"👩‍💻x", "💻", 1}, {"🇨🇳x", "🇳", 1}, {"👍🏾x", "🏾", 1}} {
		m, s := workspace(t)
		m.assignText(0, tc.line)
		waitFor(t, m, func() bool { return m.docs[0].doc != nil })
		requireOK(t, s.Frame())
		m.startSearch(false)
		m.query = tc.q
		m.find(1)
		waitFor(t, m, func() bool { return m.cancelFind == nil })
		requireOK(t, s.Frame())
		if m.aim[0].col != 0 || m.aim[0].last != tc.last {
			t.Errorf("定位拆开字素 %+v", m.aim[0])
		}
		if tc.line[m.hit.Start:m.hit.Stop] != tc.q {
			t.Fatal("原文匹配范围被改写")
		}
		requireOK(t, s.ClickLabel("查找结果"))
		requireOK(t, s.Advance(260*time.Millisecond))
		if !s.HasText("左侧  第 1 行  第 1 列") || !s.HasText(strings.TrimSuffix(tc.line, "x")) {
			t.Error("结果列或片段错误", s.Texts())
		}
	}
}

func TestPhase12Stale(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	a := saveSample(t, filepath.Join(dir, "a"), "x\nsame\nbefore\n")
	b := saveSample(t, filepath.Join(dir, "b"), "y\nmore\nsame\nbefore\r\n")
	m.accept([]string{a, b})
	waitFor(t, m, func() bool { return m.result != nil })
	m.kindMask = 1 << core.Add
	m.filter(1)
	requireOK(t, s.Frame())
	requireOK(t, os.WriteFile(a, []byte("changed\nsame\nbefore\n"), 0600))
	m.check()
	waitFor(t, m, func() bool { return !m.checking })
	requireOK(t, s.Frame())
	if !strings.Contains(strings.Join(s.Texts(), ""), "筛选 1 / 2 处") || !strings.Contains(strings.Join(s.Texts(), ""), "此前快照") {
		t.Fatal("旧快照与筛选统计必须同时可见")
	}
	old := m.docs[1].doc
	phase8Command(t, m, "重载已变化文件", true)()
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[1].doc != old || m.docs[0].stale || m.kindMask != 1<<core.Add || m.mode != 1 {
		t.Fatal("重载影响另一侧或筛选")
	}
}

func TestPhase12WrappedSearch(t *testing.T) {
	m, s := workspace(t)
	requireOK(t, s.Resize(720, 600))
	m.toggleWrap()
	prefix := strings.Repeat("x", 2000)
	line := prefix + "👩‍💻e\u0301"
	m.assignText(0, line)
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	requireOK(t, s.Frame())
	m.startSearch(false)
	m.query = "💻"
	m.find(1)
	waitFor(t, m, func() bool { return m.cancelFind == nil })
	requireOK(t, s.Frame())
	if p := m.aim[0]; p.col != len(prefix) || p.last != len(prefix)+1 || m.sub == 0 {
		t.Fatal("折行定位错误", p, m.sub)
	}
	m.selectAll(0)
	if m.copyText() != line {
		t.Fatal("定位改变了原文")
	}
}

func TestPhase12ReloadPosition(t *testing.T) {
	m, s := workspace(t)
	var left, right strings.Builder
	for i := 0; i < 150; i++ {
		fmt.Fprintf(&left, "left%d\n%d\n", i, i)
		fmt.Fprintf(&right, "right%d\n%d\n", i, i)
	}
	dir := t.TempDir()
	a := saveSample(t, filepath.Join(dir, "a.txt"), left.String())
	b := saveSample(t, filepath.Join(dir, "b.txt"), right.String())
	m.accept([]string{a, b})
	waitFor(t, m, func() bool { return m.result != nil })
	m.kindMask = 1 << core.Edit
	m.filter(1)
	requireOK(t, s.Resize(720, 600))
	m.top = 150
	requireOK(t, s.Frame())
	pos, compared, loaded, unchanged := m.anchor(), m.comparedAt, m.docs[0].loadedAt, m.docs[1].loadedAt
	requireOK(t, os.WriteFile(a, []byte("updated"+left.String()), 0600))
	m.check()
	waitFor(t, m, func() bool { return !m.checking })
	requireOK(t, s.Frame())
	if p := os.Getenv("TXT_COMPARE_QA"); p != "" {
		requireOK(t, s.Screenshot(filepath.Join(p, "stale.png")))
	}
	m.reloadChanged()
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	if pos.Line != 151 || m.anchor() != pos || !m.comparedAt.After(compared) || !m.docs[0].loadedAt.After(loaded) || m.docs[1].loadedAt != unchanged {
		t.Fatal("重载位置或时间错误", pos, m.anchor())
	}
}
