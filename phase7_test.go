package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"txt-compare/internal/core"
)

func holdAlignment(t *testing.T, m *model) func() {
	release := make(chan struct{})
	ready := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	m.compareWith(func(ctx context.Context, d [2]*core.Document, r core.Rules) *core.Result {
		close(ready)
		select {
		case <-release:
			return core.CompareContext(ctx, d, r)
		case <-ctx.Done():
			return nil
		}
	})
	<-ready
	return unblock
}

func TestPhase7Caret(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "hello")
	m.assignText(1, "other")
	waitFor(t, m, func() bool { return m.result != nil })
	holdAlignment(t, m)
	requireOK(t, s.Frame())
	r := m.bounds[0]
	requireOK(t, s.Click(r.X+m.gutter(0)+9, r.Y+9))
	requireOK(t, s.Frame())
	if m.copyText() != "" || m.cancelCompare == nil {
		t.Fatal("单击后应无选区且比较仍在进行")
	}
	requireOK(t, s.Keys("esc"))
	if !m.stopped {
		requireOK(t, s.Keys("esc"))
		t.Errorf("first escape did not stop, stopped after second=%v", m.stopped)
	}
}

func TestPhase7RightFind(t *testing.T) {
	m, s := workspace(t)
	var text strings.Builder
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&text, "row-%03d\n", i)
	}
	m.assignText(0, strings.Repeat("extra\n", 80)+text.String())
	m.assignText(1, text.String())
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	finish := holdAlignment(t, m)
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("cmd+f"))
	expectFocus(t, s, "查找原文")
	requireOK(t, s.ClickLabel("查找侧别"))
	requireOK(t, s.ClickLabel("右侧"))
	requireOK(t, s.Frame())
	if m.findSide != 1 {
		t.Fatal("未切换到右侧查找")
	}
	m.query = "row-100"
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("下一个匹配"))
	waitFor(t, m, func() bool { return m.hit.Line == 100 })
	requireOK(t, s.Frame())
	if m.top >= 100 || m.top+m.rows < 100 {
		t.Fatal("原文定位失败")
	}
	finish()
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	idx, visible := m.locate(m.full(position{1, 100}))
	if !visible || idx < m.top || idx >= m.top+m.rows {
		t.Errorf("right hit after alignment at display row %d outside %d-%d, status %s", idx+1, m.top+1, m.top+m.rows, m.findMsg)
	}
}

func TestPhase7Filter(t *testing.T) {
	for _, gotoLine := range []bool{false, true} {
		t.Run(fmt.Sprint("goto=", gotoLine), func(t *testing.T) {
			m, s := workspace(t)
			text := strings.Repeat("common\n", 79) + "target\n" + strings.Repeat("common\n", 80)
			m.assignText(0, "left\n"+text)
			m.assignText(1, "right\n"+text)
			waitFor(t, m, func() bool { return m.result != nil })
			requireOK(t, s.Frame())
			m.filter(1)
			finish := holdAlignment(t, m)
			m.startSearch(gotoLine)
			requireOK(t, s.Frame())
			if gotoLine {
				requireOK(t, s.Type("81"))
			} else {
				requireOK(t, s.Type("target"))
			}
			requireOK(t, s.Keys("enter"))
			if !gotoLine {
				waitFor(t, m, func() bool { return m.hit.Line == 81 })
			}
			requireOK(t, s.Frame())
			if m.top >= 81 || m.top+m.rows < 81 {
				t.Fatal("原文定位失败")
			}
			finish()
			waitFor(t, m, func() bool { return m.result != nil })
			requireOK(t, s.Frame())
			idx, ok := m.locate(m.full(position{0, 81}))
			if !ok || idx < m.top || idx >= m.top+m.rows {
				t.Errorf("target lost after restoring mode %d, hit=%d", m.mode, m.hit.Line)
			}
		})
	}
}

func TestPhase7ExplicitPaste(t *testing.T) {
	m, s := workspace(t)
	m.assignText(0, "A")
	m.assignText(1, "B")
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	s.Driver().SetClipboard("C")
	requireOK(t, s.ClickLabel("粘贴到左侧"))
	requireOK(t, s.Frame())
	if !m.replacing() || m.docs[0].text != "A" {
		t.Fatal("指定侧粘贴未等待确认")
	}
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	if m.docs[0].text != "A" || m.replacing() {
		t.Fatal("取消后原文未保留")
	}
	requireOK(t, s.ClickLabel("粘贴到左侧"))
	requireOK(t, s.Frame())
	s.Driver().SetClipboard("D")
	requireOK(t, s.ClickLabel("替换左侧"))
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[0].doc.Text != "C" || m.docs[1].doc.Text != "B" {
		t.Fatal("未保留发起时的剪贴板内容")
	}
}

