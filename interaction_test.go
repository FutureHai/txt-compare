package main

import (
	"fmt"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func expectFocus(t *testing.T, s *headless.Session, label string) {
	t.Helper()
	requireOK(t, s.Frame())
	for _, n := range s.Access() {
		if n.Focused && n.Label == label {
			return
		}
	}
	t.Fatalf("焦点没有回到%s", label)
}

func TestKeyboardSelectionAndClipboardFocus(t *testing.T) {
	m, s := workspace(t)
	body := "e\u0301👩🏾‍💻🇨🇳\r\n短\r\n\ttext\n"
	m.assign(0, saveSample(t, filepath.Join(t.TempDir(), "a"), body))
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	m.focus = 0
	expectFocus(t, s, "左侧原文")
	key := func(k string) { t.Helper(); requireOK(t, s.Keys(k)) }
	for j, want := range []string{"e\u0301", "e\u0301👩🏾‍💻", "e\u0301👩🏾‍💻🇨🇳", "e\u0301👩🏾‍💻🇨🇳\r\n"} {
		key("shift+right")
		if m.copyText() != want {
			t.Fatal("字素或换行边界错误", j)
		}
	}
	key("shift+left")
	key("shift+left")
	if m.copyText() != "e\u0301👩🏾‍💻" {
		t.Fatal("反向收缩切断字素")
	}
	key("shift+down")
	key("shift+down")
	if m.copyText() != "e\u0301👩🏾‍💻🇨🇳\r\n短\r\n\t" {
		t.Fatal("跨短行后没有保留显示列")
	}
	key("cmd+a")
	key("cmd+c")
	if s.Driver().Clipboard() != body {
		t.Fatal("全选未包含最后一个行结束符")
	}
	key("cmd+f")
	expectFocus(t, s, "查找原文")
	requireOK(t, s.Type("needle"))
	key("cmd+a")
	key("cmd+c")
	if s.Driver().Clipboard() != "needle" || m.copyText() != body {
		t.Fatal("查找框的编辑键被正文劫持")
	}
	key("esc")
	expectFocus(t, s, "左侧原文")
	key("cmd+c")
	if s.Driver().Clipboard() != body {
		t.Fatal("关闭查找后选区未恢复")
	}
	key("esc")
	key("cmd+shift+end")
	if m.copyText() != body {
		t.Fatal("文末扩选未覆盖全部原文")
	}
}

func TestDragSelectionScrollAndRelease(t *testing.T) {
	m, s := workspace(t)
	m.assign(0, saveSample(t, filepath.Join(t.TempDir(), "a"), strings.Repeat(strings.Repeat("x", 100)+"\n", 180)))
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	r := m.bounds[0]
	x, y := r.X+m.gutter(0), r.Y+m.lh()/2
	requireOK(t, s.Press(x, y))
	requireOK(t, s.Move(r.X+r.Width+5, r.Y+r.Height+5))
	waitFor(t, m, func() bool { return m.top >= 2 && m.x[0] > 0 })
	if m.selection.to.Line <= m.rows || m.x[1] != 0 {
		t.Fatal("拖选没有沿本侧滚动")
	}
	requireOK(t, s.Move(x, y))
	requireOK(t, s.Move(x, r.Y-2))
	waitFor(t, m, func() bool { return m.top == 0 })
	requireOK(t, s.Move(x, r.Y+r.Height+5))
	select {
	case late := <-m.events:
		requireOK(t, s.Release(x, r.Y+r.Height+5))
		late()
	case <-time.After(time.Second):
		t.Fatal("没有收到持续滚动事件")
	}
	if m.top != 0 || m.scrollTimer != nil || m.drag != 0 {
		t.Fatal("释放后滞留的定时器仍在滚动")
	}
}

func TestMenuFocusGuard(t *testing.T) {
	m, s := workspace(t)
	m.assign(0, "testdata/京都漫步.md")
	m.assign(1, "testdata/京都漫步-修订.md")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("显示全部"))
	requireOK(t, s.Keys("f7"))
	if !m.viewOpen || m.current != -1 {
		t.Fatal("菜单期间执行了正文导航")
	}
	requireOK(t, s.Keys("esc"))
	expectFocus(t, s, "显示全部")
	requireOK(t, s.Keys("down"))
	if !m.viewOpen {
		t.Fatal("未从焦点按钮展开菜单")
	}
	requireOK(t, s.Keys("home"))
	requireOK(t, s.Keys("down"))
	requireOK(t, s.Keys("enter"))
	if m.mode != 1 || m.viewOpen {
		t.Fatal("菜单键盘选择失败", m.mode)
	}
	expectFocus(t, s, "仅显示差异")
	if m.shortcut(gfx.KeyEvent{Key: gfx.KeyF7, Modifiers: gfx.ModifierAlt}).Handled {
		t.Fatal("拦截了其他组合键")
	}
}

