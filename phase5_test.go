package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"txt-compare/internal/core"
)

func TestPasteAndReplace(t *testing.T) {
	m, s := workspace(t)
	requireOK(t, s.Resize(720, 600))
	a, b := "\ufeff原文\r\n旧值👩🏾‍💻\t\r结尾\n", "\ufeff原文\r\n新值👩🏾‍💻\t\r结尾\n"
	s.Driver().SetClipboard(a)
	requireOK(t, s.ClickLabel("粘贴到左侧"))
	s.Driver().SetClipboard(b)
	requireOK(t, s.Keys("cmd+v"))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	if m.docs[0].doc.Text != a || m.docs[1].doc.Text != b || m.docs[0].doc.BOM || m.docs[0].doc.Count() != 3 || m.result.Counts[core.Edit] != 1 || m.docs[0].path != "" || m.docs[1].path != "" {
		t.Fatal("粘贴内容或对齐不正确")
	}
	if _, ok := s.AccessByName("左侧重载"); ok {
		t.Fatal("剪贴板不应提供文件重载")
	}
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "paste.png")))
	}
	m.check()
	waitFor(t, m, func() bool { return !m.checking })
	m.focus = 1
	expectFocus(t, s, "右侧原文")
	requireOK(t, s.Keys("cmd+a"))
	requireOK(t, s.Keys("cmd+c"))
	if s.Driver().Clipboard() != b || m.docs[0].stale || m.docs[1].stale {
		t.Fatal("粘贴原文复制或新鲜度检查异常")
	}
	previous := m.result
	s.Driver().SetClipboard("needle")
	requireOK(t, s.Keys("cmd+f"))
	expectFocus(t, s, "查找原文")
	requireOK(t, s.Keys("cmd+v"))
	if m.query != "needle" || m.replacing() {
		t.Fatal("查找框的粘贴被拦截")
	}
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+v"))
	requireOK(t, s.Frame())
	if m.pendingText != "needle" || !s.HasText("剪贴板文本") {
		t.Fatal("双侧已占用时未询问替换位置")
	}
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	if m.replacing() || m.result != previous {
		t.Fatal("取消粘贴替换改变了会话")
	}
	s.Driver().SetClipboard(a)
	requireOK(t, s.Keys("ctrl+v"))
	requireOK(t, s.Frame())
	s.Driver().SetClipboard("later")
	requireOK(t, s.ClickLabel("替换右侧"))
	waitFor(t, m, func() bool { return m.result != nil && m.result != previous })
	if len(m.result.Blocks) != 0 || m.docs[1].doc.Text != a || m.replacing() {
		t.Fatal("确认替换时重新读取了剪贴板")
	}
}

func TestInvalidPastePreservesSession(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "a")
	m.assignText(1, "b")
	waitFor(t, m, func() bool { return m.result != nil })
	prev, docs := m.result, m.docs
	for _, v := range []string{"", "\x00", "\xff", strings.Repeat("a", core.Limit+1)} {
		s.Driver().SetClipboard(v)
		m.note = ""
		requireOK(t, s.Keys("cmd+v"))
		if m.replacing() || m.result != prev || m.docs != docs || m.note == "" {
			t.Fatal("无效粘贴未保留会话或缺少提示")
		}
	}
}

func TestMixedSourcesAndClear(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	p := saveSample(t, filepath.Join(dir, "a"), "file")
	s.Driver().SetClipboard("clipboard")
	requireOK(t, s.ClickLabel("粘贴到右侧"))
	m.accept([]string{p})
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[0].path != p || m.docs[1].doc.Text != "clipboard" {
		t.Fatal("单文件未填入空侧")
	}
	m.swap()
	waitFor(t, m, func() bool { return m.result != nil })
	left := m.docs[0].doc
	saveSample(t, p, "clipboard")
	requireOK(t, s.Keys("cmd+r"))
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[0].doc != left || len(m.result.Blocks) != 0 {
		t.Fatal("混合重载应保留剪贴板，只刷新文件")
	}
	m.startSearch(false)
	m.query = "clipboard"
	m.findSide = 1
	m.find(1)
	late := comparisonEvent(t, m)
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("清空右侧"))
	late()
	requireOK(t, s.Frame())
	if !m.docs[1].empty() || m.docs[0].doc != left || m.findSide != 0 || m.hit.Line != 0 || m.result != nil || m.mode != 0 {
		t.Fatal("单侧清空后状态错误")
	}
	s.Driver().SetClipboard("new")
	requireOK(t, s.ClickLabel("粘贴到右侧"))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("清空左侧"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("清空右侧"))
	requireOK(t, s.Frame())
	if !m.empty() || m.findOpen || m.query != "" || m.result != nil || m.current != -1 || !s.HasText("比较两份文本") {
		t.Fatal("清空后未回到首页")
	}
	data, err := os.ReadFile(p)
	requireOK(t, err)
	if string(data) != "clipboard" || s.Driver().Clipboard() != "new" {
		t.Fatal("清空操作改写了文件或系统剪贴板")
	}
}

