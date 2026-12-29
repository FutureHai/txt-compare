package core

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func doc(t *testing.T, s string) *Document {
	t.Helper()
	d := new(Document)
	if e := d.decode(s, ""); e != nil {
		t.Fatal(e)
	}
	return d
}
func cmp(t *testing.T, a, b string, r Rules) *Result {
	return Compare([2]*Document{doc(t, a), doc(t, b)}, r)
}
func TestPhysical(t *testing.T) {
	for _, v := range []struct {
		input string
		n     int
		eol   string
	}{{"", 0, ""}, {"a", 1, ""}, {"a\n", 1, "\n"}, {"a\n\n", 2, "\n"}, {"a\rb\r\nc", 3, ""}} {
		d := doc(t, v.input)
		_, x := d.Line(d.Count())
		if d.Count() != v.n || x != v.eol {
			t.Fatal(v)
		}
	}
}
func TestCompare(t *testing.T) {
	for i, v := range []struct {
		a, b                        string
		r                           Rules
		blocks, edit, add, del, end int
	}{
		{"", "", Rules{}, 0, 0, 0, 0, 0}, {"a", "a\n", Rules{3: true}, 1, 0, 0, 0, 1},
		{"a\n\n", "a\n", Rules{}, 1, 0, 0, 1, 0}, {"a\n\n", "a\n", Rules{2: true}, 0, 0, 0, 0, 0},
		{"a\r\nb\r\n", "a\nb\n", Rules{}, 1, 0, 0, 0, 2}, {"a\rb\r", "a\nb\n", Rules{3: true}, 0, 0, 0, 0, 0},
		{" \tStraße　", "STRASSE", Rules{true, true, false, false}, 0, 0, 0, 0, 0}, {" \tStraße　", "STRASSE", Rules{0: true}, 1, 1, 0, 0, 0},
		{"a b\n", "ab\n", Rules{true, true, true, true}, 1, 1, 0, 0, 0},
		{"a\n　\n中\n", "a\n中\n", Rules{2: true}, 0, 0, 0, 0, 0},
		{"a\n \n", "a", Rules{2: true, 3: true}, 1, 0, 0, 0, 1},
		{"é", "é", Rules{}, 1, 1, 0, 0, 0},
		{"head\nold-1\nold-2\ntail\n", "head\nnew-1\ntail\n", Rules{}, 1, 1, 0, 1, 0},
		{"a", "b\nc\nd", Rules{}, 1, 1, 2, 0, 0},
	} {
		r := cmp(t, v.a, v.b, v.r)
		if len(r.Blocks) != v.blocks || r.Counts[1] != v.edit || r.Counts[2] != v.add || r.Counts[3] != v.del || r.Counts[4] != v.end {
			t.Errorf("%d: %#v", i, r)
		}
		rev := cmp(t, v.b, v.a, v.r)
		if rev.Counts[Add] != r.Counts[Remove] || rev.Counts[Remove] != r.Counts[Add] {
			t.Errorf("swap %d", i)
		}
	}
}
func viewRows(v View) []int {
	out := make([]int, v.Len())
	for i := range out {
		out[i] = v.At(i)
	}
	return out
}

