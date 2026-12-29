package core

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// 遍历真实对齐结果，验证两侧的行号、反向定位和所有原文字符均可还原。
func FuzzAlignment(f *testing.F) {
	f.Add("a\r\na\n\t\n中\r", "中\ra\na\n", uint8(4))
	f.Add("Straße　\n\r\n", "STRASSE\r", uint8(15))
	f.Add("", "x\n", uint8(0))
	f.Add(strings.Repeat("a\nb\n", 10), strings.Repeat("b\na\n", 10), uint8(3))
	f.Fuzz(func(t *testing.T, left, right string, mask uint8) {
		for _, s := range []string{left, right} {
			if len(s) > 4096 || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
				return
			}
		}
		files := [2]*Document{doc(t, left), doc(t, right)}
		rules := Rules{mask&1 != 0, mask&2 != 0, mask&4 != 0, mask&8 != 0}
		r := Compare(files, rules)
		checkPreview(t, Preview(context.Background(), files, rules, 0, 32), r, 0, 32)
		if !reflect.DeepEqual(r, Compare(files, rules)) {
			t.Fatal("对齐不可重复")
		}
		var lines [2]int
		var text [2]strings.Builder
		for i := range r.Len() {
			row := r.Row(i)
			if row.Line == [2]int32{} {
				t.Fatal("双侧空位")
			}
			if row.Kind == Same {
				a, b := int(row.Line[0]), int(row.Line[1])
				if rules.key(files[0], a) != rules.key(files[1], b) {
					x, _ := files[0].Line(a)
					y, _ := files[1].Line(b)
					if !rules[2] || strings.TrimSpace(x) != "" || strings.TrimSpace(y) != "" {
						t.Fatal("相同段包含未被规则忽略的差异")
					}
				}
			}
			for side, n := range row.Line {
				if n == 0 {
					continue
				}
				lines[side]++
				if int(n) != lines[side] || r.RowFor(side, int(n)) != i {
					t.Fatalf("行号或反向定位错误，侧 %d，行 %d", side, n)
				}
				body, end := files[side].Line(int(n))
				text[side].WriteString(body)
				text[side].WriteString(end)
			}
		}
		if text[0].String() != left || text[1].String() != right {
			t.Fatal("原文还原失败")
		}
		for i, start := range r.Blocks {
			if r.Row(start).Kind == Same || i > 0 && start <= r.Blocks[i-1] {
				t.Fatal("导航顺序错误")
			}
		}
		for mode := range 4 {
			v := r.View(mode)
			for i := range v.Len() {
				a := v.At(i)
				if a < 0 {
					end := r.Len()
					if i+1 < v.Len() {
						end = v.At(i + 1)
					}
					if end <= -a-1 {
						t.Fatal("折叠区间为空或相邻")
					}
					for side := range 2 {
						count := 0
						for j := -a - 1; j < end; j++ {
							if r.Row(j).Line[side] != 0 {
								count++
							}
						}
						if r.LineCount(side, -a-1, end) != count {
							t.Fatal("折叠区间的原文行数错误")
						}
					}
				} else if pos, ok := v.Locate(a); !ok || pos != i || a >= r.Len() {
					t.Fatal("筛选后可见行反向定位错误")
				}
			}
		}
		if mask&15 == 0 && (len(r.Blocks) == 0) != (left == right) {
			t.Fatal("严格比较结论错误")
		}
	})
}

func TestMillionLines(t *testing.T) {
	const n = 1_000_001
	prefix := strings.Repeat("x\n", n-1)
	a, b := doc(t, prefix+"end"), doc(t, "added\n"+prefix+"end")
	r := Compare([2]*Document{a, b}, Rules{})
	if len(r.Blocks) != 1 || r.Blocks[0] != 0 || r.Counts[Add] != 1 || r.Len() != n+1 {
		t.Fatal("百万行插入统计错误")
	}
	for _, line := range []int{1, 255, 256, 257, 512, 513, n} {
		if r.RowFor(0, line) != line || r.RowFor(1, line+1) != line {
			t.Fatalf("偏移后的第 %d 行定位错误", line)
		}
	}
	if !reflect.DeepEqual(viewRows(r.View(2)), []int{0, 1, 2, 3, -5}) {
		t.Fatal("上下文折叠错误")
	}
	same := r.View(3)
	if len(r.runs) != 2 || len(same.folds) != 1 || same.Len() != n+1 || same.At(n) != n {
		t.Fatal("百万行相同内容应共用一个连续段，首行插入应单独折叠")
	}
	if hit := Find(b, "end", false, Hit{}, 1); hit.Line != n+1 {
		t.Fatal("未找到最后一行")
	}
}

