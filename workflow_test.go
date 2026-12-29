package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"txt-compare/internal/core"
)

func saveSample(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func workspace(t *testing.T) (*model, *headless.Session) {
	t.Helper()
	m := newModel()
	m.prefDir = t.TempDir()
	t.Cleanup(m.shutdown)
	s, err := headless.Open(m.config(), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return m, s
}
func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestChooseAndRetrySides(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	for _, i := range []int{1, 0} {
		p := saveSample(t, filepath.Join(dir, sides[i]+" 样本.txt"), "\xff")
		requireOK(t, s.Driver().QueueOpenFiles([]string{p}, nil))
		requireOK(t, s.ClickLabel("选择"+sides[i]+"文件"))
		waitFor(t, m, func() bool { return m.docs[i].msg != "" })
		if m.docs[i].path != p || m.docs[i].doc != nil {
			t.Fatal("打开侧别或解码状态有误")
		}
		requireOK(t, s.Frame())
	}
	for i := range 2 {
		saveSample(t, m.docs[i].path, sides[i])
		requireOK(t, s.ClickLabel(sides[i]+"重新加载"))
		waitFor(t, m, func() bool { return !m.docs[i].busy })
		if m.docs[i].doc == nil || m.docs[i].doc.Text != sides[i] || m.docs[i].mode != "" {
			t.Fatal("重试没有沿用指定侧的自动识别")
		}
		requireOK(t, s.Frame())
	}
	waitFor(t, m, func() bool { return m.result != nil })
	if len(m.result.Blocks) != 1 {
		t.Fatal("重试后的比较结果异常")
	}
}

func TestOversizeAndRetry(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	left := saveSample(t, filepath.Join(dir, "a.txt"), "保留原文")
	right := saveSample(t, filepath.Join(dir, "b.txt"), "")
	requireOK(t, os.Truncate(right, core.Limit+1))
	m.accept([]string{right, left})
	waitFor(t, m, func() bool { return !m.docs[0].busy && !m.docs[1].busy })
	requireOK(t, s.Frame())
	if m.result != nil || m.docs[1].doc != nil || m.docs[0].doc == nil || m.docs[0].doc.Text != "保留原文" {
		t.Fatal("单侧超限时应仅保留可读侧")
	}
	rendered := strings.Join(s.Texts(), " ")
	if !strings.Contains(rendered, fmt.Sprintf("右侧 · 文件大小 %d 字节", core.Limit+1)) || !strings.Contains(rendered, "50 MiB") {
		t.Fatal("页面未显示超限侧别、实际大小和上限")
	}
	original := m.docs[0].doc
	saveSample(t, right, "恢复后重新比较")
	requireOK(t, s.ClickLabel("右侧重新加载"))
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[0].doc != original || m.docs[1].msg != "" || m.result.Counts[core.Edit] != 1 {
		t.Fatal("超限恢复后应只重读右侧并完成比较")
	}
}

func TestFindUnaffectedSide(t *testing.T) {
	m, _ := workspace(t)
	p := saveSample(t, filepath.Join(t.TempDir(), "left"), "Alpha alpha alpha")
	m.assign(0, p)
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	m.startSearch(false)
	m.query = "alpha"
	m.options[0] = true
	m.find(1)
	waitFor(t, m, func() bool { return m.hit.Line == 1 })
	first := m.hit
	if first.Start != 6 {
		t.Fatal("查找应独立于比较规则并区分大小写")
	}
	m.assign(1, p)
	waitFor(t, m, func() bool { return m.result != nil })
	if m.hit != first {
		t.Fatal("右侧加载清除了左侧的查找命中")
	}
	m.find(1)
	waitFor(t, m, func() bool { return m.findMsg != "查找中…" })
	if m.hit.Start != 12 {
		t.Fatal("右侧更新后未继续查找第二个命中")
	}
	m.read(0, "", nil)
	waitFor(t, m, func() bool { return m.result != nil })
	if m.hit.Line != 0 {
		t.Fatal("左侧快照更新未重置查找")
	}
}

func TestDetachedFileCheck(t *testing.T) {
	m, _ := workspace(t)
	dir := t.TempDir()
	old := saveSample(t, filepath.Join(dir, "old"), "a")
	next := saveSample(t, filepath.Join(dir, "next"), "b")
	m.assign(0, old)
	m.assign(1, next)
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, os.Remove(old))
	// 延后派发已删除文件的检查结果，直到新一组的全文任务已启动。
	m.check()
	var delayed func()
	select {
	case delayed = <-m.events:
	case <-time.After(3 * time.Second):
		t.Fatal("变化检查未返回")
	}
	m.assign(0, next)
	waitFor(t, m, func() bool { return !m.docs[0].busy })
	generation := m.generation
	delayed()
	if m.generation != generation {
		t.Fatal("旧槽位的检查取消了新会话的比较")
	}
	waitFor(t, m, func() bool { return m.result != nil })
	if len(m.result.Blocks) != 0 || m.docs[0].stale {
		t.Fatal("重新选择后应内容相同且无变化提示")
	}
}

func TestNavigationAndOverview(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	lines := strings.Split(strings.Repeat("x\n", 120), "\n")
	m.assign(0, saveSample(t, filepath.Join(dir, "l"), strings.Join(lines, "\n")))
	for _, n := range []int{2, 6, 110} {
		lines[n] = "y"
	}
	m.assign(1, saveSample(t, filepath.Join(dir, "r"), strings.Join(lines, "\n")))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	if len(m.result.Blocks) != 3 {
		t.Fatalf("应有 3 块，实际 %d", len(m.result.Blocks))
	}
	requireOK(t, s.Keys("shift+f7"))
	if m.current != 2 || m.top != min(110-(m.rows-3)/2, m.length()-m.rows) {
		t.Fatal("首次反向导航或居中滚动错误", m.current, m.top, m.rows, m.length(), m.result.Blocks)
	}
	requireOK(t, s.Keys("f7"))
	if m.current != 0 || m.top != 0 {
		t.Fatal("向前循环失败")
	}
	requireOK(t, s.Keys("f7"))
	if m.current != 1 || m.top != 0 {
		t.Fatal("可见行发生多余滚动")
	}
	m.filter(3)
	requireOK(t, s.Frame())
	r := m.bounds[1]
	requireOK(t, s.Click(r.X+r.Width-6, r.Y+r.Height*110/float32(m.result.Len())))
	if m.current != 2 || m.mode != 2 {
		t.Fatal("概览跳转未展开被折叠的目标", m.current, m.mode)
	}
	m.startSearch(true)
	m.query = "0"
	before := m.top
	m.find(1)
	if m.top != before || m.findMsg != "无效行号" {
		t.Fatal("非法定位改变了视口")
	}
	m.query = "51"
	m.find(1)
	if m.current != 2 || m.mode != 0 || m.top > 50 || m.top+m.rows <= 50 {
		t.Fatal("定位未恢复被隐藏的行")
	}
}

func TestOriginalClipboardAndScroll(t *testing.T) {
	m, s := workspace(t)
	text := "a\t b　c\r\nd\re\nf"
	p := saveSample(t, filepath.Join(t.TempDir(), "sample"), text+"\n"+strings.Repeat("row\n", 50)+strings.Repeat("界", 150))
	m.assign(0, p)
	m.assign(1, p)
	waitFor(t, m, func() bool { return m.result != nil })
	m.white = true
	requireOK(t, s.Frame())
	r := m.bounds[0]
	x, y := r.X+m.gutter(0), r.Y+m.lh()/2
	requireOK(t, s.Press(x, y))
	requireOK(t, s.Move(x+m.cell*2, y+3*m.lh()))
	requireOK(t, s.Release(x+m.cell*2, y+3*m.lh()))
	requireOK(t, s.Keys("cmd+c"))
	if s.Driver().Clipboard() != text {
		t.Fatal("复制内容未保留空白或物理行结束符")
	}
	requireOK(t, s.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: m.lh() * 3, Precise: true}))
	if m.top != 3 {
		t.Fatal("滚轮未同步定位", m.top)
	}
	requireOK(t, s.Keys("cmd+end"))
	requireOK(t, s.Frame())
	if m.top+m.rows != m.length() {
		t.Fatal("未定位至末行")
	}
	requireOK(t, s.Keys("end"))
	if m.x[0] <= 0 || m.x[1] != 0 {
		t.Fatal("横向滚动影响了另一侧或未生效", m.x)
	}
	requireOK(t, s.Keys("home"))
	if m.x[0] != 0 {
		t.Fatal("行首定位失败")
	}
}

