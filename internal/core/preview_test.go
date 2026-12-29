package core

import (
	"context"
	"reflect"
	"testing"
)

func TestVisibleChanges(t *testing.T) {
	for _, tc := range []struct {
		name, left, right string
		rules             Rules
		top, bottom       int
		want              PreviewMarks
	}{
		{"多行替换", "h\na\nb\nt\n", "h\nc\nd\nt\n", Rules{}, 0, 4, PreviewMarks{{2: Edit, 3: Edit}, {2: Edit, 3: Edit}}},
		{"新增后继续修改", "h\nm\nx\nt\n", "h\na\nb\nm\ny\nt\n", Rules{}, 0, 6, PreviewMarks{{3: Edit}, {2: Add, 3: Add, 5: Edit}}},
		{"连续删除", "h\na\nb\nt\n", "h\nt\n", Rules{}, 0, 4, PreviewMarks{{2: Remove, 3: Remove}, nil}},
		{"替换并删除", "h\na\nb\nt\n", "h\nx\nt\n", Rules{}, 0, 4, PreviewMarks{{2: Edit, 3: Remove}, {2: Edit}}},
		{"行尾", "h\na\nb\nt\n", "h\na\rb\r\nt\n", Rules{}, 0, 4, PreviewMarks{{2: End, 3: End}, {2: End, 3: End}}},
		{"忽略规则", "Head\n \na\n尾\n", "head\r\nb\r\n尾 \r\n", Rules{true, true, true, true}, 0, 4, PreviewMarks{{3: Edit}, {2: Edit}}},
		{"完全忽略", " A\n\t\nz\r", "a\nz\n", Rules{true, true, true, true}, 0, 3, PreviewMarks{}},
		{"空文件", "", "a\nb", Rules{}, 0, 2, PreviewMarks{nil, {1: Add, 2: Add}}},
		{"视口外另有修改", "x\nh\na\nt\nb\n", "y\nh\nc\nt\nd\n", Rules{}, 1, 4, PreviewMarks{{3: Edit}, {3: Edit}}},
		{"上边界不完整", "h\na\nb\nt\n", "h\nx\ny\nt\n", Rules{}, 1, 4, PreviewMarks{}},
		{"下边界不完整", "h\na\nb\nt\n", "h\nt\n", Rules{}, 0, 3, PreviewMarks{}},
		{"重复锚点", "h\na\nh\n", "h\nb\nh\n", Rules{}, 0, 3, PreviewMarks{}},
		{"交叉锚点", "h\na\nt\n", "t\nb\nh\n", Rules{}, 0, 3, PreviewMarks{}},
		{"跨视口配对", "h\na\nt\nx\n", "h\nb\nt\na\n", Rules{}, 0, 3, PreviewMarks{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := [2]*Document{doc(t, tc.left), doc(t, tc.right)}
			got := Preview(context.Background(), d, tc.rules, tc.top, tc.bottom)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("预览 %v，预期 %v", got, tc.want)
			}
			checkPreview(t, got, Compare(d, tc.rules), tc.top, tc.bottom)
		})
	}
}

func checkPreview(t *testing.T, marks PreviewMarks, r *Result, top, bottom int) {
	t.Helper()
	for side, lines := range marks {
		for n, k := range lines {
			row := r.Row(r.RowFor(side, n))
			if n <= top || n > bottom || row.Line[side] != int32(n) || row.Kind != k || k == Same {
				t.Fatalf("侧 %d 行 %d 预览 %d 与最终行 %v 不一致", side, n, k, row)
			}
		}
	}
}