func TestFilters(t *testing.T) {
	a := strings.Split("abcdefghijklmnop", "")
	b := append([]string(nil), a...)
	b[3] = "D"
	b[7] = "H"
	r := cmp(t, strings.Join(a, "\n"), strings.Join(b, "\n"), Rules{})
	if !reflect.DeepEqual(viewRows(r.View(2)), []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, -12}) || !reflect.DeepEqual(viewRows(r.View(1)), []int{-1, 3, -5, 7, -9}) {
		t.Fatal(viewRows(r.View(2)), viewRows(r.View(1)))
	}
	r = cmp(t, "a\nx\n \nb\n", "a\nb\n", Rules{2: true})
	if !reflect.DeepEqual(viewRows(r.View(1)), []int{-1, 1, -3}) || r.Row(2).Kind != Same || r.Row(3).Line != [2]int32{4, 2} {
		t.Fatal(r)
	}
	for _, a := range []string{"a\na\nb\na\n", "b\na\na\nb\n", strings.Repeat("x\ny\n", 100)} {
		d := [2]*Document{doc(t, a), doc(t, "b\na\na\nc\n")}
		r = Compare(d, Rules{})
		var count [2]int32
		for i := range r.Len() {
			row := r.Row(i)
			for side, n := range row.Line {
				if n > 0 {
					count[side]++
					if n != count[side] {
						t.Fatal("乱序")
					}
				}
			}
		}
		for s, c := range count {
			if int(c) != d[s].Count() {
				t.Fatal("缺行")
			}
		}
	}
}
func TestDecode(t *testing.T) {
	for _, v := range []struct {
		b, mode, want string
		bom, fail     bool
	}{
		{"\xef\xbb\xbf文", "", "文", true, false}, {"\xff\xfeA\x00", "", "A", true, false}, {"\xfe\xff\x00A", "", "A", true, false},
		{"\x00A", "UTF-16 BE", "A", false, false}, {"A\x00", "UTF-16 LE", "A", false, false},
		{"\xff", "", "", false, true}, {"\xff\xfe\x00\xd8", "", "", true, true}, {"\x00", "", "", false, true}, {"�", "", "�", false, false},
		{"\xff", "UTF-8", "", false, true}, {"\x81", "Big5", "", false, true}, {"A", "UTF-16 LE", "", false, true},
	} {
		d := new(Document)
		e := d.decode(v.b, v.mode)
		if (e != nil) != v.fail || e == nil && (d.Text != v.want || d.BOM != v.bom) {
			t.Error(v, e)
		}
	}
	for name, enc := range map[string]encoding.Encoding{"Big5": traditionalchinese.Big5, "GB18030": simplifiedchinese.GB18030, "Windows-1252": charmap.Windows1252} {
		s := "中文"
		if name == "Windows-1252" {
			s = "é€"
		}
		buf, e := enc.NewEncoder().String(s)
		if e != nil {
			t.Fatal(e)
		}
		d := new(Document)
		if e := d.decode(buf, name); e != nil || d.Text != s {
			t.Fatal(name, e)
		}
	}
}
func TestStreamedSnapshots(t *testing.T) {
	// 使多字节字符跨过读取和解码的缓冲区边界。
	body := strings.Repeat("a", 32767) + "中文\r\n尾行"
	gb, err := simplifiedchinese.GB18030.NewEncoder().String(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ raw, mode, want string }{
		{"\xef\xbb\xbf" + body, "", body},
		{gb, "GB18030", body},
		{"\xff\xfe\x3d\xd8\x00\xde", "", "😀"},
		{"\xfe\xff\xd8\x3d\xde\x00", "", "😀"},
	} {
		path := filepath.Join(t.TempDir(), "sample")
		if err := os.WriteFile(path, []byte(tc.raw), 0600); err != nil {
			t.Fatal(err)
		}
		d, err := Read(path, tc.mode, nil)
		if err != nil || d.Text != tc.want || d.hash != sha256.Sum256([]byte(tc.raw)) || !d.Fresh(path) {
			t.Fatalf("读取后正文或原始指纹不符 %v", err)
		}
		if _, err = Read(path, tc.mode, d); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "中文 样本")
	write := func(s string) {
		if e := os.WriteFile(path, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
	}
	write("old")
	d, e := Read(path, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	write("new")
	if e = os.Chtimes(path, d.stamp.ModTime(), d.stamp.ModTime()); e != nil {
		t.Fatal(e)
	}
	if d.Fresh(path) {
		t.Fatal("等长改写漏报")
	}
	if _, e = Read(path, "", d); e == nil {
		t.Fatal("旧预览不能确认")
	}
	if e = os.Remove(path); e != nil {
		t.Fatal(e)
	}
	if d.Fresh(path) {
		t.Fatal("删除漏报")
	}
	if _, e = Read(path, "", nil); e == nil || errors.Is(e, os.ErrNotExist) {
		t.Fatal("未转换文件错误")
	}
}
func TestFindInline(t *testing.T) {
	d := doc(t, "Alpha alpha\nStraße")
	h := Find(d, "alpha", true, Hit{}, 1)
	if h.Start != 0 || Find(d, "alpha", true, h, 1).Start != 6 || Find(d, "alpha", false, Hit{}, -1).Start != 6 {
		t.Fatal(h)
	}
	if h = Find(d, "SS", true, Hit{}, 1); h.Line != 2 || h.Start != 4 || h.Stop != 6 {
		t.Fatal(h)
	}
	for _, s := range []string{"甲", "é", "👩🏾‍💻", "🇨🇳"} {
		z := Inline("中"+s, "中乙", Rules{})
		if !reflect.DeepEqual(z[0], []Span{{3, len(s) + 3}}) {
			t.Fatal(z)
		}
	}
	z := Inline(" Straße甲　", "STRASSE乙", Rules{0: true, 1: true})
	if z[0][0].Start != 8 || z[0][0].Stop != 11 {
		t.Fatal(z)
	}
}
func TestPreview(t *testing.T) {
	d := [2]*Document{doc(t, "head\nold\ntail\n"), doc(t, "head\nnew\ntail\n")}
	if Preview(context.Background(), d, Rules{}, 0, 3)[0][2] != Edit || !Preview(context.Background(), d, Rules{}, 0, 2).Empty() {
		t.Fatal("预览边界")
	}
}
func TestLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample")
	for _, n := range []int{Limit - 1, Limit, Limit + 1} {
		if err := os.WriteFile(path, []byte(strings.Repeat("x", n)), 0600); err != nil {
			t.Fatal(err)
		}
		d, e := Read(path, "", nil)
		if n <= Limit && (e != nil || d == nil || len(d.Text) != n) {
			t.Fatal(n, e)
		}
		if n > Limit && (d != nil || e == nil || !strings.Contains(e.Error(), fmt.Sprint(n)) || !strings.Contains(e.Error(), "50 MiB")) {
			t.Fatalf("超限时应拒绝快照并提示实际字节数与上限，得到 %v", e)
		}
	}
}

func TestRepeatedSeparatorsAreNotEndings(t *testing.T) {
	var a, b strings.Builder
	for i := range 40 {
		fmt.Fprintf(&a, "section %d\n---\n\n", i)
		if i == 1 {
			b.WriteString("inserted\n---\n\n")
		}
		fmt.Fprintf(&b, "section %d\n---\n\n", i)
	}
	a.WriteString("old\n")
	b.WriteString("new\n")
	for _, rules := range []Rules{{}, {3: true}} {
		r := cmp(t, a.String(), b.String(), rules)
		if r.Counts[End] != 0 || r.Counts[Edit] != 1 || r.Counts[Add] != 3 || len(r.Blocks) != 2 {
			t.Fatalf("unexpected changes %v blocks %d", r.Counts, len(r.Blocks))
		}
	}
}

func TestPhase7DirectoryRanges(t *testing.T) {
	r := cmp(t, "one\n\ntwo\nthree\nanchor\nsame\r\n", "new\nother\nanchor\nsame\n", Rules{2: true})
	if len(r.Blocks) != 2 || r.CategorySize(Edit) != 1 || r.CategorySize(Remove) != 1 || r.CategorySize(End) != 1 || r.BlockIndex(Remove, 0) != 0 || r.BlockIndex(End, 0) != 1 {
		t.Fatal("删除与换行分类错误", r.Blocks, r.Counts)
	}
	a, b := r.BlockInfo(0), r.BlockInfo(1)
	if a.First != [2]int32{1, 1} || a.Last != [2]int32{4, 2} || a.Counts[Edit] != 2 || a.Counts[Remove] != 1 || b.First != [2]int32{6, 4} || b.Counts[End] != 1 {
		t.Fatal("忽略行不得计入变更，范围仍使用物理行号", a, b)
	}
	var left, right strings.Builder
	for i := 0; i < 1100; i++ {
		fmt.Fprintf(&left, "%d\nold\n", i)
		fmt.Fprintf(&right, "%d\nnew\n", i)
		if i%7 == 0 {
			left.WriteString("removed\n")
		}
	}
	r = cmp(t, left.String(), right.String(), Rules{})
	if r.CategorySize(Edit) != 1100 || r.CategorySize(Remove) != 158 {
		t.Fatal("高密度目录数量错误")
	}
	for i := 0; i < 158; i++ {
		if r.BlockIndex(Remove, i) != i*7 {
			t.Fatal("稀疏目录跨页定位错误", i)
		}
	}
}