func TestReplacementQueueWithEscape(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	a := saveSample(t, filepath.Join(dir, "one.txt"), "a")
	b := saveSample(t, filepath.Join(dir, "two.txt"), "b")
	m.accept([]string{a, b})
	waitFor(t, m, func() bool { return m.result != nil })
	original := m.result
	m.accept([]string{a, dir})
	if m.result != original || m.docs[1].path != b {
		t.Fatal("无效批次覆盖了原会话")
	}
	m.accept([]string{a})
	m.accept([]string{b})
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	if m.replace != b || m.result != original {
		t.Fatal("Esc 应保留比较并展示下一项")
	}
	requireOK(t, s.ClickLabel("替换左侧"))
	waitFor(t, m, func() bool { return m.result != nil && m.result != original })
	if m.replace != "" || len(m.queue) != 0 || m.docs[0].path != b || len(m.result.Blocks) != 0 {
		t.Fatal("替换未应用到指定侧")
	}
}
func TestEncodingChangeAndRecovery(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	p := saveSample(t, filepath.Join(dir, "编码.txt"), "before")
	m.assign(0, p)
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	original := m.docs[0].doc
	m.encoding(0)
	m.candidate = "UTF-16 BE"
	m.previewEncoding()
	m.candidate = "UTF-8"
	m.previewEncoding()
	waitFor(t, m, func() bool { return m.sample != nil || m.encError != "" })
	if m.sample == nil || m.sample.Encoding != "UTF-8" || m.encError != "" {
		t.Fatal("过期候选抢占了预览")
	}
	requireOK(t, s.Frame())
	replacement := saveSample(t, filepath.Join(dir, "replacement"), "after!")
	requireOK(t, os.Rename(replacement, p))
	requireOK(t, s.ClickLabel("确认编码"))
	waitFor(t, m, func() bool { return !m.docs[0].busy })
	if m.docs[0].doc != original || !strings.Contains(m.docs[0].msg, "重新预览") || m.sample != nil {
		t.Fatal("过期预览未失效或原文丢失")
	}
	m.read(0, "", nil)
	waitFor(t, m, func() bool { return !m.docs[0].busy })
	if m.docs[0].doc.Text != "after!" || m.docs[0].stale {
		t.Fatal("重载未恢复")
	}
	data, err := os.ReadFile(p)
	requireOK(t, err)
	if string(data) != "after!" {
		t.Fatal("预览或重载写入了源文件")
	}
}