func TestDenseOverviewAndFold(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	for i := range 2 {
		var b strings.Builder
		for j := range 2048 {
			fmt.Fprintf(&b, "anchor %d\n%d changed %d\n", j, i, j)
		}
		m.assign(i, saveSample(t, filepath.Join(dir, sides[i]), b.String()))
	}
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	m.filter(3)
	requireOK(t, s.Frame())
	r := m.bounds[1]
	requireOK(t, s.Click(r.X+r.Width-6, r.Y+r.Height/2))
	if len(m.result.Blocks) != 2048 || m.current != 1023 || m.mode != 2 {
		t.Fatal("密集标记同距未优先较早块", len(m.result.Blocks), m.current)
	}
	requireOK(t, s.Keys("f7"))
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "density.png")))
	}
	if m.current != 1024 {
		t.Fatal("密集标记跳过相邻块")
	}
	m.filter(1)
	m.top = 0
	requireOK(t, s.Frame())
	requireOK(t, s.Click(r.X+100, r.Y+m.lh()/2))
	if m.mode != 0 || m.top != 0 || m.current != 1024 {
		t.Fatal("展开折叠行改变了差异序号或锚点")
	}
}

func TestEncodingRetryAndAccessibleStatus(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	path := saveSample(t, filepath.Join(dir, "a"), "A\x01�\tB\r\n")
	m.assign(0, path)
	m.assign(1, saveSample(t, filepath.Join(dir, "b"), "B"))
	waitFor(t, m, func() bool { return m.result != nil })
	original := m.docs[0].doc
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Frame())
	found := false
	for _, n := range s.Access() {
		if n.Role == gfx.RoleStatus && n.Live == gfx.LivePolite && strings.Contains(n.Label, "第 1 处差异") && strings.Contains(n.Label, "左侧第 1 行") {
			found = true
		}
	}
	if !found {
		t.Fatal("当前块未提供带侧别和行号的辅助状态")
	}
	requireOK(t, s.ClickLabel("左侧编码 · UTF-8"))
	waitFor(t, m, func() bool { return m.sample != nil })
	requireOK(t, s.Frame())
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Advance(450*time.Millisecond))
		requireOK(t, s.Screenshot(filepath.Join(dir, "encoding.png")))
	}
	if !strings.Contains(sample(m.sample), "⟦U+0001⟧") || !s.HasText("全文 U+FFFD 1 · 控制字符 1") {
		t.Fatal("缺少异常字符预览和全文计数")
	}
	if _, ok := s.AccessByName("左侧编码预览"); !ok {
		t.Fatal("辅助树缺少编码对话框标题")
	}
	requireOK(t, s.Keys("esc"))
	expectFocus(t, s, "左侧编码 · UTF-8")
	if m.sample != nil || m.encOpen {
		t.Fatal("关闭后保留了过期预览")
	}
	requireOK(t, s.ClickLabel("左侧编码 · UTF-8"))
	m.candidate = "UTF-16 BE"
	m.previewEncoding()
	waitFor(t, m, func() bool { return m.sample != nil || m.encError != "" })
	if m.encError == "" {
		t.Fatal("奇数字节应解码失败")
	}
	requireOK(t, s.Frame())
	if n, ok := s.AccessByName("确认编码"); !ok || !n.Disabled {
		t.Fatal("失败的预览仍可确认")
	}
	saveSample(t, path, "\x00A\x00B")
	requireOK(t, s.ClickLabel("重新预览"))
	waitFor(t, m, func() bool { return m.sample != nil })
	requireOK(t, s.Frame())
	saveSample(t, path, "\x00C\x00D")
	requireOK(t, s.ClickLabel("确认编码"))
	waitFor(t, m, func() bool { return !m.docs[0].busy })
	if m.docs[0].doc != original || m.docs[0].mode != "" {
		t.Fatal("失败的确认替换了原快照或原编码")
	}
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("左侧重新预览"))
	waitFor(t, m, func() bool { return m.sample != nil })
	if m.candidate != "UTF-16 BE" || m.sample.Text != "CD" || m.docs[0].doc != original {
		t.Fatal("重试未保留候选或未经确认替换了原文")
	}
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("确认编码"))
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[0].doc.Text != "CD" || m.docs[0].stale || m.docs[0].retryEncoding != "" {
		t.Fatal("重新确认后未恢复")
	}
}

