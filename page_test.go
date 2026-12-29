package main

import (
	"github.com/vivaui/viva/headless"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitFor(t *testing.T, m *model, ready func() bool) {
	t.Helper()
	end := time.After(5 * time.Second)
	for !ready() {
		select {
		case fn := <-m.events:
			fn()
		case <-end:
			t.Fatal("超时", m.status())
		}
	}
}
func TestWorkspace(t *testing.T) {
	m := newModel()
	m.prefDir = t.TempDir()
	defer m.shutdown()
	s, e := headless.Open(m.config(), nil, headless.Options{Scale: 1})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	shot := func(name string) {
		must(s.Frame())
		if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
			must(s.Screenshot(filepath.Join(dir, name+".png")))
		}
	}
	shot("empty")
	if !s.HasText("v" + appVersion) {
		t.Fatal("未显示当前版本")
	}
	manifest, err := os.ReadFile("viva.toml")
	must(err)
	if !strings.Contains(string(manifest), "\nversion = \""+appVersion+"\"\n") {
		t.Fatal("应用版本与打包版本不一致")
	}
	m.assign(0, "testdata/京都漫步.md")
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	shot("single")
	left := m.docs[0].doc
	must(s.ClickLabel("交换左右"))
	must(s.Frame())
	if m.docs[1].doc != left || m.docs[0].doc != nil {
		t.Fatal("单侧交换失败")
	}
	must(s.ClickLabel("交换左右"))
	must(s.Frame())
	m.assign(1, "testdata/京都漫步-修订.md")
	waitFor(t, m, func() bool { return m.result != nil })
	if len(m.result.Blocks) != 3 {
		t.Fatal("差异统计", len(m.result.Blocks))
	}
	m.next(1)
	shot("compare")
	must(s.ClickLabel("差异目录"))
	must(s.Advance(300 * time.Millisecond))
	shot("directory")
	must(s.ClickLabel("定位差异 3，右侧第 20 行"))
	if m.current != 2 {
		t.Fatal("差异目录未定位到新增行")
	}
	m.colors(true)
	must(s.Advance(300 * time.Millisecond))
	shot("wide-dark")
	m.colors(false)
	m.jump(0)
	must(s.Frame())
	must(s.ClickLabel("下一个差异"))
	if m.current != 1 {
		t.Fatal(m.current)
	}
	must(s.ClickLabel("放大"))
	if m.font != defaultFont+1 {
		t.Fatal(m.font)
	}
	must(s.Resize(720, 600))
	shot("small")
	m.colors(true)
	m.startSearch(false)
	shot("dark")
}

