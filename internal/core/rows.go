package core

import (
	"context"
	"slices"
	"sort"
	"strings"
)

// 根据连续锚点之间的空隙预留差异块和行段。两侧长度不同的修改块还会
// 附带一段单侧增删。被忽略的空白行可以继续按需扩容。
func (r *Result) reserveAlignment(ctx context.Context, matches []int32, right int) {
	x, y, blocks, extra := 0, 0, 0, 0
	gap := func(i, j int) {
		if i > x || j > y {
			blocks++
			if i > x && j > y && i-x != j-y {
				extra++
			}
		}
		x, y = i+1, j+1
	}
	for i, p := range matches {
		if stopped(ctx, i) {
			return
		}
		if p > 0 {
			gap(i, int(p)-1)
		}
	}
	gap(len(matches), right)
	r.runs = slices.Grow(r.runs, blocks*2+extra+1)
	r.Blocks = slices.Grow(r.Blocks, blocks)
}

// 同类且空位方向相同的连续行共用一条记录。end 和 lines 分别是截至段末的
// 对齐行数和两侧原文行数，均受每侧 50 MiB 原始字节上限约束。
type rowRun struct {
	end     int32
	lines   [2]int32
	present [2]bool
	kind    Kind
}

func (r *Result) appendRow(row Row) {
	present := [2]bool{row.Line[0] != 0, row.Line[1] != 0}
	var prev rowRun
	if n := len(r.runs); n != 0 {
		prev = r.runs[n-1]
		if prev.kind == row.Kind && prev.present == present {
			r.runs[n-1].end++
			for side, ok := range present {
				if ok {
					r.runs[n-1].lines[side] = row.Line[side]
				}
			}
			return
		}
	}
	for side, ok := range present {
		if !ok {
			row.Line[side] = prev.lines[side]
		}
	}
	r.runs = append(r.runs, rowRun{prev.end + 1, row.Line, present, row.Kind})
}

func (r *Result) Len() int {
	if len(r.runs) == 0 {
		return 0
	}
	return int(r.runs[len(r.runs)-1].end)
}

func (r *Result) runAt(i int) rowRun {
	return r.runs[sort.Search(len(r.runs), func(j int) bool { return int(r.runs[j].end) > i })]
}

// Row 按需恢复指定对齐行，空位的原始行号为零。
func (r *Result) Row(i int) Row {
	run := r.runAt(i)
	row := Row{Kind: run.kind}
	for side, ok := range run.present {
		if ok {
			row.Line[side] = run.lines[side] - (run.end - 1 - int32(i))
		}
	}
	return row
}

// RowFor 找到首次包含该原始行的段，跳过任意长度的对侧插入。
func (r *Result) RowFor(side, n int) int {
	if n <= 0 {
		return 0
	}
	i := sort.Search(len(r.runs), func(i int) bool { return int(r.runs[i].lines[side]) >= n })
	if i == len(r.runs) {
		return 0
	}
	run := r.runs[i]
	return int(run.end-run.lines[side]) + n - 1
}

// LineCount 统计半开区间内一侧实际存在的行，无需逐行跳过空位。
func (r *Result) LineCount(side, start, end int) int {
	before := func(pos int) int {
		if pos == 0 {
			return 0
		}
		run := r.runAt(pos - 1)
		count := int(run.lines[side])
		if run.present[side] {
			count -= int(run.end) - pos
		}
		return count
	}
	return before(end) - before(start)
}

// View 记录折叠区间。按类型筛选时额外保存命中块的全文序号位图。
type View struct {
	length   int
	folds    []fold
	mask     KindMask
	selected positions
	blocks   int
}

type fold struct {
	start, end, index int32
}

func (r *Result) View(mode int) View { return r.ViewContext(context.Background(), mode) }

const DefaultContextLines = 3

func (r *Result) ViewContext(ctx context.Context, mode int) View {
	return r.ViewWithLines(ctx, mode, DefaultContextLines)
}

// ViewWithLines 生成指定行数的上下文，取消后丢弃未完成的索引。
func (r *Result) ViewWithLines(ctx context.Context, mode, lines int) View {
	return r.FilteredView(ctx, mode, lines, 0)
}

