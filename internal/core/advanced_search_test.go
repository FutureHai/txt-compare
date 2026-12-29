package core

import (
	"strings"
	"testing"
)

func TestAdvancedSearch(t *testing.T) {
	d := FromText("cat CAT catfish 猫cat cat_1 cat\u0301\r\nStraße STRASSE\rcat cat\n")
	for _, tc := range []struct {
		q     string
		o     SearchOptions
		count int
	}{
		{"cat", SearchOptions{Whole: true}, 3},
		{"cat", SearchOptions{Whole: true, Fold: true}, 4},
		{"strasse", SearchOptions{Whole: true, Fold: true}, 2},
		{"^cat", SearchOptions{Regex: true}, 2},
		{"cat$", SearchOptions{Regex: true}, 1},
		{"^|$", SearchOptions{Regex: true}, 0},
		{"c.t", SearchOptions{Regex: true, Whole: true, Fold: true}, 4},
	} {
		m, err := SearchWithOptions(t.Context(), d, tc.q, tc.o)
		if err != nil || m.Len() != tc.count {
			t.Fatalf("%s %+v %v %v", tc.q, tc.o, err, m.Len())
		}
	}
	if _, err := SearchWithOptions(t.Context(), d, "[", SearchOptions{Regex: true}); err == nil {
		t.Fatal("无效正则未拒绝")
	}
	d = FromText(strings.Repeat("a", 1<<20) + "1234")
	m, err := SearchWithOptions(t.Context(), d, `^a|\b1234|\d{2}$`, SearchOptions{Regex: true})
	if err != nil || m.Len() != 2 || m.Hit(1).Start != 1<<20+2 {
		t.Fatal("锚点或词边界错误", err, m.Len())
	}
	m, err = SearchWithOptions(t.Context(), d, "a+", SearchOptions{Regex: true, Whole: true})
	if err != nil || m.Len() != 0 {
		t.Fatal("长匹配不满足全词条件", err)
	}
	ctx := cancelAt(t, 8)
	if m, err := SearchWithOptions(ctx, d, "a+z", SearchOptions{Regex: true}); err == nil || m != nil || ctx.Context.Err() == nil {
		t.Fatal("超长单行未取消")
	}
}
func TestKindsAndScope(t *testing.T) {
	docs := [2]*Document{FromText("a\nsame\ndel\nb\nlast\n"), FromText("x\nextra\nsame\nb\nlast\r\n")}
	r := CompareContext(t.Context(), docs, Rules{})
	for i, d := range docs {
		m, err := SearchWithOptions(t.Context(), d, ".+", SearchOptions{Regex: true, Differences: r, Side: i})
		if err != nil || m.Len() != 3 || m.Hit(0).Line != 1 || m.Hit(2).Line != 5 {
			t.Fatal(i, m.Len(), err)
		}
	}
	mask := KindMask(1<<Add | 1<<End)
	v := r.FilteredView(t.Context(), 2, 3, mask)
	for i := 0; i < r.Len(); i++ {
		row := r.Row(i)
		_, ok := v.Locate(i)
		if ok != (row.Kind != Edit && row.Kind != Remove) {
			t.Fatal(i, row, ok)
		}
	}
	if r.BlockTarget(0, mask) != 1 || r.NextBlock(mask, 0, 1) != 2 || r.NextBlock(mask, 2, 1) != 0 || r.NextBlock(mask, -1, -1) != 2 || r.NextBlock(mask, 2, -1) != 0 {
		t.Fatal("分类导航错误")
	}
}

func TestPhase11BlockUnion(t *testing.T) {
	var a, b strings.Builder
	for i := range 1100 {
		a.WriteString("same\nold\n")
		b.WriteString("same\nnew\n")
		if i%2 == 0 {
			a.WriteString(" \ndel\r\n")
		} else {
			b.WriteString("\t\nextra\n")
		}
	}
	docs := [2]*Document{FromText(a.String()), FromText(b.String())}
	r := CompareContext(t.Context(), docs, Rules{2: true})
	if len(r.Blocks) != 1100 {
		t.Fatal("样本块数", len(r.Blocks))
	}
	for _, mask := range []KindMask{0, 1<<Edit | 1<<Add, 1 << Remove, 1<<Add | 1<<Remove, 1 << End} {
		v := r.FilteredView(t.Context(), 2, 3, mask)
		n := 0
		for j := range r.Blocks {
			if v.BlockRank(j) != n {
				t.Fatal("排名", mask, j, n)
			}
			if mask.Includes(Edit) || j%2 == 0 && mask.Includes(Remove) || j%2 != 0 && mask.Includes(Add) {
				if v.BlockIndex(n) != j {
					t.Fatal("原序号", mask, n, j)
				}
				n++
			}
		}
		if v.BlockCount() != n {
			t.Fatal("重复或丢失", mask, n, v.BlockCount())
		}
	}
	if got := r.ChangedText(t.Context(), docs[0], 0, 1<<Remove); got != strings.Repeat("del\r\n", 550) {
		t.Fatal("删除行含空白或上下文")
	}
	if got := r.ChangedText(t.Context(), docs[1], 1, 1<<Add|1<<Edit); got != strings.Repeat("new\nnew\nextra\n", 550) {
		t.Fatal("混合块变更内容不符")
	}
	ctx := cancelAt(t, 3)
	if r.ChangedText(ctx, docs[0], 0, 0) != "" || ctx.Context.Err() == nil {
		t.Fatal("没有中止复制")
	}
}

func TestPhase12WholeRuns(t *testing.T) {
	// 用取消检查点约束重复扫描次数，避免以机器耗时判断性能。
	for _, q := range []string{"-+", "[-.]+", "(-*)", "-{2,}"} {
		ctx := cancelAt(t, 500)
		m, e := SearchWithOptions(ctx, FromText(strings.Repeat("-", 16384)+"X --"), q, SearchOptions{Whole: true, Regex: true})
		if e != nil || m.Len() != 1 || m.Hit(0).Start != 16386 {
			t.Errorf("重复扫描或漏查 %q %v", q, e)
		}
	}
	for _, tc := range []struct {
		line, q string
		start   int
	}{{"z---", "-+", 2}, {"za-a-a", "a-a", 3}, {"a--", "-+", 2}, {"--x --", "-+?", 0}} {
		m, e := SearchWithOptions(t.Context(), FromText(tc.line), tc.q, SearchOptions{Whole: true, Regex: true})
		if e != nil || m.Len() == 0 || m.Hit(0).Start != tc.start {
			t.Fatal(tc, e)
		}
	}
}
