package core

import (
	"context"
	"sort"
)

const maxCandidates = 8

// 同序的公共行能全部配对时，不必为每行保留候选链。先验证整段，
// 再把右侧位置（从 1 开始）写回左侧编号数组；有交叉或配对歧义时回到通用算法。
func orderedAnchors(ctx context.Context, a, b []int32, keys int) bool {
	return orderedMatches(ctx, a, b, keys, false)
}
func orderedMatches(ctx context.Context, a, b []int32, keys int, omitRepeats bool) bool {
	left, right := make([]int32, keys+1), make([]int32, keys+1)
	for i, k := range a {
		if stopped(ctx, i) {
			return false
		}
		left[k]++
	}
	for i, k := range b {
		if stopped(ctx, i) {
			return false
		}
		right[k]++
	}
	hasRare, shifted := false, false
	for k, x := range left {
		if stopped(ctx, k) {
			return false
		}
		y := right[k]
		// 少量重复行有多种候选，数量不同时不能直接选最早的配对。
		if x != y && min(x, y) > 0 && max(x, y) <= maxCandidates {
			return false
		}
		common := min(x, y)
		if max(x, y) > maxCandidates {
			shifted = shifted || common > 0 && x != y
			if omitRepeats {
				common = 0
			}
		} else if common > 0 {
			hasRare = true
		}
		left[k], right[k] = common, common
	}
	for pass, remaining := range [2][]int32{left, right} {
		j := 0
		for i, k := range a {
			if stopped(ctx, i) {
				return false
			}
			if remaining[k] == 0 {
				if pass == 1 {
					a[i] = 0
				}
				continue
			}
			// k 仍有配额，右侧必有尚未访问的 k。
			for remaining[b[j]] == 0 {
				if stopped(ctx, j) {
					return false
				}
				j++
			}
			if b[j] != k {
				// 插入一段后，高频分隔行可能错位。先用仍然同序的低频行定位，段内再补齐相同行。
				if !omitRepeats && shifted && hasRare {
					return orderedMatches(ctx, a, b, keys, true)
				}
				return false
			}
			if pass == 1 {
				a[i] = int32(j + 1)
			}
			remaining[k]--
			j++
		}
	}
	return true
}

// 每个编号只保留两侧计数和右侧链头。链中位置从 1 起算，0 表示结束。
type occurrences struct {
	left, right, head int32
}

// candidates 复用两侧编号数组。a[i] 指向该行的候选链，b[y-1] 指向
// 下一个右侧位置。少量重复行共享链，超过阈值时只配对同序的第 n 次出现。
func candidates(ctx context.Context, a, b []int32, keys int) int {
	index := make([]occurrences, keys+1)
	for i, k := range a {
		if stopped(ctx, i) {
			return 0
		}
		index[k].left++
	}
	for j := len(b) - 1; j >= 0; j-- {
		if stopped(ctx, j) {
			return 0
		}
		p := &index[b[j]]
		p.right++
		b[j] = p.head
		p.head = int32(j + 1)
	}
	total := 0
	for i, k := range a {
		if stopped(ctx, i) {
			return 0
		}
		p := &index[k]
		a[i] = p.head
		if p.head == 0 {
			continue
		}
		if p.left > maxCandidates || p.right > maxCandidates {
			y := p.head
			p.head = b[y-1]
			b[y-1] = 0
			total++
		} else {
			total += int(p.right)
		}
	}
	return total
}

// anchors 计算最长递增子序列。每个候选仅记录它更新的序列长度，
// 回溯时逆序取该长度最后一次更新，等价于沿前驱链回溯。
func anchors(ctx context.Context, a, b []int32, keys int) {
	total := candidates(ctx, a, b, keys)
	if ctx.Err() != nil {
		return
	}
	ranks := make([]int32, 0, total)
	tails := make([]int32, 0, min(len(a), len(b), total))
	for i, head := range a {
		if stopped(ctx, i) {
			return
		}
		var positions [maxCandidates]int32
		n := 0
		for y := head; y != 0; y = b[y-1] {
			positions[n] = y
			n++
		}
		// 同一左行的右侧候选按降序处理，避免重复使用这一行。
		for j := n - 1; j >= 0; j-- {
			y := positions[j]
			at := sort.Search(len(tails), func(i int) bool { return tails[i] >= y })
			if at == len(tails) {
				tails = append(tails, y)
			} else {
				tails[at] = y
			}
			ranks = append(ranks, int32(at+1))
		}
	}
	want := int32(len(tails))
	cursor := len(ranks)
	for i := len(a) - 1; i >= 0; i-- {
		if stopped(ctx, i) {
			return
		}
		head := a[i]
		a[i] = 0
		for y := head; y != 0; y = b[y-1] {
			cursor--
			if ranks[cursor] == want {
				a[i] = y
				want--
			}
		}
	}
}

// 右侧独有行不可能成为锚点，统一使用保留编号 0。
func middleAnchors(ctx context.Context, d [2]*Document, rules Rules, line func(int, int) int32, start, i, j int) []int32 {
	dict := map[string]int32{}
	var ids [2][]int32
	for side, end := range [2]int{i, j} {
		doc := d[side]
		ids[side] = make([]int32, end-start)
		for n := range ids[side] {
			if stopped(ctx, n) {
				return nil
			}
			num := int(line(side, n+start))
			text := rules.lineKey(doc, num)
			id := dict[text]
			if side == 0 && id == 0 {
				id = int32(len(dict) + 1)
				dict[text] = id
			}
			ids[side][n] = id
		}
	}
	a, b := ids[0], ids[1]
	if !orderedAnchors(ctx, a, b, len(dict)) && ctx.Err() == nil {
		anchors(ctx, a, b, len(dict))
	}
	return a
}