func TestAsyncFocusAndSearchSide(t *testing.T) {
	m, s := workspace(t)
	m.focus = 1
	expectFocus(t, s, "选择右侧文件")
	m.assign(1, "testdata/京都漫步.md")
	waitFor(t, m, func() bool { return !m.docs[1].busy })
	expectFocus(t, s, "右侧原文")
	m.focus = 0
	expectFocus(t, s, "选择左侧文件")
	m.assign(0, "testdata/京都漫步-修订.md")
	m.focus = 1
	requireOK(t, s.Frame())
	waitFor(t, m, func() bool { return m.result != nil })
	expectFocus(t, s, "右侧原文")
	requireOK(t, s.Keys("cmd+f"))
	if m.findSide != 1 {
		t.Fatal("查找未跟随焦点")
	}
	requireOK(t, s.ClickLabel("查找侧别"))
	requireOK(t, s.Keys("esc"))
	if !m.findOpen {
		t.Fatal("关闭侧别菜单时误关查找")
	}
	requireOK(t, s.Keys("esc"))
	expectFocus(t, s, "右侧原文")
}

// 在 macOS 的离屏驱动里也运行窗口内菜单，覆盖其他平台使用的键盘路径。
func TestWindowMenuKeys(t *testing.T) {
	m := newModel()
	defer m.shutdown()
	cfg := desktop.Configure(ui.NewPage(ui.PageConfig{View: m.menubar, Theme: &m.palette}), app.Config{Title: "Menu", Width: 800, Height: 400, OnShortcut: m.shortcut, OnKey: m.shortcut})
	s, err := headless.Open(cfg, nil, headless.Options{Scale: 1})
	requireOK(t, err)
	defer s.Close()
	requireOK(t, s.ClickLabel("文件"))
	requireOK(t, s.Keys("right"))
	if !m.menus[1] || m.menus[0] {
		t.Fatal("打开菜单后不能向右切换", m.menus)
	}
	requireOK(t, s.Keys("esc"))
	expectFocus(t, s, "编辑")
	requireOK(t, s.Keys("left"))
	expectFocus(t, s, "文件")
	requireOK(t, s.Keys("left"))
	expectFocus(t, s, "帮助")
	requireOK(t, s.Keys("down"))
	requireOK(t, s.Keys("home"))
	requireOK(t, s.Keys("enter"))
	if m.infoTitle != "键盘快捷键" {
		t.Fatal("菜单键盘命令未触发")
	}
}

func TestFoldedSelectionAndLongLine(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	line := strings.Repeat("a", 4096) + "👩🏾‍💻"
	m.assign(0, saveSample(t, filepath.Join(dir, "a"), "first\n"+line+"\r\nthird\nlast"))
	m.assign(1, saveSample(t, filepath.Join(dir, "b"), "first\nother\r\nthird\nNEW"))
	waitFor(t, m, func() bool { return m.result != nil })
	m.filter(1)
	m.focus = 0
	expectFocus(t, s, "左侧原文")
	requireOK(t, s.Keys("shift+end"))
	if m.mode != 1 || m.copyText() != line || m.x[0] == 0 {
		t.Fatal("扩选未从可见行开始或未移到长行尾")
	}
	requireOK(t, s.Keys("shift+left"))
	if len(m.copyText()) != 4096 {
		t.Fatal("长行逆向扩选拆分字素")
	}
	requireOK(t, s.Keys("shift+down"))
	if m.mode != 0 || m.copyText() != line+"\r\nthird" {
		t.Fatal("跨折叠行未展开或丢失换行")
	}
	m.filter(1)
	if m.copyText() != "" {
		t.Fatal("折叠后还能复制隐藏选区")
	}
	requireOK(t, s.Frame())
	if _, ok := s.AccessByName("左侧已隐藏 1 行 · 展开全文"); !ok {
		t.Fatal("缺少折叠提示")
	}
	requireOK(t, s.Keys("enter"))
	if m.mode != 0 || m.top != 0 {
		t.Fatal("键盘展开未保留锚点")
	}
}

func TestSampleClusterLimit(t *testing.T) {
	m, _ := workspace(t)
	prefix := strings.Repeat("a", 519)
	m.assign(0, saveSample(t, filepath.Join(t.TempDir(), "a"), prefix+"e\u0301more"))
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	if sample(m.docs[0].doc) != prefix+"…" {
		t.Fatal("预览截断了组合字素")
	}
}