func TestFoldBoundaries(t *testing.T) {
	r := cmp(t, "a\nb\nc\nd\ne\nf\ng\nh\ni\n", "a\nB\nc\nd\ne\nF\ng\nh\ni\n", Rules{})
	v := r.View(1)
	if got := viewRows(v); !reflect.DeepEqual(got, []int{-1, 1, -3, 5, -7}) {
		t.Fatal(got)
	}
	// 首尾隐藏行只有一个方向可选，中间等距时选择之前的差异。
	for a, want := range []int{1, 1, 1, 1, 3, 3, 3, 3, 3} {
		if idx, visible := v.Locate(a); idx != want || visible != (a == 1 || a == 5) {
			t.Fatalf("对齐行 %d 定位到 %d，可见 %t", a, idx, visible)
		}
	}
	if r.View(2).Len() != 9 || cmp(t, "a", "a", Rules{}).View(2).Len() != 0 || cmp(t, "a", "b", Rules{}).View(3).Len() != 0 {
		t.Fatal("上下文合并或空筛选错误")
	}
}

func TestOrderedAnchors(t *testing.T) {
	for _, tc := range []struct {
		a, b    []int32
		ordered bool
	}{
		{[]int32{1, 2, 3, 2}, []int32{2, 4, 3, 2}, true},
		{[]int32{1, 2, 3}, []int32{1, 3, 2}, false},
		{[]int32{1, 1, 2}, []int32{1, 2}, false},
		{[]int32{1, 1, 1, 1, 1, 1, 1, 1, 1, 2}, []int32{3, 1, 1, 1, 2}, true},
	} {
		got := slices.Clone(tc.a)
		ok := orderedAnchors(context.Background(), got, tc.b, 4)
		if ok != tc.ordered || !ok && !slices.Equal(got, tc.a) {
			t.Fatal("候选有歧义时必须在提交任何结果前回退")
		}
		anchors(context.Background(), tc.a, tc.b, 4)
		if ok && !slices.Equal(got, tc.a) {
			t.Fatal("同序匹配与通用算法结果不一致")
		}
	}
}

// 验证交叉候选的取舍顺序，尤其是 8 次与 9 次重复之间的策略切换。
func TestAnchorBacktrack(t *testing.T) {
	for _, tc := range []struct{ left, right, want []int32 }{
		{[]int32{1, 2, 3, 4}, []int32{2, 1, 4, 3}, []int32{0, 1, 0, 3}},
		{[]int32{1, 2, 1, 2, 3, 1}, []int32{2, 1, 2, 1, 1, 3}, []int32{0, 1, 2, 3, 0, 4}},
		{[]int32{1, 1, 1, 1, 1, 1, 1, 1, 2}, []int32{2, 1, 1, 1}, []int32{0, 0, 0, 0, 0, 2, 3, 4, 0}},
		{[]int32{1, 1, 1, 1, 1, 1, 1, 1, 1, 2}, []int32{2, 1, 1, 1}, []int32{2, 3, 4, 0, 0, 0, 0, 0, 0, 0}},
		{[]int32{1, 2, 3, 4, 1}, []int32{2, 4, 2, 3, 1, 4, 1}, []int32{0, 1, 4, 6, 7}},
		{[]int32{1, 2}, []int32{0, 0, 0}, []int32{0, 0}},
	} {
		anchors(context.Background(), tc.left, tc.right, 4)
		if !slices.Equal(tc.left, tc.want) {
			t.Fatalf("候选回溯得到 %v，预期 %v", tc.left, tc.want)
		}
	}
}

func TestLongLineIndex(t *testing.T) {
	line := strings.Repeat("a\t中🇨🇳👩🏾‍💻é", 4000)
	d := doc(t, line)
	idx := d.Long[1]
	if len(idx) < 3 {
		t.Fatal("未建立长行索引")
	}
	for _, p := range []int{0, 1, len(idx) / 2, len(idx) - 2, len(idx) - 1} {
		stop := idx[p]
		if !utf8.ValidString(line[:stop.Byte]) || stop.Column != Width(line[:stop.Byte]) || idx.At(stop.Column) != stop {
			t.Fatal("长行索引错误", p, stop, Width(line[:stop.Byte]), idx.At(stop.Column))
		}
	}
	if idx.Column(line, len(line)) != Width(line) {
		t.Fatal("行尾列位置错误")
	}
}
