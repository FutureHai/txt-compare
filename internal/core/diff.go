package core

import (
	"context"
	"golang.org/x/text/cases"
	"strings"
)

type Rules [4]bool
type Kind uint8

const (
	Same Kind = iota
	Edit
	Add
	Remove
	End
)

type Row struct {
	Line [2]int32
	Kind Kind
}
type Result struct {
	categories     [5]positions
	categoryCounts [5]int
	runs           []rowRun
	Blocks         []int
	Counts         [5]int
	Meta           bool
}
type key struct{ body, eol string }

func (r Rules) key(d *Document, n int) key {
	b, e := d.Line(n)
	if r[1] {
		b = strings.TrimSpace(b)
	}
	if r[0] {
		b = cases.Fold().String(b)
	}
	if r[3] && e != "" {
		e = "\n"
	}
	return key{b, e}
}

// 正文不含 CR 或 LF，拼上结束符能唯一标识比较键。严格模式直接引用原文。
func (r Rules) lineKey(d *Document, n int) string {
	if !r[0] && !r[1] && !r[3] {
		return d.rawLine(n)
	}
	k := r.key(d, n)
	return k.body + k.eol
}

func (r Rules) skip(d *Document, n int) bool {
	if !r[2] {
		return false
	}
	body, _ := d.Line(n)
	return strings.TrimSpace(body) == ""
}

// 每 512 行检查一次，避免在每个短行上获取上下文锁。
func stopped(ctx context.Context, i int) bool { return i&511 == 0 && ctx.Err() != nil }

// 预览与全文按整块判定行尾差异，混合正文变更按普通修改处理。
func onlyEndings(ctx context.Context, d [2]*Document, r Rules, line func(int, int) int32, x, y, i, j int) bool {
	if i-x != j-y {
		return false
	}
	for u, v := x, y; u < i; u, v = u+1, v+1 {
		if stopped(ctx, u) {
			return false
		}
		a, b := r.key(d[0], int(line(0, u))), r.key(d[1], int(line(1, v)))
		if a.body != b.body || a.eol == b.eol {
			return false
		}
	}
	return true
}
func changeKind(left, right, endings bool) Kind {
	switch {
	case !left:
		return Add
	case !right:
		return Remove
	case endings:
		return End
	default:
		return Edit
	}
}

func Compare(d [2]*Document, r Rules) *Result {
	return CompareContext(context.Background(), d, r)
}

// CompareContext 被取消时返回 nil，不暴露未完成的行段和统计。
func CompareContext(ctx context.Context, d [2]*Document, r Rules) *Result {
	if ctx.Err() != nil {
		return nil
	}
	result := &Result{Meta: d[0].Encoding != d[1].Encoding || d[0].BOM != d[1].BOM}
	// 只有跳过空白行时，比较序号才可能偏离原始行号。
	count := [2]int{d[0].Count(), d[1].Count()}
	var nums [2][]int32
	if r[2] {
		for side, doc := range d {
			nums[side] = make([]int32, 0, doc.Count())
			for n := 1; n <= doc.Count(); n++ {
				if stopped(ctx, n) {
					return nil
				}
				if !r.skip(doc, n) {
					nums[side] = append(nums[side], int32(n))
				}
			}
			count[side] = len(nums[side])
		}
	}
	line := func(side, n int) int32 {
		if r[2] {
			return nums[side][n]
		}
		return int32(n + 1)
	}
	match := func(i, j int) bool {
		return r.key(d[0], int(line(0, i))) == r.key(d[1], int(line(1, j)))
	}
	last := [2]int32{}
	emit := func(x, y int32, k Kind) {
		// 把跳过的空白行放回原始顺序，另一侧没有对应行时保留空位。
		for x > last[0]+1 || y > last[1]+1 {
			if stopped(ctx, result.Len()) {
				return
			}
			var blank Row
			for s, n := range [2]int32{x, y} {
				if n > last[s]+1 {
					last[s]++
					blank.Line[s] = last[s]
				}
			}
			result.appendRow(blank)
		}
		if x > 0 {
			last[0] = x
		}
		if y > 0 {
			last[1] = y
		}
		result.appendRow(Row{[2]int32{x, y}, k})
		result.Counts[k]++
	}
	x, y := 0, 0
	changes := func(i, j int) {
		if x == i && y == j {
			return
		}
		endings := onlyEndings(ctx, d, r, line, x, y, i, j)
		first := true
		previous := Same
		for x < i || y < j {
			if stopped(ctx, result.Len()) {
				return
			}
			var l, h int32
			if x < i {
				l = line(0, x)
				x++
			}
			if y < j {
				h = line(1, y)
				y++
			}
			k := changeKind(l != 0, h != 0, endings)
			if k == End && (l != last[0]+1 || h != last[1]+1) {
				first = true
			}
			emit(l, h, k)
			if first {
				result.Blocks = append(result.Blocks, result.Len()-1)
				previous = Same
				first = false
			}
			// 一块先配对修改，再出现至多一种单侧变更，混合块可由两个分类定位。
			if previous != k {
				result.categories[k].add(len(result.Blocks)-1, result.categoryCounts[k])
				result.categoryCounts[k]++
				previous = k
			}
		}
	}
	equal := func() { emit(line(0, x), line(1, y), Same); x++; y++ }
	// 高频重复行只保留有限候选。锚点之间仍可能有相同行，先补齐它们，再按连续变更块分类。
	gap := func(i, j int) {
		for x < i && y < j && match(x, y) {
			if stopped(ctx, x) {
				return
			}
			equal()
		}
		end := i
		for i > x && j > y && match(i-1, j-1) {
			if stopped(ctx, i) {
				return
			}
			i--
			j--
		}
		for u, v := x, y; u < i && v < j; u, v = u+1, v+1 {
			if stopped(ctx, u) {
				return
			}
			if match(u, v) {
				changes(u, v)
				equal()
			}
		}
		changes(i, j)
		for x < end {
			if stopped(ctx, x) {
				return
			}
			equal()
		}
	}
	for x < count[0] && y < count[1] && match(x, y) {
		if stopped(ctx, x) {
			return nil
		}
		equal()
	}
	i, j := count[0], count[1]
	for i > x && j > y && match(i-1, j-1) {
		if stopped(ctx, i) {
			return nil
		}
		i--
		j--
	}
	if x < i && y < j {
		start := x
		matches := middleAnchors(ctx, d, r, line, start, i, j)
		if ctx.Err() != nil {
			return nil
		}
		result.reserveAlignment(ctx, matches, j-start)
		for u, pos := range matches {
			if stopped(ctx, u) {
				return nil
			}
			if pos != 0 {
				if x != start+u || y != start+int(pos)-1 {
					gap(start+u, start+int(pos)-1)
					if ctx.Err() != nil {
						return nil
					}
				}
				equal()
			}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	gap(i, j)
	if ctx.Err() != nil {
		return nil
	}
	for x < count[0] {
		if stopped(ctx, x) {
			return nil
		}
		equal()
	}
	for last[0] < int32(d[0].Count()) || last[1] < int32(d[1].Count()) {
		if stopped(ctx, result.Len()) {
			return nil
		}
		var z Row
		for s := range 2 {
			if last[s] < int32(d[s].Count()) {
				last[s]++
				z.Line[s] = last[s]
			}
		}
		result.appendRow(z)
	}
	if ctx.Err() != nil {
		return nil
	}
	return result
}
