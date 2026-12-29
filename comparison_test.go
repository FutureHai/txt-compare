package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"txt-compare/internal/core"
)

func comparisonEvent(t *testing.T, m *model) func() {
	t.Helper()
	select {
	case fn := <-m.events:
		return fn
	case <-time.After(5 * time.Second):
		t.Fatal("未收到比较事件")
	}
	return nil
}

func TestPreviewBeforeFinal(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	tail := strings.Repeat("余下内容\n", 60)
	m.assign(0, saveSample(t, filepath.Join(dir, "l"), "首行\n中间\n旧值\n结束\n"+tail))
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	requireOK(t, s.Frame())
	m.assign(1, saveSample(t, filepath.Join(dir, "r"), "首行\n新增甲\n新增乙\n中间\n新值\n结束\n"+tail))
	waitFor(t, m, func() bool { return m.docs[1].doc != nil })
	// 将最终回调留在测试线程，观察预览实际绘制的侧别和物理行号。
	preview := comparisonEvent(t, m)
	final := comparisonEvent(t, m)
	preview()
	requireOK(t, s.Frame())
	if m.result != nil || m.status() != "局部预览" || !s.HasText("局部预览") {
		t.Fatal("预览提前显示最终状态")
	}
	for _, want := range []string{"右侧第2行 新增 新增甲", "右侧第3行 新增 新增乙", "左侧第3行 修改 旧值", "右侧第5行 修改 新值"} {
		if _, ok := s.AccessByName(want); !ok {
			t.Errorf("缺少预览标记 %s", want)
		}
	}
	if _, ok := s.AccessByName("左侧第2行 新增 中间"); ok {
		t.Fatal("左侧未修改行被标记")
	}
	m.next(1)
	m.filter(1)
	if m.current != -1 || m.mode != 0 {
		t.Fatal("局部预览不应启用全文导航或筛选")
	}
	m.top = 1
	requireOK(t, s.Frame())
	if m.previewVisible() || m.status() == "局部预览" {
		t.Fatal("视口移动后仍显示旧标记")
	}
	if _, ok := s.AccessByName("右侧第2行 新增 新增甲"); ok {
		t.Fatal("旧视口标记未隐藏")
	}
	final()
	requireOK(t, s.Frame())
	if m.result == nil || !m.preview.Empty() || len(m.result.Blocks) != 2 || m.result.Counts[core.Add] != 2 || m.result.Counts[core.Edit] != 1 {
		t.Fatal("全文结果未接替预览")
	}
}

func TestSupersededComparisonCallbacks(t *testing.T) {
	m, _ := workspace(t)
	dir := t.TempDir()
	m.assign(0, saveSample(t, filepath.Join(dir, "l"), "head\nAbC\ntail"))
	m.assign(1, saveSample(t, filepath.Join(dir, "r"), "head\nABC\ntail"))
	waitFor(t, m, func() bool { return m.docs[0].doc != nil && m.docs[1].doc != nil })
	preview, final := comparisonEvent(t, m), comparisonEvent(t, m)
	preview()
	if !m.previewVisible() {
		t.Fatal("缺少切换前的局部预览")
	}
	m.options[0] = true
	m.compare()
	preview()
	final()
	if !m.preview.Empty() || m.result != nil || m.compareError != "" {
		t.Fatal("旧回调污染新的比较")
	}
	waitFor(t, m, func() bool { return m.result != nil })
	if len(m.result.Blocks) != 0 || m.docs[0].stale || m.docs[1].stale || m.note != "" {
		t.Fatal("取消被误报为文件变化或比较失败")
	}
}

