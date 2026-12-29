package main

import (
	"context"
	"github.com/vivaui/viva/gfx"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"txt-compare/internal/core"
)

func TestEscapeAfterLeavingSelection(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "a")
	m.assignText(1, "b")
	waitFor(t, m, func() bool { return m.result != nil })
	m.compareWith(func(ctx context.Context, _ [2]*core.Document, _ core.Rules) *core.Result { <-ctx.Done(); return nil })
	m.focus = 0
	expectFocus(t, s, "左侧原文")
	for _, key := range []string{"cmd+a", "tab"} {
		requireOK(t, s.Keys(key))
		requireOK(t, s.Frame())
	}
	if m.pane != -1 || m.selection.from.Line == 0 {
		t.Fatal("需先选中正文并移出焦点")
	}
	requireOK(t, s.Keys("esc"))
	if m.stopped || m.selection.from.Line != 0 {
		t.Fatal("第一次 Esc 应只清除选区")
	}
	requireOK(t, s.Keys("esc"))
	if !m.stopped {
		t.Fatal("第二次 Esc 未停止比较")
	}
}

func TestSwapDuringFind(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "a")
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+f"))
	expectFocus(t, s, "查找原文")
	requireOK(t, s.Type("a"))
	requireOK(t, s.ClickLabel("交换左右"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("下一个匹配"))
	if m.findSide != 1 {
		t.Fatal("交换后查找侧仍为空侧")
	}
	waitFor(t, m, func() bool { return m.hit.Line == 1 })
	m.swap()
	if m.hit.Line != 0 || m.findSide != 0 {
		t.Fatal("未跟随原文或未清除旧定位")
	}
}

func TestFindCountAndDirection(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "Alpha alpha alpha\nALPHA\nSTRASSE Straße")
	m.assignText(1, "a")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	m.next(1)
	result, current := m.result, m.current
	requireOK(t, s.Keys("cmd+f"))
	expectFocus(t, s, "查找原文")
	requireOK(t, s.Type("alpha"))
	check := func(number, total, line, offset int) {
		t.Helper()
		waitFor(t, m, func() bool { return m.cancelFind == nil })
		requireOK(t, s.Frame())
		if m.matches == nil || m.matches.Len() != total || m.matchNumber != number || m.hit.Line != line || m.hit.Start != offset || m.result != result || m.current != current || m.options[0] {
			t.Fatalf("查找状态错误 %q hit=%+v 期望 %d/%d 行%d 偏移%d", m.findMsg, m.hit, number, total, line, offset)
		}
	}
	requireOK(t, s.Keys("shift+enter"))
	check(2, 2, 1, 12)
	requireOK(t, s.Keys("enter"))
	check(1, 2, 1, 6)
	requireOK(t, s.ClickLabel("忽略大小写"))
	check(1, 4, 1, 0)
	expectFocus(t, s, "查找原文")
	requireOK(t, s.Keys("shift+enter"))
	check(4, 4, 2, 0)
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "matches.png")))
	}
	requireOK(t, s.Keys("cmd+a"))
	requireOK(t, s.Type("strasse"))
	if m.hit.Line != 0 || m.matches != nil {
		t.Fatal("新查询未清除旧高亮")
	}
	requireOK(t, s.Keys("enter"))
	check(1, 2, 3, 0)
	requireOK(t, s.Keys("enter"))
	check(2, 2, 3, 8)
	if m.hit.Stop != 15 {
		t.Fatal("折叠后命中超出原文")
	}
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Keys("cmd+f"))
	if m.ignoreCase || m.matches != nil {
		t.Fatal("查找应默认区分大小写")
	}
}