func TestPhase7History(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	left := fileRef{Path: saveSample(t, filepath.Join(dir, "z.txt"), "private-body"), Mode: "Windows-1252"}
	right := fileRef{Path: saveSample(t, filepath.Join(dir, "a.txt"), "other-body")}
	path := filepath.Join(m.prefDir, historyFile)
	m.assign(0, left.Path)
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	if _, err := os.Stat(path); !os.IsNotExist(err) || m.history != nil {
		t.Fatal("默认不应创建历史记录")
	}
	m.clearSide(-1)
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("最近记录"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("开启最近记录"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("关闭"))
	requireOK(t, s.Frame())
	m.assignFile(0, left)
	m.assignFile(1, right)
	waitFor(t, m, func() bool { return m.result != nil })
	want := historyEntry{Left: left, Right: right}
	if m.history == nil || len(m.history.Files) != 2 || len(m.history.Pairs) != 1 || m.history.Pairs[0] != want {
		t.Fatal("未按实际左右顺序及编码记录")
	}
	m.query = "private-query"
	m.assignText(1, "private-paste")
	waitFor(t, m, func() bool { return m.result != nil })
	data, err := os.ReadFile(path)
	requireOK(t, err)
	stat, err := os.Stat(path)
	requireOK(t, err)
	if strings.Contains(string(data), "private-") || strings.Contains(string(data), "other-body") || runtime.GOOS != "windows" && stat.Mode().Perm()&0077 != 0 {
		t.Fatal("记录内容或访问权限错误")
	}
	n := newModel()
	defer n.shutdown()
	n.loadPreferences(m.prefDir)
	n.reopenLast()
	waitFor(t, n, func() bool { return n.result != nil })
	if n.docs[0].ref() != left || n.docs[1].ref() != right || len(n.history.Files) != 2 || len(n.history.Pairs) != 1 {
		t.Fatal("重开方向、编码或去重错误")
	}
	before := m.docs
	missing := want
	missing.Right.Path = filepath.Join(dir, "missing.txt")
	m.reopen(missing)
	if m.docs != before || !strings.Contains(m.note, "右侧") {
		t.Fatal("路径失效应明确提示并保留工作区")
	}
	m.clearSide(-1)
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("最近记录"))
	requireOK(t, s.Advance(300*time.Millisecond))
	if out := os.Getenv("TXT_COMPARE_QA"); out != "" {
		requireOK(t, s.Screenshot(filepath.Join(out, "history.png")))
	}
	requireOK(t, s.ClickLabel("打开记录 z.txt → a.txt"))
	requireOK(t, s.Frame())
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[0].ref() != left || m.docs[1].ref() != right {
		t.Fatal("历史列表打开了错误的比较")
	}
	m.showHistory()
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("最近文件"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("删除第 1 条记录"))
	requireOK(t, s.Frame())
	if len(m.history.Files) != 1 || len(m.history.Pairs) != 1 {
		t.Fatal("单条删除影响了其他列表")
	}
	requireOK(t, s.ClickLabel("清空全部记录"))
	requireOK(t, s.Frame())
	if len(m.history.Files)+len(m.history.Pairs) != 0 {
		t.Fatal("未清空记录")
	}
	requireOK(t, s.ClickLabel("关闭并清除记录"))
	requireOK(t, s.Frame())
	if _, err := os.Stat(path); !os.IsNotExist(err) || m.history != nil {
		t.Fatal("关闭后仍有记录")
	}
}

func TestPhase7HistoryBoundary(t *testing.T) {
	m, s := workspace(t)
	path := saveSample(t, filepath.Join(m.prefDir, historyFile), `{"files":[{"left":{"path":"relative"}}]}`)
	m.loadPreferences(m.prefDir)
	if m.history != nil || m.historyError == "" {
		t.Fatal("不应接受相对路径")
	}
	m.editHistory(nil)
	m.editHistory(&historyData{})
	for i := 0; i < 22; i++ {
		file := fileRef{Path: filepath.Join(m.prefDir, fmt.Sprint(i))}
		m.remember(historyEntry{Left: file})
		m.remember(historyEntry{Left: file, Right: file})
	}
	if len(m.history.Files) != 20 || len(m.history.Pairs) != 20 || filepath.Base(m.history.Files[19].Left.Path) != "2" {
		t.Fatal("历史记录数量或顺序错误")
	}
	file := saveSample(t, filepath.Join(t.TempDir(), "sample.txt"), "sample")
	m.assign(0, file)
	deliver := comparisonEvent(t, m)
	m.editHistory(&historyData{})
	deliver()
	if len(m.history.Files) != 0 {
		t.Fatal("清空前的读取回调写回记录")
	}
	m.showHistory()
	m.enqueue(openRequest{paths: []string{file}})
	if len(m.queue) != 1 {
		t.Fatal("弹窗期间没有延迟打开请求")
	}
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	if len(m.queue) != 0 {
		t.Fatal("关闭弹窗后未恢复队列")
	}
	m.editHistory(nil)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("清除失败")
	}
}

