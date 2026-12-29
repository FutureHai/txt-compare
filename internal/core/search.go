package core

import (
	"context"
	"math/bits"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/cases"
)

// 每个有命中的 512 字节区间只存一组位图。高频单字符无需为每个命中保存行号和区间。
type hitPage struct {
	base, before int32
	words        [8]uint64
}
type positions []hitPage

func (p *positions) add(pos, before int) {
	base := int32(pos &^ 511)
	if len(*p) == 0 || (*p)[len(*p)-1].base != base {
		*p = append(*p, hitPage{base: base, before: int32(before)})
	}
	(*p)[len(*p)-1].words[pos%512/64] |= 1 << uint(pos%64)
}

// rank 统计 pos 之前的命中数，at 按从零开始的序号反查原文字节位置。
func (p positions) rank(pos int) int {
	i := sort.Search(len(p), func(i int) bool { return int(p[i].base) >= pos })
	if i == 0 {
		return 0
	}
	page := &p[i-1]
	n := int(page.before)
	left := min(512, pos-int(page.base))
	for j := 0; left > 0; j++ {
		n += bits.OnesCount64(page.words[j] & ((uint64(1) << min(64, left)) - 1))
		left -= 64
	}
	return n
}
func (p positions) at(n int) int {
	i := sort.Search(len(p), func(i int) bool { return int(p[i].before) > n }) - 1
	page := &p[i]
	n -= int(page.before)
	for j, w := range page.words {
		count := bits.OnesCount64(w)
		if n < count {
			for ; n > 0; n-- {
				w &= w - 1
			}
			return int(page.base) + j*64 + bits.TrailingZeros64(w)
		}
		n -= count
	}
	panic("查找序号超出范围")
}

type Matches struct {
	options          SearchOptions
	runIndex, runEnd int
	changed          bool
	doc              *Document
	starts, ends     positions
	count, size      int
}

func (m *Matches) Len() int { return m.count }
func (m *Matches) add(start, stop int) {
	m.starts.add(start, m.count)
	if m.size == 0 {
		m.ends.add(stop-1, m.count)
	}
	m.count++
}
func (m *Matches) span(n int) Span {
	start := m.starts.at(n)
	if m.size > 0 {
		return Span{start, start + m.size}
	}
	return Span{start, m.ends.at(n) + 1}
}
func (m *Matches) Hit(n int) Hit {
	if n < 0 || n >= m.count {
		return Hit{}
	}
	p := m.span(n)
	line := sort.Search(len(m.doc.ends), func(i int) bool { return int(m.doc.ends[i]) > p.Start })
	base := m.doc.lineStart(line + 1)
	return Hit{line + 1, Span{p.Start - base, p.Stop - base}}
}
func (d *Document) lineStart(line int) int {
	if line <= 1 {
		return 0
	}
	return int(d.ends[line-2])
}

// Visible 只遍历与当前行可视字节范围相交的命中，包括跨越左边界的长匹配。
func (m *Matches) Visible(line, lo, hi int, visit func(Span)) {
	base := m.doc.lineStart(line)
	first := 0
	if m.size > 0 {
		first = m.starts.rank(base + lo - m.size + 1)
	} else {
		first = m.ends.rank(base + lo)
	}
	last := m.starts.rank(base + hi)
	for j := first; j < last; j++ {
		p := m.span(j)
		visit(Span{p.Start - base, p.Stop - base})
	}
}

// Search 固定从左至右取不重叠的匹配，使双向浏览共享同一套序号。
func Search(ctx context.Context, d *Document, q string, fold bool) *Matches {
	m, _ := SearchWithOptions(ctx, d, q, SearchOptions{Fold: fold})
	return m
}

func SearchWithOptions(ctx context.Context, d *Document, q string, options SearchOptions) (*Matches, error) {
	m := &Matches{doc: d, options: options}
	defer func() { m.options.Differences = nil }()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if q == "" || strings.ContainsAny(q, "\r\n") {
		return m, nil
	}
	if options.Regex {
		if err := m.regex(ctx, q); err != nil {
			return nil, err
		}
	} else if options.Fold {
		m.folded(ctx, q)
	} else {
		m.size = len(q)
		// 每段多看一个查询长度，跨段的命中仍归起始段处理。
		for start := 0; start+len(q) <= len(d.Text); {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			end := min(start+64*1024, len(d.Text)-len(q)+1)
			for start < end {
				j := strings.Index(d.Text[start:end+len(q)-1], q)
				if j < 0 {
					start = end
					break
				}
				start += j
				if m.accept(start, start+len(q)) {
					m.add(start, start+len(q))
					start += len(q)
				} else {
					start++
				}
				if m.count%4096 == 0 && ctx.Err() != nil {
					return nil, ctx.Err()
				}
			}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return m, nil
}

// 按码点流式折叠并用 KMP 匹配，只保留一个查询长度的原文位置。
// 例如 ß 折叠为 ss，命中后跳过该原字符的剩余部分，避免重复计数。
func (m *Matches) folded(ctx context.Context, q string) {
	f := cases.Fold()
	q = f.String(q)
	if len(q) == 0 || len(q) > 3*len(m.doc.Text) {
		return
	}
	prefix := make([]int32, len(q))
	for i, k := 1, 0; i < len(q); i++ {
		if stopped(ctx, i) {
			return
		}
		for k > 0 && q[k] != q[i] {
			k = int(prefix[k-1])
		}
		if q[k] == q[i] {
			k++
		}
		prefix[i] = int32(k)
	}
	offsets := make([]int32, len(q))
	j, k := 0, 0
	var ascii [1]byte
	var cache map[rune]string
	for pos, r := range m.doc.Text {
		if pos%4096 < utf8.UTFMax && ctx.Err() != nil {
			return
		}
		var part string
		if r < 128 {
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
			ascii[0] = byte(r)
			part = string(ascii[:])
		} else {
			part = cache[r]
			if part == "" {
				part = f.String(string(r))
				if cache == nil {
					cache = make(map[rune]string)
				}
				if len(cache) < 4096 {
					cache[r] = part
				}
			}
		}
		for i := 0; i < len(part); i++ {
			offsets[j] = int32(pos)
			j = (j + 1) % len(q)
			for k > 0 && q[k] != part[i] {
				k = int(prefix[k-1])
			}
			if q[k] == part[i] {
				k++
			}
			if k == len(q) {
				start, stop := int(offsets[j]), pos+utf8.RuneLen(r)
				if !m.accept(start, stop) {
					k = int(prefix[k-1])
					continue
				}
				m.add(start, stop)
				k = 0
				break
			}
		}
	}
}

// Find 供仅需要单次定位的调用方使用，连续浏览直接复用 Search 返回的索引。
func Find(d *Document, q string, fold bool, last Hit, step int) Hit {
	m := Search(context.Background(), d, q, fold)
	if m.count == 0 {
		return Hit{}
	}
	n := 0
	if last.Line != 0 {
		n = m.starts.rank(d.lineStart(last.Line)+last.Start) + 1
	}
	if step < 0 {
		if last.Line == 0 {
			n = m.count - 1
		} else {
			n += m.count - 2
		}
	}
	return m.Hit(n % m.count)
}