func TestSearchStopAndSupersede(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "first\nsecond")
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	m.startSearch(false)
	m.query = "second"
	m.find(1)
	late := comparisonEvent(t, m)
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("停止查找"))
	late()
	if !m.findOpen || m.hit.Line != 0 || m.matches != nil || m.findMsg != "已停止查找" || m.query != "second" {
		t.Fatal("停止后旧任务恢复了定位或清除了查询")
	}
	m.find(1)
	late = comparisonEvent(t, m)
	expectFocus(t, s, "查找原文")
	requireOK(t, s.Keys("cmd+a"))
	requireOK(t, s.Type("first"))
	requireOK(t, s.Keys("enter"))
	waitFor(t, m, func() bool { return m.hit.Line == 1 })
	late()
	if m.hit.Line != 1 || m.query != "first" || m.matches.Len() != 1 {
		t.Fatal("旧查找覆盖了新查询")
	}
}

func TestSearchCancelWhileQueueFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newModel()
		defer m.shutdown()
		m.docs[0].doc = core.FromText("abc")
		m.startSearch(false)
		m.query = "a"
		for range cap(m.events) {
			m.events <- func() {}
		}
		m.find(1)
		synctest.Wait()
		m.resetFind()
		freed := false
		m.run(5, func() { freed = true })
		synctest.Wait()
		if !freed {
			t.Fatal("取消后仍阻塞查找线程")
		}
	})
}

func TestSearchQueuedNavigation(t *testing.T) {
	m, _ := workspace(t)
	m.assignText(0, "aaa")
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	m.startSearch(false)
	m.query = "a"
	m.find(-1)
	publish := comparisonEvent(t, m)
	m.find(-1)
	m.find(1)
	m.find(1)
	publish()
	if m.matchNumber != 1 || m.hit.Line != 1 || m.hit.Start != 0 {
		t.Fatal("扫描期间连续导航未按顺序循环")
	}
}

func TestSearchLongLineColumns(t *testing.T) {
	const end = 50 << 20
	const cell = 9
	for i := end - 40; i < end; i++ {
		if columnX(62, cell, end*cell, i+1)-columnX(62, cell, end*cell, i) != cell {
			t.Fatal("超长行相邻高亮间距不正确")
		}
	}
}

func TestPreferences(t *testing.T) {
	dir := t.TempDir()
	saveSample(t, filepath.Join(dir, "appearance"), "2")
	m, s := workspace(t)
	m.loadPreferences(dir)
	if m.theme != 2 || m.font != 15 || m.split != .5 || m.white {
		t.Fatal("旧主题或默认值未恢复")
	}
	m.assignText(0, "private body")
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	m.query = "private query"
	m.options[0] = true
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("放大"))
	m.splitKey(gfx.KeyEvent{Key: gfx.KeyLeft})
	command := func(title string) {
		t.Helper()
		for _, menu := range m.commands() {
			for _, item := range menu.Items {
				if item.Title == title {
					item.OnSelect()
					return
				}
			}
		}
		t.Fatalf("找不到菜单 %s", title)
	}
	command("显示空白与行结束符")
	fresh := func() *model {
		n := newModel()
		t.Cleanup(n.shutdown)
		n.loadPreferences(dir)
		return n
	}
	n := fresh()
	if n.theme != 2 || n.font != 16 || n.split != .47 || !n.white || n.options[0] || n.query != "" {
		t.Fatalf("阅读设置未恢复或保存了会话数据 %d %g %v", n.font, n.split, n.white)
	}
	data, err := os.ReadFile(filepath.Join(dir, "reading.json"))
	requireOK(t, err)
	if strings.Contains(string(data), "private") {
		t.Fatal("偏好文件含用户文本")
	}
	command("恢复默认偏好")
	n = fresh()
	if n.font != 15 || n.split != .5 || n.white || n.theme != 0 || m.docs[0].doc == nil || !m.options[0] {
		t.Fatal("恢复默认值不正确或改变了当前比较")
	}
	saveSample(t, filepath.Join(dir, "reading.json"), `{"font":99,"split":0.78,"white":true}`)
	n = fresh()
	if n.font != 15 || n.split != .5 || n.white || n.note == "" {
		t.Fatal("无效设置未拒绝")
	}
	m.prefDir = filepath.Join(dir, "appearance")
	m.setFont(17)
	if m.font != 17 || m.note != "无法保存阅读偏好" {
		t.Fatal("写入失败未提示或影响本次使用")
	}
}