// KindMask 为零时显示所有变更类型，非零时按类型并集选中对齐行。
type KindMask uint8

func (mask KindMask) Includes(k Kind) bool { return k != Same && (mask == 0 || mask&(1<<k) != 0) }

// FilteredView 合并隐藏区间并记录分类命中的块，未选中的变更不能作为相同行上下文重新出现。
func (r *Result) FilteredView(ctx context.Context, mode, lines int, mask KindMask) View {
	if ctx.Err() != nil {
		return View{}
	}
	n := r.Len()
	v := View{length: n, blocks: len(r.Blocks)}
	if mask != 0 && (mode == 1 || mode == 2) {
		v.mask = mask
		v.blocks = 0
	} else {
		mask = 0
	}
	if mode == 0 {
		return v
	}
	// 先合并相邻的隐藏段，再按设置保留差异两端的上下文。
	firstExcluded, lastExcluded := n, 0
	hide := func(start, end int) {
		if mode == 2 {
			if start > 0 {
				start = min(firstExcluded, start+lines)
			}
			if end < n {
				end = max(lastExcluded, end-lines)
			}
		}
		if start >= end {
			return
		}
		// 上下文模式可能合并大部分间隙，仅按实际需要分配。
		if v.folds == nil && mode != 2 {
			v.folds = make([]fold, 0, min(len(r.Blocks)+1, len(r.runs)/2+1))
		}
		index := start - (n - v.length)
		v.folds = append(v.folds, fold{int32(start), int32(end), int32(index)})
		v.length -= end - start - 1
	}
	start, prev := -1, 0
	block, lastSelected := -1, -1
	for i, run := range r.runs {
		if stopped(ctx, i) {
			return View{}
		}
		hidden := !mask.Includes(run.kind)
		if mask != 0 && !hidden {
			// 一个混合块可命中多种类型，目录和复制均只计一次。
			for block+1 < len(r.Blocks) && r.Blocks[block+1] <= prev {
				block++
			}
			if block != lastSelected {
				v.selected.add(block, v.blocks)
				v.blocks++
				lastSelected = block
			}
		}
		if mode == 3 {
			hidden = !hidden
		}
		if hidden && start < 0 {
			start = prev
			firstExcluded, lastExcluded = n, 0
		}
		if hidden && run.kind != Same {
			firstExcluded = min(firstExcluded, prev)
			lastExcluded = int(run.end)
		}
		if !hidden && start >= 0 {
			hide(start, prev)
			start = -1
		}
		prev = int(run.end)
	}
	if start == 0 {
		return View{mask: mask}
	}
	if start >= 0 {
		hide(start, n)
	}
	return v
}

func (v View) BlockCount() int { return v.blocks }
func (v View) BlockIndex(ordinal int) int {
	if v.mask == 0 {
		return ordinal
	}
	return v.selected.at(ordinal)
}
func (v View) BlockRank(index int) int {
	if v.mask == 0 {
		return index
	}
	return v.selected.rank(index)
}

func (v View) Len() int { return v.length }

// At 返回对齐行下标，负数 -start-1 表示从 start 开始的折叠区。
func (v View) At(i int) int {
	j := sort.Search(len(v.folds), func(j int) bool { return int(v.folds[j].index) > i })
	if j == 0 {
		return i
	}
	f := v.folds[j-1]
	if int(f.index) == i {
		return -int(f.start) - 1
	}
	return int(f.end) + i - int(f.index) - 1
}

// Locate 对隐藏目标返回最近可见行，等距时选前一行。
func (v View) Locate(a int) (int, bool) {
	if v.length == 0 {
		return 0, false
	}
	j := sort.Search(len(v.folds), func(j int) bool { return int(v.folds[j].start) > a })
	if j == 0 {
		return a, true
	}
	f := v.folds[j-1]
	i := int(f.index)
	if a >= int(f.end) {
		return i + 1 + a - int(f.end), true
	}
	if i > 0 && (i+1 == v.length || a-int(f.start)+1 <= int(f.end)-a) {
		return i - 1, false
	}
	return i + 1, false
}