func TestPhase7Directory(t *testing.T) {
	m, s := workspace(t)
	var a, b strings.Builder
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&a, "line-%d\nold-%d\n", i, i)
		fmt.Fprintf(&b, "line-%d\nnew-%d\n", i, i)
		if i == 2 || i == 7 {
			b.WriteString("extra\n")
		}
	}
	m.assignText(0, a.String())
	m.assignText(1, b.String())
	waitFor(t, m, func() bool { return m.result != nil })
	r := m.result
	if r.CategorySize(core.Edit) != 12 || r.CategorySize(core.Add) != 2 || r.BlockIndex(core.Add, 0) != 2 || r.BlockIndex(core.Add, 1) != 7 {
		t.Fatal("混合差异分类或全文序号错误")
	}
	info := r.BlockInfo(2)
	if info.First != [2]int32{6, 6} || info.Last != [2]int32{6, 7} || info.Counts[core.Edit] != 1 || info.Counts[core.Add] != 1 {
		t.Fatalf("行范围或数量错误 %+v", info)
	}
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("差异目录"))
	requireOK(t, s.Advance(300*time.Millisecond))
	requireOK(t, s.ClickLabel("下一页"))
	requireOK(t, s.Frame())
	if m.diffStart != 5 {
		t.Fatal("目录翻页失败")
	}
	requireOK(t, s.ClickLabel("新增"))
	requireOK(t, s.Frame())
	if m.diffStart != 0 || m.diffKind != int(core.Add) {
		t.Fatal("切换分类没有回到首页")
	}
	requireOK(t, s.ClickLabel("差异序号"))
	requireOK(t, s.Type("999"))
	requireOK(t, s.Keys("enter"))
	requireOK(t, s.Frame())
	if !m.diffOpen || m.diffError == "" {
		t.Fatal("无效序号应给出提示")
	}
	requireOK(t, s.Keys("cmd+a"))
	requireOK(t, s.Type("9"))
	requireOK(t, s.Keys("enter"))
	requireOK(t, s.Frame())
	if m.diffOpen || m.current != 8 {
		t.Fatalf("未按全文序号跳转 %d %q", m.current, m.diffNumber)
	}
}

func TestPhase7FileInfo(t *testing.T) {
	m, s := workspace(t)
	body := "\xef\xbb\xbfA\r\nB\nC\rD"
	file := saveSample(t, filepath.Join(t.TempDir(), "example.txt"), body)
	m.assign(0, file)
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	d := m.docs[0].doc
	stat, err := os.Stat(file)
	requireOK(t, err)
	_, end := d.Line(d.Count())
	if d.Count() != 4 || d.LF != 1 || d.CRLF != 1 || d.CR != 1 || end != "" || !d.BOM || d.Size != stat.Size() || !d.Modified().Equal(stat.ModTime()) {
		t.Fatal("混合换行或文件元数据错误")
	}
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("左侧文件信息 · example.txt"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("复制路径"))
	if s.Driver().Clipboard() != file {
		t.Fatal("未复制完整路径")
	}
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("在文件管理器中显示"))
	waitFor(t, m, func() bool { return !m.revealing })
	if path, ok := s.Driver().LastRevealedPath(); !ok || path != file {
		t.Fatal("未向系统发送正确路径")
	}
	if out := os.Getenv("TXT_COMPARE_QA"); out != "" {
		m.info = "/example/文件夹/example.txt"
		requireOK(t, s.Advance(300*time.Millisecond))
		requireOK(t, s.Screenshot(filepath.Join(out, "file-info.png")))
	}
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	if m.infoSlot != nil || m.info != "" {
		t.Fatal("文件信息未正常关闭")
	}
}

func TestPhase7UserScrollAfterJump(t *testing.T) {
	m, s := workspace(t)
	text := strings.Repeat("same\n", 200)
	m.assignText(0, "first\n"+text)
	m.assignText(1, "other\n"+text)
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	finish := holdAlignment(t, m)
	m.revealOriginal(position{1, 150})
	m.top = 0
	finish()
	waitFor(t, m, func() bool { return m.result != nil })
	if m.top != 0 || m.pendingTarget.Line != 0 {
		t.Fatal("对齐结束后覆盖了用户最新滚动位置")
	}
}
