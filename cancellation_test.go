package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
)

// ViVa 的文件对话框通过 ErrCanceled 表示主动取消，需与平台调用失败区分。
func TestCancelFilePicker(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	m.accept([]string{saveSample(t, filepath.Join(dir, "a"), "a"), saveSample(t, filepath.Join(dir, "b"), "b")})
	waitFor(t, m, func() bool { return m.result != nil })
	m.next(1)
	m.filter(1)
	requireOK(t, s.Frame())
	docs, result, generation := m.docs, m.result, m.generation
	for _, entry := range []string{"通用", "打开文件", "替换左侧", "替换右侧"} {
		t.Run(entry, func(t *testing.T) {
			m.note = "原有提示"
			requireOK(t, s.Driver().QueueOpenFiles(nil, app.ErrCanceled))
			if entry == "通用" {
				requireOK(t, s.Keys("cmd+o"))
			} else {
				requireOK(t, s.ClickLabel(entry))
			}
			requireOK(t, s.Frame())
			if request, ok := s.Driver().LastOpenFilesRequest(); !ok || request.AllowMultiple != (entry == "通用" || entry == "打开文件") {
				t.Fatal("选择器没有按指定入口打开")
			}
			if m.docs != docs || m.result != result || m.generation != generation || m.mode != 1 || m.current != 0 || m.replace != "" {
				t.Fatal("取消后比较会话发生变化")
			}
			if m.note != "原有提示" || s.HasText("无法打开文件选择器") {
				t.Fatal("主动取消被当成打开失败，覆盖了原有提示")
			}
		})
	}
	requireOK(t, s.Driver().QueueOpenFiles(nil, errors.New("unavailable")))
	requireOK(t, s.ClickLabel("替换左侧"))
	if m.note != "无法打开文件选择器" {
		t.Fatal("实际打开失败时缺少错误提示")
	}
}

// 把真实后台回调留到关闭后再派发，覆盖成功和解码失败两种过期结果。
func TestCancelPendingEncoding(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		escape     bool
	}{{"button", "UTF-8", false}, {"escape", "UTF-16 BE", true}} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := workspace(t)
			dir := t.TempDir()
			a := saveSample(t, filepath.Join(dir, "a"), "abc")
			b := saveSample(t, filepath.Join(dir, "b"), "XYZ")
			m.accept([]string{a, b})
			waitFor(t, m, func() bool { return m.result != nil })
			docs, result, generation := m.docs, m.result, m.generation
			m.encoding(0)
			if m.candidate != tc.mode {
				comparisonEvent(t, m)()
				m.candidate = tc.mode
				m.previewEncoding()
			}
			late := comparisonEvent(t, m)
			m.accept([]string{b})
			requireOK(t, s.Frame())
			if n, ok := s.AccessByName("确认编码"); !ok || !n.Disabled {
				t.Fatal("预览等待中仍可确认")
			}
			if tc.escape {
				requireOK(t, s.Keys("esc"))
			} else {
				requireOK(t, s.ClickLabel("取消"))
			}
			requireOK(t, s.Frame())
			if m.encOpen || m.replace != b || len(m.queue) != 0 {
				t.Fatal("取消预览后未继续处理排队的打开请求")
			}
			requireOK(t, s.ClickLabel("取消"))
			requireOK(t, s.Frame())
			if m.replace != "" || m.docs != docs || m.result != result || m.generation != generation {
				t.Fatal("连续取消预览和替换未保留原比较")
			}
			m.encoding(1)
			waitFor(t, m, func() bool { return m.sample != nil })
			current := m.sample
			late()
			if m.sample != current || m.sample.Text != "XYZ" || m.encError != "" || m.encSide != 1 {
				t.Fatal("已取消的预览覆盖了另一侧新预览")
			}
		})
	}
}

func TestCancelSearchBeforeDelivery(t *testing.T) {
	m, s := workspace(t)
	m.assign(0, saveSample(t, filepath.Join(t.TempDir(), "a"), "start\n"+strings.Repeat("line\n", 100)+"end"))
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	m.startSearch(false)
	m.query = "end"
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("enter"))
	late := comparisonEvent(t, m)
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	late()
	if m.findOpen || m.hit.Line != 0 || m.top != 0 || m.findMsg != "" {
		t.Fatal("取消后旧查找回调改变了视口或恢复了命中")
	}
	m.startSearch(false)
	m.query = "start"
	m.find(1)
	waitFor(t, m, func() bool { return m.hit.Line == 1 })
}