func TestScrollCursorAndZoom(t *testing.T) {
	m, s := workspace(t)
	p := saveSample(t, filepath.Join(t.TempDir(), "wide"), strings.Repeat(strings.Repeat("A", 200)+"\n", 100))
	m.assign(0, p)
	m.assign(1, p)
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	for range 4 {
		requireOK(t, s.ClickLabel("缩小"))
	}
	requireOK(t, s.Keys("cmd+-"))
	requireOK(t, s.Frame())
	if m.font != 10 {
		t.Fatal("缩小下限错误", m.font)
	}
	for i, r := range m.bounds {
		d := s.Driver()
		requireOK(t, d.Move(r.X+100, r.Y+10))
		if d.Snapshot().Cursor != app.CursorText {
			t.Fatal("正文光标错误")
		}
		requireOK(t, d.Move(r.X+100, r.Y+r.Height-6))
		if d.Snapshot().Cursor != app.CursorArrow {
			t.Fatal("水平滚动条光标错误", i)
		}
	}
	r := m.bounds[1]
	requireOK(t, s.Driver().Move(r.X+r.Width-6, r.Y+50))
	if s.Driver().Snapshot().Cursor != app.CursorArrow {
		t.Fatal("垂直滚动条光标错误")
	}
}

func TestJumpCentersChanges(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	lines := make([]string, 160)
	for i := range lines {
		lines[i] = fmt.Sprintf("record %03d", i)
	}
	m.assign(0, saveSample(t, filepath.Join(dir, "left.txt"), strings.Join(lines, "\n")))
	for _, i := range []int{40, 41, 42, 80, 159} {
		lines[i] += " changed"
	}
	m.assign(1, saveSample(t, filepath.Join(dir, "right.txt"), strings.Join(lines, "\n")))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	for _, tc := range []struct {
		button string
		top    int
	}{
		{"下一个差异", 40 - (m.rows-3)/2}, {"下一个差异", 80 - (m.rows-1)/2}, {"上一个差异", 40 - (m.rows-3)/2}, {"上一个差异", 160 - m.rows},
	} {
		requireOK(t, s.ClickLabel(tc.button))
		requireOK(t, s.Frame())
		if m.top != tc.top {
			t.Fatalf("%s top=%d want=%d", tc.button, m.top, tc.top)
		}
	}
}