// 事件队列已满时旧比较会阻塞在发布阶段；无须腾出事件槽也必须能让出工作线程。
func TestCancelBlockedComparison(t *testing.T) {
	dir := t.TempDir()
	var slots [2]*slot
	for side, body := range []string{"a\nb\nc", "a\nB\nc"} {
		path := saveSample(t, filepath.Join(dir, sides[side]), body)
		d, err := core.Read(path, "", nil)
		requireOK(t, err)
		slots[side] = &slot{doc: d, path: path}
	}
	synctest.Test(t, func(t *testing.T) {
		m := newModel()
		defer m.shutdown()
		m.docs = slots
		for range cap(m.events) {
			m.events <- func() {}
		}
		m.compare()
		synctest.Wait()
		m.docs[0].busy = true
		m.compare()
		freed := false
		m.run(2, func() { freed = true })
		synctest.Wait()
		if !freed {
			t.Fatal("旧比较仍然阻塞新任务")
		}
	})
}

// 同批双文件可能在两次绘制之间全部就绪，预览应使用空窗已测得的视口。
func TestPreviewFirstFrame(t *testing.T) {
	m, s := workspace(t)
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	dir := t.TempDir()
	m.accept([]string{saveSample(t, filepath.Join(dir, "a"), "h\nx\ny\nt"), saveSample(t, filepath.Join(dir, "b"), "h\nt")})
	waitFor(t, m, func() bool { return m.docs[0].doc != nil && m.docs[1].doc != nil })
	preview, final := comparisonEvent(t, m), comparisonEvent(t, m)
	preview()
	requireOK(t, s.Frame())
	if _, ok := s.AccessByName("左侧第3行 删除 y"); !ok || !m.previewVisible() {
		t.Fatalf("首次绘制未保留可靠预览，预览行数 %d，实际 %d", m.previewRows, m.rows)
	}
	final()
	if m.result == nil || m.result.Counts[core.Remove] != 2 {
		t.Fatal("最终删除统计异常")
	}
}

// 仅替换全文计算步骤，异常处理、异步投递、重试和重新计算都走真实工作流。
func failAlignment(context.Context, [2]*core.Document, core.Rules) *core.Result {
	panic("private-test-data")
}

func TestComparisonFailureRecovery(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	m.accept([]string{saveSample(t, filepath.Join(dir, "a"), "head\nold\ntail"), saveSample(t, filepath.Join(dir, "b"), "head\nnew\ntail")})
	waitFor(t, m, func() bool { return m.result != nil })
	docs := [2]*core.Document{m.docs[0].doc, m.docs[1].doc}
	m.filter(1)
	m.note = "保留原提示"
	m.compareWith(failAlignment)
	waitFor(t, m, func() bool { return m.compareError != "" })
	requireOK(t, s.Frame())
	m.next(1)
	if m.result != nil || !m.preview.Empty() || m.current != -1 || m.docs[0].doc != docs[0] || m.docs[1].doc != docs[1] {
		t.Fatal("失败时未保留原文或仍能导航")
	}
	failure := m.status()
	if !s.HasText(failure) || !strings.Contains(failure, "全文对齐") || strings.Contains(m.status()+m.note, "private-test-data") {
		t.Error("失败提示应指明出错阶段且不包含异常原文")
	}
	requireOK(t, s.ClickLabel("重试"))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	if m.compareError != "" || m.note != "保留原提示" || s.HasText(failure) || s.HasText("全文比较失败，请重试或更换文件") || len(m.result.Blocks) != 1 || m.mode != 1 {
		t.Error("重试未清除失败状态、覆盖原提示或未恢复结果")
	}
	m.next(1)
	if m.current != 0 {
		t.Fatal("重试后导航未恢复")
	}

	m.filter(0)
	m.compareWith(failAlignment)
	comparisonEvent(t, m)()
	if !m.previewVisible() {
		t.Fatal("未进入预览")
	}
	late := comparisonEvent(t, m)
	m.swap()
	waitFor(t, m, func() bool { return m.result != nil })
	late()
	if m.compareError != "" || m.result == nil || m.note != "保留原提示" {
		t.Fatal("旧任务的失败覆盖了新结果")
	}
}
