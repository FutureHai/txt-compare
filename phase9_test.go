package main

import (
	"github.com/vivaui/viva/gfx"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"txt-compare/internal/core"
)

func TestPhase9FindCopySupersedesSummary(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "old")
	m.assignText(1, "new")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+f"))
	requireOK(t, s.Frame())
	requireOK(t, s.Type("new-query"))
	requireOK(t, s.Keys("cmd+a"))
	s.Driver().SetClipboard("before")
	m.copyDifference(-1, copySummary)
	deliver := comparisonEvent(t, m)
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+c"))
	requireOK(t, s.Frame())
	if s.Driver().Clipboard() != "new-query" {
		t.Fatal("初始状态错误")
	}
	deliver()
	waitFor(t, m, func() bool { return m.cancelCopy == nil && !m.writingCopy })
	if s.Driver().Clipboard() != "new-query" {
		t.Error("迟到的摘要覆盖了新复制的查找词")
	}
}
func TestPhase9FoldedPrefix(t *testing.T) {
	m, s := workspace(t)
	m.options[0] = true
	m.assignText(0, strings.Repeat("A", 6000)+"x")
	m.assignText(1, strings.Repeat("a", 6000)+"yz")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Frame())
	requireOK(t, s.Frame())
	if m.x[0] < 1000 || len(m.changeCursor.spans[0]) != 1 || m.changeCursor.spans[0][0].Start != 6000 {
		t.Error("定位到了应被忽略的前缀")
	}
}
func TestPhase9NoStaleInline(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "old\nsame\nend\n")
	m.assignText(1, "new\nsame\nextra\nend\n")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	r := m.bounds[0]
	requireOK(t, s.Click(r.X+m.gutter(0)+3, r.Y+6))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Frame())
	if m.current != 1 {
		t.Fatal("初始状态错误", m.current)
	}
	requireOK(t, s.Keys("f8"))
	requireOK(t, s.Frame())
	if m.current != 1 {
		t.Error("返回旧的修改行", m.current)
	}
}
func TestPhase9FontAnchor(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, strings.Repeat("z", 5000)+"x")
	m.assignText(1, strings.Repeat("z", 5000)+"y")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Frame())
	requireOK(t, s.Frame())
	check := func() bool {
		x := float32(5000)*m.cell - m.x[0]
		w := m.bounds[0].Width - m.gutter(0) - rightInset
		return x >= 0 && x < w
	}
	if !check() {
		t.Fatal("初始状态错误")
	}
	m.setFont(20)
	requireOK(t, s.Frame())
	requireOK(t, s.Frame())
	if !check() {
		t.Error("字号变化后丢失定位")
	}
}
func TestPhase9CloseSearchAnchor(t *testing.T) {
	m, s := workspace(t)
	m.assignText(1, numberedRows())
	waitFor(t, m, func() bool { return m.docs[1].doc != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+f"))
	requireOK(t, s.Frame())
	requireOK(t, s.Type("line-100"))
	requireOK(t, s.Keys("enter"))
	waitFor(t, m, func() bool { return m.hit.Line == 100 })
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	s.Driver().SetClipboard(strings.Repeat("extra\n", 80) + numberedRows())
	requireOK(t, s.ClickLabel("粘贴到左侧"))
	requireOK(t, s.Frame())
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	idx, ok := m.locate(m.full(position{1, 100}))
	if !ok || idx < m.top || idx >= m.top+m.rows {
		t.Error("关闭查找并补齐另一侧后目标不可见")
	}
}

func TestPhase9FoldExpansion(t *testing.T) {
	a, b := strings.Repeat("Straße", 800), strings.Repeat("STRASSE", 800)
	changes := navigationSpans([2]string{a + "x" + a, b + "yz" + b}, [2]core.Index{}, core.Rules{true})
	for i, prefix := range []string{a, b} {
		if len(changes[i]) != 1 || changes[i][0] != (core.Span{Start: len(prefix), Stop: len(prefix) + i + 1}) {
			t.Fatal("折叠扩展定位错误", changes)
		}
	}
}
func TestPhase9WrapReading(t *testing.T) {
	m, s := workspace(t)
	text := strings.Repeat("ab中文👩🏽‍💻e\u0301\t🇨🇳", 14)
	m.assignText(0, text+"\r\n后续原文")
	m.assignText(1, "精简版\n后续原文")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(920, 680))
	requireOK(t, s.Frame())
	if m.wrap || m.maxX[0] <= 0 {
		t.Fatal("应默认单行")
	}
	r := m.result
	phase8Command(t, m, "自动换行", true)()
	requireOK(t, s.Frame())
	if !m.geo.wrap || m.maxX != [2]float32{} || m.result != r {
		t.Fatal("切换换行改变了比较或保留了横向滚动条")
	}
	f := m.flow(0)
	if f.height < 3 || f.height != f.side[0].parts || f.side[1].parts != 1 || m.screenAt(f.height) != (screenPos{1, 0}) {
		t.Fatal(f)
	}
	var joined strings.Builder
	for j := 0; j < f.height; j++ {
		a, b := f.side[0].segment(text, nil, j)
		if a.Byte >= b.Byte || b.Column-a.Column > int(m.geo.width[0]/m.cell) || clusterBoundary(text, nil, a.Byte, false) != a.Byte {
			t.Fatal("字素分界错误", a, b)
		}
		joined.WriteString(text[a.Byte:b.Byte])
	}
	if joined.String() != text {
		t.Fatal("换行后原文缺失或重复")
	}
	if out := os.Getenv("TXT_COMPARE_QA"); out != "" {
		requireOK(t, s.Screenshot(filepath.Join(out, "wrap.png")))
	}
	fresh := newModel()
	t.Cleanup(fresh.shutdown)
	fresh.loadPreferences(m.prefDir)
	if !fresh.wrap {
		t.Fatal("未恢复换行偏好")
	}
	m.restorePreferences()
	requireOK(t, s.Frame())
	fresh.loadPreferences(m.prefDir)
	if fresh.wrap || m.wrap || m.maxX[0] <= 0 {
		t.Fatal("恢复默认值失败")
	}
}
func TestPhase9WrapSelection(t *testing.T) {
	m, s := workspace(t)
	text := strings.Repeat("abc0123456789", 20)
	m.assignText(0, text+"\r\nend")
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("显示全部"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("自动换行"))
	requireOK(t, s.Frame())
	f := m.flow(0).side[0]
	if f.parts < 3 {
		t.Fatal("单侧未启用换行")
	}
	x, y := m.bounds[0].X+m.gutter(0)+2*m.cell, m.bounds[0].Y+5
	requireOK(t, s.Press(x, y))
	requireOK(t, s.Move(x, y+2*m.lh()))
	requireOK(t, s.Release(x, y+2*m.lh()))
	requireOK(t, s.Keys("cmd+c"))
	if s.Driver().Clipboard() != text[2:2*f.stride+2] {
		t.Fatal("跨显示行复制发生变化", m.selection)
	}
	requireOK(t, s.Press(x, y))
	requireOK(t, s.Move(x, y+float32(f.parts)*m.lh()))
	requireOK(t, s.Release(x, y+float32(f.parts)*m.lh()))
	if m.copyText() != text[2:]+"\r\nen" {
		t.Fatal("未保留真实行尾", m.selection)
	}
	m.openTextMenu(0, x, y+2*m.lh())
	if !m.popup.open || m.popup.row != 0 {
		t.Fatal("续行菜单位置错误")
	}
}
func TestPhase9WrapNavigation(t *testing.T) {
	m, s := workspace(t)
	prefix := strings.Repeat("abcd", 2500)
	middle := strings.Repeat("z", 5000)
	m.assignText(0, "header\n"+prefix+"X"+middle+"a\nend")
	m.assignText(1, "header\n"+prefix+"Y"+middle+"b\nend")
	waitFor(t, m, func() bool { return m.result != nil })
	m.toggleWrap()
	m.split = .36
	requireOK(t, s.Resize(1040, 650))
	requireOK(t, s.Frame())
	check := func(col int) {
		t.Helper()
		requireOK(t, s.Frame())
		f := m.flow(1)
		for i := range 2 {
			y := m.screenOffset(screenPos{1, f.side[i].partAt(col)})
			if y < 0 || y >= m.rows {
				t.Fatalf("侧 %d 目标不可见 %d %+v %+v", i, y, m.origin(), f)
			}
		}
	}
	requireOK(t, s.Keys("f7"))
	check(len(prefix))
	requireOK(t, s.Keys("f8"))
	check(len(prefix) + 1 + len(middle))
	m.setFont(20)
	check(len(prefix) + 1 + len(middle))
	requireOK(t, s.Resize(890, 600))
	check(len(prefix) + 1 + len(middle))
	m.splitKey(gfx.KeyEvent{Key: gfx.KeyHome})
	check(len(prefix) + 1 + len(middle))
	requireOK(t, s.Keys("shift+f8"))
	check(len(prefix))
	m.toggleWrap()
	requireOK(t, s.Frame())
	for i := range 2 {
		x := float32(len(prefix))*m.cell - m.x[i]
		if x < 0 || x >= m.geo.width[i] {
			t.Fatal("恢复单行后变化不可见", x)
		}
	}
}
func TestPhase9WrapFindAndScroll(t *testing.T) {
	m, s := workspace(t)
	text := strings.Repeat("a", 10000) + "needle" + strings.Repeat("b", 5000)
	m.assignText(0, text)
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	m.toggleWrap()
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+f"))
	requireOK(t, s.Frame())
	requireOK(t, s.Type("needle"))
	requireOK(t, s.Keys("enter"))
	waitFor(t, m, func() bool { return m.hit.Line == 1 })
	requireOK(t, s.Frame())
	for _, font := range []int{15, 20, 10} {
		m.setFont(font)
		requireOK(t, s.Frame())
		y := m.screenOffset(screenPos{0, m.flow(0).side[0].partAt(10000)})
		if y < 0 || y >= m.rows {
			t.Fatal("缩放丢失查询", font, y)
		}
	}
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	track, thumb := m.verticalBar(0)
	x := track.X + track.Width/2
	requireOK(t, s.Press(x, thumb.Y+4))
	requireOK(t, s.Move(x, track.Y+track.Height))
	requireOK(t, s.Release(x, track.Y+track.Height))
	if m.sub == 0 || m.screenAt(m.rows).row != 1 {
		t.Fatal("拖动未到底", m.origin())
	}
	requireOK(t, s.Keys("up"))
	if m.origin() == m.bottom() {
		t.Fatal("无法逐显示行滚动")
	}
	m.seek(0)
	m.setFont(15)
	requireOK(t, s.Frame())
	if m.sub != 0 {
		t.Fatal("滚离目标后发生回跳")
	}
}

func TestPhase9WrapFullMatch(t *testing.T) {
	m, s := workspace(t)
	m.toggleWrap()
	m.assignText(0, strings.Repeat("x\n", 99999)+strings.Repeat("v", 127)+"\n")
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	requireOK(t, s.Frame())
	stride := m.flow(99999).side[0].stride
	line := strings.Repeat("v", stride*2-2) + "END\n"
	m.assignText(0, strings.Repeat("x\n", 99500)+strings.Repeat(strings.Repeat("v", 127)+"\n", 500)+line)
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	requireOK(t, s.Frame())
	m.startSearch(false)
	m.query = "END"
	requireOK(t, s.Frame())
	m.find(1)
	waitFor(t, m, func() bool { return m.hit.Line == 100001 })
	requireOK(t, s.Frame())
	m.endSearch()
	for j := range 4 {
		m.white = j%2 == 0
		requireOK(t, s.Frame())
		if !strings.Contains(strings.Join(s.Texts(), ""), "END") {
			t.Fatal("跨续行命中末尾不完整", j, m.origin())
		}
	}
}
func TestPhase9WrapKeyboardAndFilter(t *testing.T) {
	m, s := workspace(t)
	text := strings.Repeat("xy", 1000)
	m.assignText(0, "start\n"+text+"a\nend\n")
	m.assignText(1, "start\n"+text+"b\nend\n")
	waitFor(t, m, func() bool { return m.result != nil })
	m.toggleWrap()
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	r := m.bounds[0]
	requireOK(t, s.Click(r.X+m.gutter(0)+2*m.cell, r.Y+m.lh()+4))
	requireOK(t, s.Keys("shift+down"))
	requireOK(t, s.Frame())
	if m.copyText() != text[2:2+m.flow(1).side[0].stride] {
		t.Fatal("键盘向下未按续行选择", m.selection)
	}
	m.filter(3)
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Frame())
	if m.mode != 2 || m.current != 0 || m.sub == 0 || !strings.Contains(strings.Join(s.Texts(), ""), "xya") {
		t.Fatal("从隐藏行导航到修改失败")
	}
	m.startSearch(true)
	m.query = "3"
	m.find(1)
	requireOK(t, s.Frame())
	if !m.visibleRow(2) || !strings.Contains(strings.Join(s.Texts(), ""), "end") {
		t.Fatal("定位行号未到达原文")
	}
}