func TestLongDocumentScrollbar(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	text := strings.Repeat("line\n", 50000)
	m.assign(0, saveSample(t, filepath.Join(dir, "left"), text+"a\n"+text))
	m.assign(1, saveSample(t, filepath.Join(dir, "right"), text+"b\n"+text))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	track, thumb := m.verticalBar(1)
	if thumb.Height != 40 || thumb.Y != track.Y {
		t.Fatal("长文档滑块尺寸或初始位置错误", thumb)
	}
	d := s.Driver()
	x := track.X + track.Width/2
	requireOK(t, d.Press(x, thumb.Y+5, gfx.PointerButtonPrimary))
	if m.top != 0 {
		t.Fatal("按下滑块时不应跳动")
	}
	requireOK(t, d.Move(x, track.Y+track.Height))
	if m.top != m.length()-m.rows || m.current != -1 {
		t.Fatal("拖动未到底或误触差异导航", m.top, m.current)
	}
	requireOK(t, d.Move(x, track.Y))
	requireOK(t, d.Release(x, track.Y, gfx.PointerButtonPrimary))
	if m.top != 0 {
		t.Fatal("无法回到开头")
	}
	requireOK(t, s.Click(x, track.Y+track.Height/4))
	if m.current != -1 || m.top == 0 {
		t.Fatal("空白轨道应滚动而非跳转")
	}
	requireOK(t, d.Press(x, track.Y+track.Height/4, gfx.PointerButtonPrimary))
	requireOK(t, d.Move(x, track.Y+track.Height/2))
	requireOK(t, d.Release(x, track.Y+track.Height/2, gfx.PointerButtonPrimary))
	if m.top < (m.length()-m.rows)/2 || m.top > (m.length()-m.rows+1)/2 || m.current != -1 {
		t.Fatal("轨道点击定位错误", m.top)
	}
	requireOK(t, s.Frame())
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "scrollbar.png")))
	}
	requireOK(t, s.Click(x, track.Y+track.Height/2))
	if m.current != -1 {
		t.Fatal("重叠时滑块应优先接收按下事件")
	}
	requireOK(t, s.Click(track.X+1, track.Y+track.Height/2))
	if m.current != 0 {
		t.Fatal("滑块两侧露出的差异标记未定位")
	}
}
