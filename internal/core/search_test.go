package core

import (
	"strings"
	"testing"
)

func TestSearchBoundaries(t *testing.T) {
	for _, fold := range []bool{false, true} {
		d := FromText(strings.Repeat("a", 65535) + "xyz\r\nxyzxyz\rxyz")
		m := Search(t.Context(), d, "xyz", fold)
		want := []Hit{{1, Span{65535, 65538}}, {2, Span{0, 3}}, {2, Span{3, 6}}, {3, Span{0, 3}}}
		if m.Len() != len(want) {
			t.Fatal(m.Len())
		}
		for i, v := range want {
			if m.Hit(i) != v {
				t.Fatal(i, m.Hit(i))
			}
		}
		var seen []Span
		m.Visible(2, 2, 5, func(p Span) { seen = append(seen, p) })
		if len(seen) != 2 || seen[0] != want[1].Span || seen[1] != want[2].Span {
			t.Fatal(seen)
		}
		m = Search(t.Context(), FromText(strings.Repeat("a", 131073)), "a", fold)
		if m.Len() != 131073 || m.Hit(131072).Start != 131072 {
			t.Fatal("密集匹配计数错误")
		}
		count := 0
		m.Visible(1, 65534, 65538, func(p Span) {
			if p.Start != 65534+count {
				t.Fatal(p)
			}
			count++
		})
		if count != 4 {
			t.Fatal(count)
		}
		if Search(t.Context(), FromText("aaa"), "aa", fold).Len() != 1 {
			t.Fatal("重叠匹配重复计数")
		}
	}
	m := Search(t.Context(), FromText("ßs\nS"), "s", true)
	if m.Len() != 3 || m.Hit(0).Stop != 2 || m.Hit(1).Start != 2 {
		t.Fatal("扩展字符重复计数")
	}
}

func TestSearchCancellation(t *testing.T) {
	d := FromText(strings.Repeat("x", 1<<20))
	for _, fold := range []bool{false, true} {
		for _, q := range []string{"x", "absent"} {
			ctx := cancelAt(t, 5)
			if Search(ctx, d, q, fold) != nil || ctx.Context.Err() == nil {
				t.Fatal("未在扫描期间取消", q, fold)
			}
		}
	}
}