func TestQueueAndSupersededWork(t *testing.T) {
	m := newModel()
	defer m.shutdown()
	dir := t.TempDir()
	save := func(name, content string) string {
		p := filepath.Join(dir, name)
		if e := os.WriteFile(p, []byte(content), 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	z, b, a := save("z.txt", "head\nold\ntail"), save("b.txt", "head\nnew\ntail"), save("a.txt", "A")
	m.accept([]string{z, z, b, a})
	if m.docs[0].path != b || m.docs[1].path != z || !strings.Contains(m.note, "a.txt") {
		t.Fatal("批次取舍错误")
	}
	waitFor(t, m, func() bool { return m.result != nil })
	m.accept([]string{a})
	m.accept([]string{b})
	if m.replace != a || len(m.queue) != 1 {
		t.Fatal("替换请求覆盖")
	}
	m.replace = ""
	m.advance()
	if m.replace != b {
		t.Fatal("排队错误")
	}
	m.replace = ""
	for j := range 30 {
		m.assign(j%2, z)
		m.options[0] = j%2 == 1
		m.compare()
	}
	m.assign(0, a)
	m.assign(1, b)
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[0].doc.Text != "A" || m.docs[1].doc.Text != "head\nnew\ntail" || m.result.Counts[2] != 2 {
		t.Fatal("旧任务污染了当前会话")
	}
	m.swap()
	waitFor(t, m, func() bool { return m.result != nil })
	if m.result.Counts[3] != 2 {
		t.Fatal("交换统计未更新")
	}
	save("a.txt", "B")
	m.check()
	waitFor(t, m, func() bool { return !m.checking })
	if !m.docs[1].stale || m.docs[1].doc.Text != "A" || m.result == nil {
		t.Fatal("未保留旧快照")
	}
	m.read(1, "", nil)
	waitFor(t, m, func() bool { return m.result != nil })
	if m.docs[1].doc.Text != "B" {
		t.Fatal("重载失败")
	}
	m.assign(0, a)
	waitFor(t, m, func() bool { return m.result != nil })
	if len(m.result.Blocks) != 0 {
		t.Fatal("同文件结果不符")
	}
}
func TestInteractions(t *testing.T) {
	m := newModel()
	defer m.shutdown()
	s, e := headless.Open(m.config(), nil, headless.Options{Scale: 1})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(name string) { t.Helper(); must(s.ClickLabel(name)); must(s.Frame()) }
	path := "testdata/京都漫步.md"
	other := "testdata/京都漫步-修订.md"
	must(s.Driver().QueueOpenFiles([]string{path}, nil))
	click("选择左侧文件")
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	must(s.Frame())
	must(s.Driver().QueueOpenFiles([]string{other}, nil))
	click("打开右侧文件")
	waitFor(t, m, func() bool { return m.result != nil })
	must(s.Frame())
	click("显示全部")
	click("仅显示差异")
	if m.mode != 1 {
		t.Fatal("筛选")
	}
	click("查找")
	must(s.Type("宇治"))
	must(s.Keys("enter"))
	waitFor(t, m, func() bool { return m.hit.Line > 0 })
	if m.mode != 0 || m.hit.Line != 22 {
		t.Fatal("查找折叠行失败", m.hit.Line, m.mode)
	}
	click("关闭查找")
	click("忽略规则")
	click("忽略空白行")
	if !m.options[2] {
		t.Fatal("规则未更新")
	}
	must(s.Keys("esc"))
	waitFor(t, m, func() bool { return m.result != nil })
	must(s.Frame())
	must(s.Keys("f7"))
	if m.current != 0 {
		t.Fatal("快捷键")
	}
	m.encoding(0)
	waitFor(t, m, func() bool { return m.sample != nil })
	must(s.Frame())
	click("取消")
	if m.encOpen || m.sample != nil {
		t.Fatal("预览未失效")
	}
}

func TestLongLine(t *testing.T) {
	m := newModel()
	defer m.shutdown()
	s, e := headless.Open(m.config(), nil, headless.Options{Scale: 1})
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	line := strings.Repeat("中文👩🏾‍💻", 4200) + "结尾"
	p := filepath.Join(t.TempDir(), "long")
	if e = os.WriteFile(p, []byte(line+"\n短行\n"), 0600); e != nil {
		t.Fatal(e)
	}
	m.assign(0, p)
	waitFor(t, m, func() bool { return m.docs[0].doc != nil })
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	m.x[0] = m.maxX[0]
	if err := s.Frame(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(s.Texts(), ""), "结尾") || !s.HasText("短行") {
		t.Fatal("长行末尾或短行未绘制")
	}
}

func TestEndingLabelsAndRule(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	m.assign(0, saveSample(t, filepath.Join(dir, "before.txt"), "alpha\nbeta\rgamma\nlast"))
	m.assign(1, saveSample(t, filepath.Join(dir, "after.txt"), "alpha\r\nbeta\ngamma\nlast\n"))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Resize(720, 600))
	requireOK(t, s.Frame())
	if len(m.result.Blocks) != 2 {
		t.Fatal("换行差异块数量异常")
	}
	for _, v := range []string{"LF", "CRLF", "CR", "无换行"} {
		if !s.HasText(v) {
			t.Fatalf("未显示 %s", v)
		}
	}
	if dir := os.Getenv("TXT_COMPARE_QA"); dir != "" {
		requireOK(t, s.Screenshot(filepath.Join(dir, "endings.png")))
	}
	requireOK(t, s.ClickLabel("下一个差异"))
	requireOK(t, s.ClickLabel("忽略规则"))
	requireOK(t, s.Frame())
	requireOK(t, s.ClickLabel("忽略换行符类型"))
	waitFor(t, m, func() bool { return m.result != nil })
	requireOK(t, s.Frame())
	if !m.options[3] || len(m.result.Blocks) != 1 || m.result.Blocks[0] != 3 || s.HasText("CRLF") {
		t.Fatal("忽略换行类型后应仅保留末尾换行差异", m.options, m.result.Blocks, s.HasText("CRLF"))
	}
}