func TestPhase9WrapDuringComparison(t *testing.T) {
	m, s := workspace(t)
	text := strings.Repeat("x", 8000) + "目标" + strings.Repeat("y", 8000)
	m.assignText(0, "left\n"+text)
	m.assignText(1, "right\n"+text)
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	finish := holdAlignment(t, m)
	m.toggleWrap()
	requireOK(t, s.Frame())
	m.startSearch(false)
	m.query = "目标"
	m.find(1)
	waitFor(t, m, func() bool { return m.hit.Line == 2 })
	requireOK(t, s.Frame())
	m.endSearch()
	m.moveScreen(50)
	scrolled := m.origin()
	finish()
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	if m.origin() != scrolled {
		t.Fatal("对齐结束后回到了滚离的命中", m.origin(), scrolled)
	}
	holdAlignment(t, m)
	m.toggleWrap()
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	if !m.stopped || m.result != nil || m.cancelCompare != nil {
		t.Fatal("换行切换后没有停止比较")
	}
}
func TestPhase9WrapEndings(t *testing.T) {
	m, s := workspace(t)
	text := strings.Repeat("中\t", 6000)
	m.assignText(0, text+"\r\n")
	m.assignText(1, text+"\n")
	waitFor(t, m, func() bool { return m.result != nil })
	m.toggleWrap()
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("f7"))
	requireOK(t, s.Frame())
	shown := strings.Join(s.Texts(), " ")
	if !strings.Contains(shown, "CRLF") || !strings.Contains(shown, " LF") || m.sub == 0 {
		t.Fatal("换行符差异未定位至末段")
	}
	requireOK(t, s.Keys("f8"))
	if m.inlineRow() != -1 {
		t.Fatal("纯行尾差异错误启用 F8")
	}
}

func TestPhase9WrapPreview(t *testing.T) {
	m, s := workspace(t)
	m.toggleWrap()
	m.assignText(0, "a\nold\nb\n"+strings.Repeat("x", 5000)+"\nend")
	m.assignText(1, "a\nnew\nb\n"+strings.Repeat("y", 5000)+"\nend")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	finish := holdAlignment(t, m)
	waitFor(t, m, func() bool { return !m.preview.Empty() })
	if !m.previewVisible() || m.preview[0][2] != core.Edit || m.preview[0][4] != core.Same {
		t.Fatal("局部预览包含未完整显示的修改行")
	}
	m.moveScreen(2)
	if m.previewVisible() {
		t.Fatal("滚动后仍显示旧的局部预览")
	}
	finish()
	waitFor(t, m, func() bool { return m.result != nil })
}
