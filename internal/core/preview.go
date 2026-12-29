package core

import "context"

// PreviewMarks 按侧别和原始行号保存行级标记。预览期间不插入对齐空位。
type PreviewMarks [2]map[int]Kind

func (m PreviewMarks) Empty() bool { return len(m[0])+len(m[1]) == 0 }

type boundary struct {
	left, right int
	shared      int // 截至此处，右侧能在左侧匹配的有效行数
}

// Preview 仅展示由文件边界或全局唯一、无交叉的可见公共行夹住的变更。
// 若两个边界之间仍有其他公共行，留给全文算法决定配对。
func Preview(ctx context.Context, d [2]*Document, r Rules, top, bottom int) PreviewMarks {
	var marks PreviewMarks
	a, b := d[0].Count(), d[1].Count()
	if ctx.Err() != nil || top >= bottom || max(a, b) > 1_000_000 || max(d[0].Size, d[1].Size) >= 10<<20 {
		return marks
	}
	if d[0].Text == d[1].Text {
		return marks
	}
	type extent struct{ first, last int32 }
	positions := make(map[string]extent)
	for n := 1; n <= a; n++ {
		if stopped(ctx, n) {
			return PreviewMarks{}
		}
		if r.skip(d[0], n) {
			continue
		}
		k := r.lineKey(d[0], n)
		p := positions[k]
		if p.first == 0 {
			p.first = int32(n)
		}
		p.last = int32(n)
		positions[k] = p
	}
	var bounds []boundary
	if top == 0 {
		bounds = append(bounds, boundary{})
	}
	shared, furthest := 0, int32(0)
	for n := 1; n <= b; n++ {
		if stopped(ctx, n) {
			return PreviewMarks{}
		}
		if r.skip(d[1], n) {
			continue
		}
		p := positions[r.lineKey(d[1], n)]
		if p.first == 0 {
			continue
		}
		shared++
		// 后续匹配若能回到某锚点或其左方，该锚点重复或有交叉。
		for len(bounds) > 0 && bounds[len(bounds)-1].left >= int(p.first) {
			bounds = bounds[:len(bounds)-1]
		}
		x := int(p.first)
		if p.first == p.last && p.first > furthest && x > top && x <= bottom && n > top && n <= bottom {
			bounds = append(bounds, boundary{x, n, shared})
		}
		furthest = max(furthest, p.last)
	}
	if max(a, b) <= bottom {
		bounds = append(bounds, boundary{a + 1, b + 1, shared + 1})
	}
	for i := 1; i < len(bounds); i++ {
		if ctx.Err() != nil {
			return PreviewMarks{}
		}
		start, end := bounds[i-1], bounds[i]
		if end.shared != start.shared+1 {
			continue
		}
		first := [2]int{start.left + 1, start.right + 1}
		var lines [2][]int32
		for side, limit := range [2]int{end.left, end.right} {
			for n := first[side]; n < limit; n++ {
				if stopped(ctx, n) {
					return PreviewMarks{}
				}
				if !r.skip(d[side], n) {
					lines[side] = append(lines[side], int32(n))
				}
			}
		}
		x, y := len(lines[0]), len(lines[1])
		line := func(side, i int) int32 { return lines[side][i] }
		endings := onlyEndings(ctx, d, r, line, 0, 0, x, y)
		for side, nums := range lines {
			for j, n := range nums {
				if stopped(ctx, j) {
					return PreviewMarks{}
				}
				if marks[side] == nil {
					marks[side] = make(map[int]Kind)
				}
				marks[side][int(n)] = changeKind(j < x, j < y, endings)
			}
		}
	}
	return marks
}