func TestReloadBothAndLateRead(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	a := saveSample(t, filepath.Join(dir, "a"), "one")
	b := saveSample(t, filepath.Join(dir, "b"), "two")
	m.accept([]string{a, b})
	waitFor(t, m, func() bool { return m.result != nil })
	m.read(0, "Windows-1252", nil)
	waitFor(t, m, func() bool { return m.result != nil })
	m.filter(2)
	before := m.docs[1].doc
	saveSample(t, a, "\xe9")
	requireOK(t, os.Rename(b, b+".old"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("重载两侧"))
	if !m.docs[0].busy || !m.docs[1].busy || m.result != nil {
		t.Fatal("两侧没有同时开始重载")
	}
	waitFor(t, m, func() bool { return !m.docs[0].busy && !m.docs[1].busy })
	if m.docs[0].doc.Text != "é" || m.docs[1].doc != before || !m.docs[1].stale || m.docs[1].msg == "" || m.result != nil {
		t.Fatal("单侧失败时未保留快照或错误比较了新旧版本")
	}
	saveSample(t, b, "é")
	requireOK(t, s.Keys("ctrl+r"))
	waitFor(t, m, func() bool { return m.result != nil })
	if !m.result.Meta || len(m.result.Blocks) != 0 || m.mode != 2 {
		t.Fatal("重载未恢复各自编码或筛选模式")
	}
	m.reloadBoth()
	first, second := comparisonEvent(t, m), comparisonEvent(t, m)
	m.clearSide(-1)
	first()
	second()
	if !m.empty() || m.result != nil || m.cancelCompare != nil {
		t.Fatal("过期重载恢复了已清空的内容")
	}
}

func TestManualStopAndRestart(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "head\nold\ntail")
	m.assignText(1, "head\nnew\ntail")
	waitFor(t, m, func() bool { return m.docs[0].doc != nil && m.docs[1].doc != nil })
	preview, final := comparisonEvent(t, m), comparisonEvent(t, m)
	preview()
	requireOK(t, s.Frame())
	if !m.previewVisible() {
		t.Fatal("缺少预览")
	}
	requireOK(t, s.ClickLabel("停止比较"))
	final()
	requireOK(t, s.Frame())
	if !m.stopped || !s.HasText("已停止比较") || m.cancelCompare != nil || m.result != nil || !m.preview.Empty() || m.docs[0].doc == nil || m.docs[1].doc == nil {
		t.Fatal("手动停止没有保留原文或被旧结果覆盖")
	}
	requireOK(t, s.ClickLabel("重新比较"))
	waitFor(t, m, func() bool { return m.result != nil })
	if len(m.result.Blocks) != 1 || m.stopped || m.cancelCompare != nil {
		t.Fatal("未能重新比较")
	}
	// 在对齐阶段等待真实的取消信号，避免短文本在两次按键之间完成。
	started, canceled := make(chan struct{}), make(chan struct{})
	m.compareWith(func(ctx context.Context, _ [2]*core.Document, _ core.Rules) *core.Result {
		close(started)
		<-ctx.Done()
		close(canceled)
		return nil
	})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("比较未启动")
	}
	m.startSearch(false)
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("esc"))
	if m.findOpen || m.stopped {
		t.Fatal("关闭查找时误停比较")
	}
	requireOK(t, s.Keys("esc"))
	if !m.stopped {
		t.Fatalf("Esc 未停止比较 cancel=%v overlay=%v line=%d pane=%d focus=%d", m.cancelCompare != nil, m.overlay(), m.selection.from.Line, m.pane, m.focus)
	}
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("未取消工作线程")
	}
	m.clearSide(-1)
	m.drain()
	if !m.empty() || m.stopped || m.result != nil {
		t.Fatal("清空后仍有旧状态")
	}
}

func TestPasteQueueAndClearAll(t *testing.T) {
	m, s := workspace(t)
	for _, text := range []string{"A", "B"} {
		s.Driver().SetClipboard(text)
		requireOK(t, s.Keys("cmd+v"))
	}
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[0].doc.Text != "A" || m.docs[1].doc.Text != "B" {
		t.Fatal("连续粘贴未按左右顺序提交")
	}
	s.Driver().SetClipboard("C")
	requireOK(t, s.Keys("cmd+v"))
	p := saveSample(t, filepath.Join(t.TempDir(), "a"), "from file")
	m.accept([]string{p})
	requireOK(t, s.Frame())
	if len(m.queue) != 1 || m.pendingText != "C" {
		t.Fatal("粘贴确认被外部打开请求覆盖")
	}
	requireOK(t, s.ClickLabel("取消"))
	requireOK(t, s.Frame())
	if m.pendingText != "" || m.replace != p {
		t.Fatal("取消粘贴后未继续处理队列")
	}
	requireOK(t, s.ClickLabel("取消"))
	requireOK(t, s.Frame())
	m.compare()
	preview, final := comparisonEvent(t, m), comparisonEvent(t, m)
	for _, menu := range m.commands() {
		for _, item := range menu.Items {
			if item.Title == "清空全部" {
				item.OnSelect()
			}
		}
	}
	preview()
	final()
	requireOK(t, s.Frame())
	if !m.empty() || !m.preview.Empty() || m.result != nil || m.cancelCompare != nil || m.replacing() {
		t.Fatal("清空全部后迟到的比较恢复了原会话")
	}
}