// 验证每个可使旧比较失效的操作。新结果就绪后仍可能收到排队的旧预览与全文回调。
func TestCancelComparisonActions(t *testing.T) {
	for _, action := range []string{"replace", "swap", "reload", "encoding", "rules", "external"} {
		t.Run(action, func(t *testing.T) {
			m, _ := workspace(t)
			dir := t.TempDir()
			a := saveSample(t, filepath.Join(dir, "a"), "head\nvalue\ntail")
			b := saveSample(t, filepath.Join(dir, "b"), "head\nVALUE\ntail")
			m.accept([]string{a, b})
			waitFor(t, m, func() bool { return m.docs[0].doc != nil && m.docs[1].doc != nil })
			preview, final := comparisonEvent(t, m), comparisonEvent(t, m)
			preview()
			if !m.previewVisible() {
				t.Fatal("未进入局部预览")
			}
			wantBlocks := 0
			switch action {
			case "replace":
				m.assign(0, b)
			case "swap":
				m.swap()
				wantBlocks = 1
			case "reload":
				saveSample(t, a, "head\nVALUE\ntail")
				m.read(0, "", nil)
			case "encoding":
				m.encoding(0)
				waitFor(t, m, func() bool { return m.sample != nil })
				m.read(0, m.candidate, m.sample)
				wantBlocks = 1
			case "rules":
				m.options[0] = true
				m.compare()
			case "external":
				saveSample(t, a, "updated")
				m.check()
				waitFor(t, m, func() bool { return !m.checking })
				if !m.docs[0].stale || m.cancelCompare != nil {
					t.Fatal("外部变化未取消比较")
				}
				wantBlocks = 1
			}
			final()
			if !m.preview.Empty() || m.result != nil || m.compareError != "" || m.current != -1 {
				t.Fatal("旧回调恢复了已取消的比较")
			}
			if action == "external" {
				m.read(0, "", nil)
			}
			waitFor(t, m, func() bool { return m.result != nil })
			current := m.result
			if action == "swap" && m.docs[0].path != b {
				t.Fatal("交换未生效")
			}
			if action == "encoding" && m.docs[0].mode != "UTF-8" {
				t.Fatal("确认的编码未生效")
			}
			preview()
			if current != m.result || len(current.Blocks) != wantBlocks || !m.preview.Empty() || m.compareError != "" || m.docs[0].stale || m.docs[1].stale {
				t.Fatal("取消后新任务结果错误或被旧预览污染")
			}
		})
	}
}

func TestWelcomePickerCancelAndReopen(t *testing.T) {
	for i, entry := range []string{"选择左侧文件", "选择右侧文件", "打开文件"} {
		t.Run(entry, func(t *testing.T) {
			m, s := workspace(t)
			path := saveSample(t, filepath.Join(t.TempDir(), "sample.txt"), "sample")
			for range 2 {
				requireOK(t, s.Driver().QueueOpenFiles(nil, app.ErrCanceled))
			}
			requireOK(t, s.Driver().QueueOpenFiles([]string{path}, nil))
			// 模拟原生模态窗口尚未关闭时另一个入口重入，不能消费下一次选择。
			m.picking = true
			m.pick(-1)
			m.picking = false
			for range 2 {
				requireOK(t, s.ClickLabel(entry))
				requireOK(t, s.Frame())
				if !m.empty() || m.picking || m.note != "" {
					t.Fatal("取消后应保持空窗并允许重新选择")
				}
			}
			requireOK(t, s.ClickLabel(entry))
			requireOK(t, s.Frame())
			if m.docs[i%2].path != path || m.picking {
				t.Fatal("每次点击应只打开一次，取消后仍可选取文件")
			}
		})
	}
}

// 后台检查必须针对候选自己的快照，原文可能尚未解码或已经过期。
func TestEncodingPreviewFreshness(t *testing.T) {
	for name, body := range map[string]string{"loaded": "abc", "undecoded": "\xff"} {
		t.Run(name, func(t *testing.T) {
			m, s := workspace(t)
			p := saveSample(t, filepath.Join(t.TempDir(), "text"), body)
			m.assign(1, p)
			waitFor(t, m, func() bool { return !m.docs[1].busy })
			old := m.docs[1].doc
			m.encoding(1)
			if old == nil {
				m.candidate = "Windows-1252"
				m.previewEncoding()
			}
			waitFor(t, m, func() bool { return m.sample != nil })
			requireOK(t, s.Frame())
			for _, next := range []string{"xyz", "XYZ"} {
				saveSample(t, p, next)
				m.check()
				waitFor(t, m, func() bool { return !m.checking })
				requireOK(t, s.Frame())
				b, ok := s.AccessByName("确认编码")
				if !ok || !b.Disabled || m.sample != nil || !strings.Contains(m.encError, "重新预览") || m.docs[1].doc != old {
					t.Fatal("检测到变化后仍可确认过期预览，或丢失了旧原文")
				}
				requireOK(t, s.ClickLabel("重新预览"))
				waitFor(t, m, func() bool { return m.sample != nil })
				m.check()
				waitFor(t, m, func() bool { return !m.checking })
				requireOK(t, s.Frame())
				if m.sample == nil || m.sample.Text != next || m.encError != "" {
					t.Fatal("新预览被旧原文状态误伤")
				}
			}
			requireOK(t, s.ClickLabel("确认编码"))
			waitFor(t, m, func() bool { return !m.docs[1].busy })
			if m.docs[1].doc == nil || m.docs[1].doc.Text != "XYZ" || m.docs[1].stale {
				t.Fatal("确认新预览未恢复")
			}
		})
	}
}

func TestEncodingCheckDuringPreview(t *testing.T) {
	for name, retry := range map[string]bool{"pending": false, "newCandidate": true} {
		t.Run(name, func(t *testing.T) {
			m, _ := workspace(t)
			p := saveSample(t, filepath.Join(t.TempDir(), "a"), "abc")
			m.assign(0, p)
			waitFor(t, m, func() bool { return m.docs[0].doc != nil })
			m.encoding(0)
			late := comparisonEvent(t, m)
			saveSample(t, p, "xyz")
			m.check()
			checked := comparisonEvent(t, m)
			if retry {
				m.candidate = "Windows-1252"
				m.previewEncoding()
			}
			checked()
			late()
			if !m.docs[0].stale || m.sample != nil {
				t.Fatal("已过期的预览回调更新了候选")
			}
			if retry {
				comparisonEvent(t, m)()
				if m.sample == nil || m.sample.Text != "xyz" || m.encError != "" {
					t.Fatal("过期检查取消了后来发起的新预览")
				}
			} else if !strings.Contains(m.encError, "重新预览") {
				t.Fatal("没有提示重新预览")
			}
		})
	}
}