// HasFold 判断闭区间内是否有被折叠的对齐行，包括只隐藏一行的情况。
func (v View) HasFold(start, end int) bool {
	i := sort.Search(len(v.folds), func(i int) bool { return int(v.folds[i].end) > start })
	return i < len(v.folds) && int(v.folds[i].start) <= end
}

// 分类目录沿用全文序号，Same 在目录入口代表全部分类。
func (r *Result) CategorySize(k Kind) int {
	if k == Same {
		return len(r.Blocks)
	}
	return r.categoryCounts[k]
}
func (r *Result) BlockIndex(k Kind, ordinal int) int {
	if k == Same {
		return ordinal
	}
	return r.categories[k].at(ordinal)
}

type BlockInfo struct {
	First, Last [2]int32
	Counts      [5]int
}

// 只读取目录当前页涉及的压缩行段。忽略的空白可以夹在修改行之间，不计入变更数。
func (r *Result) BlockInfo(index int) BlockInfo {
	return r.FilteredBlockInfo(context.Background(), index, 0)
}

func (r *Result) FilteredBlockInfo(ctx context.Context, index int, mask KindMask) BlockInfo {
	start := r.Blocks[index]
	limit := r.Len()
	if index+1 < len(r.Blocks) {
		limit = r.Blocks[index+1]
	}
	var info BlockInfo
	for j := sort.Search(len(r.runs), func(i int) bool { return int(r.runs[i].end) > start }); start < limit; j++ {
		if stopped(ctx, j) {
			return BlockInfo{}
		}
		run := r.runs[j]
		end := min(limit, int(run.end))
		if mask.Includes(run.kind) {
			info.Counts[run.kind] += end - start
			for side, present := range run.present {
				if !present {
					continue
				}
				if info.First[side] == 0 {
					info.First[side] = run.lines[side] - run.end + int32(start) + 1
				}
				info.Last[side] = run.lines[side] - run.end + int32(end)
			}
		}
		start = end
	}
	return info
}

// NextBlock 通过已有分类位图直接找相邻全文序号，混合块只跳转一次。
func (r *Result) NextBlock(mask KindMask, current, dir int) int {
	n := len(r.Blocks)
	if n == 0 {
		return -1
	}
	if current < 0 && dir < 0 {
		current = n
	}
	if mask == 0 {
		return (current + dir + n) % n
	}
	best, distance := -1, n+1
	for k := Edit; k <= End; k++ {
		size := r.CategorySize(k)
		if !mask.Includes(k) || size == 0 {
			continue
		}
		var ordinal int
		if dir > 0 {
			ordinal = r.categories[k].rank(current+1) % size
		} else {
			ordinal = (r.categories[k].rank(current) + size - 1) % size
		}
		index := r.BlockIndex(k, ordinal)
		delta := (index - current) * dir
		if delta <= 0 {
			delta += n
		}
		if delta < distance {
			best, distance = index, delta
		}
	}
	return best
}

// BlockTarget 在混合块中跳过被筛掉的开头，仍保留原块序号。
func (r *Result) BlockTarget(index int, mask KindMask) int {
	start := r.Blocks[index]
	if mask == 0 {
		return start
	}
	limit := r.Len()
	if index+1 < len(r.Blocks) {
		limit = r.Blocks[index+1]
	}
	for start < limit {
		run := r.runAt(start)
		if mask.Includes(run.kind) {
			return start
		}
		start = int(run.end)
	}
	return -1
}

// ChangedText 按行段复制所选变更，保留原始行尾，跳过相同、被忽略的空白行及对侧空位。
func (r *Result) ChangedText(ctx context.Context, d *Document, side int, mask KindMask) string {
	var b strings.Builder
	start := 0
	for j, run := range r.runs {
		if stopped(ctx, j) {
			return ""
		}
		end := int(run.lines[side])
		if end > start && mask.Includes(run.kind) {
			text := d.Text[d.lineStart(start+1):d.lineStart(end+1)]
			for len(text) > 0 {
				if ctx.Err() != nil {
					return ""
				}
				n := min(len(text), 64<<10)
				b.WriteString(text[:n])
				text = text[n:]
			}
		}
		start = end
	}
	return b.String()
}
