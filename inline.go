package main

import (
	"github.com/rivo/uniseg"
	"golang.org/x/text/cases"
	"sort"
	"strings"
	"txt-compare/internal/core"
	"unicode"
	"unicode/utf8"
)

type inlineCursor struct {
	blockOnly bool
	row       int
	spans     [2][]core.Span
	index     int
}

// 仅在跳转时处理超长行。跳过相同前后缀，把计算限制在变更附近。
func navigationSpans(lines [2]string, indices [2]core.Index, rules core.Rules) [2][]core.Span {
	if changes := core.Inline(lines[0], lines[1], rules); changes[0] != nil {
		return changes
	}
	var start, end [2]int
	for i, s := range lines {
		end[i] = len(s)
		if rules[1] {
			start[i] = len(s) - len(strings.TrimLeftFunc(s, unicode.IsSpace))
			end[i] = start[i] + len(strings.TrimSpace(s))
		}
	}
	if rules[0] {
		for _, reverse := range []bool{false, true} {
			skip := foldedEdge(lines[0][start[0]:end[0]], lines[1][start[1]:end[1]], reverse)
			for i := range lines {
				if reverse {
					end[i] -= skip[i]
				} else {
					start[i] += skip[i]
				}
			}
		}
	}
	a, b := lines[0][start[0]:end[0]], lines[1][start[1]:end[1]]
	n := min(len(a), len(b))
	first, last := 0, 0
	for first+4096 <= n && a[first:first+4096] == b[first:first+4096] {
		first += 4096
	}
	for first < n && a[first] == b[first] {
		first++
	}
	if first == len(a) && first == len(b) {
		return [2][]core.Span{}
	}
	for last+4096 <= n-first && a[len(a)-last-4096:len(a)-last] == b[len(b)-last-4096:len(b)-last] {
		last += 4096
	}
	for last < n-first && a[len(a)-1-last] == b[len(b)-1-last] {
		last++
	}
	var part [2]string
	for i, s := range lines {
		start[i] = clusterBoundary(s, indices[i], start[i]+first, false)
		end[i] = clusterBoundary(s, indices[i], end[i]-last, true)
		part[i] = s[start[i]:end[i]]
	}
	rules[1] = false
	result := core.Inline(part[0], part[1], rules)
	if result[0] != nil && len(result[0]) == 0 {
		return result
	}
	if len(result[0]) == 0 && len(part[0]) == len(part[1]) {
		return sparseChanges(lines, indices, start, end, rules[0])
	}
	for i := range result {
		if len(result[i]) == 0 {
			result[i] = []core.Span{{Start: start[i], Stop: end[i]}}
			continue
		}
		for j := range result[i] {
			result[i][j].Start += start[i]
			result[i][j].Stop += start[i]
		}
	}
	return result
}

// 双向流式跳过折叠后相同的前后缀。只有两个原字符都消耗完才能截断，例如 ß 和 SS。
func foldedEdge(a, b string, reverse bool) (matched [2]int) {
	// 常见的大段 ASCII 不构造逐字符字符串。
	n := 0
	for n < min(len(a), len(b)) {
		i, j := n, n
		if reverse {
			i, j = len(a)-1-n, len(b)-1-n
		}
		x, y := a[i], b[j]
		if x >= 128 || y >= 128 {
			break
		}
		if x != y && !(x|32 == y|32 && x|32 >= 'a' && x|32 <= 'z') {
			return [2]int{n, n}
		}
		n++
	}
	matched = [2]int{n, n}
	if n == min(len(a), len(b)) {
		return matched
	}
	fold := cases.Fold()
	var cache map[rune]string
	next := func(s string) (string, int) {
		var r rune
		var n int
		if reverse {
			r, n = utf8.DecodeLastRuneInString(s)
		} else {
			r, n = utf8.DecodeRuneInString(s)
		}
		if r < 128 {
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
			return string(r), n
		}
		if v := cache[r]; v != "" {
			return v, n
		}
		v := fold.String(string(r))
		if cache == nil {
			cache = make(map[rune]string)
		}
		if len(cache) < 1024 {
			cache[r] = v
		}
		return v, n
	}
	var pending [2]string
	lines := [2]string{a[n:], b[n:]}
	if reverse {
		lines = [2]string{a[:len(a)-n], b[:len(b)-n]}
	}
	for {
		for i, s := range lines {
			if pending[i] != "" {
				continue
			}
			if len(s) == 0 {
				return matched
			}
			v, n := next(s)
			pending[i] = v
			if reverse {
				lines[i] = s[:len(s)-n]
			} else {
				lines[i] = s[n:]
			}
		}
		x, y := pending[0], pending[1]
		n := min(len(x), len(y))
		if reverse {
			if x[len(x)-n:] != y[len(y)-n:] {
				return matched
			}
			pending = [2]string{x[:len(x)-n], y[:len(y)-n]}
		} else {
			if x[:n] != y[:n] {
				return matched
			}
			pending = [2]string{x[n:], y[n:]}
		}
		if pending == [2]string{} {
			matched = [2]int{len(a) - len(lines[0]), len(b) - len(lines[1])}
		}
	}
}

// 超过行内矩阵预算时，等长片段仍能按字节找出相距很远的稀疏修改。
// 每段向外对齐完整字素，密集修改只合并剩余部分，避免在超长行上分配大量标记。
func sparseChanges(lines [2]string, indices [2]core.Index, start, end [2]int, fold bool) [2][]core.Span {
	var out [2][]core.Span
	a, b := lines[0][start[0]:end[0]], lines[1][start[1]:end[1]]
	for pos := 0; pos < len(a); {
		if a[pos] == b[pos] {
			if pos+4096 <= len(a) && a[pos:pos+4096] == b[pos:pos+4096] {
				pos += 4096
			} else {
				pos++
			}
			continue
		}
		first := pos
		for pos < len(a) && a[pos] != b[pos] {
			pos++
		}
		dense := len(out[0]) >= 127
		if dense {
			pos = len(a)
		}
		var spans [2]core.Span
		merge := false
		for i, s := range lines {
			spans[i] = core.Span{Start: clusterBoundary(s, indices[i], start[i]+first, false), Stop: clusterBoundary(s, indices[i], start[i]+pos, true)}
			if n := len(out[i]); n > 0 && out[i][n-1].Stop >= spans[i].Start {
				merge = true
			}
		}
		if fold && !dense && strings.EqualFold(lines[0][spans[0].Start:spans[0].Stop], lines[1][spans[1].Start:spans[1].Stop]) {
			continue
		}
		for i, p := range spans {
			if merge {
				out[i][len(out[i])-1].Stop = p.Stop
			} else {
				out[i] = append(out[i], p)
			}
		}
	}
	return out
}

// 查找索引保留真实字节范围，仅绘制、预览和定位时扩展到完整显示字素。
func displaySpan(s string, index core.Index, p core.Span) core.Span {
	return core.Span{Start: clusterBoundary(s, index, p.Start, false), Stop: clusterBoundary(s, index, p.Stop, true)}
}

func clusterBoundary(text string, index core.Index, pos int, up bool) int {
	if pos == 0 || pos == len(text) || text[pos] < utf8.RuneSelf && text[pos-1] < utf8.RuneSelf {
		return pos
	}
	at := 0
	if j := sort.Search(len(index), func(i int) bool { return index[i].Byte > pos }); j > 0 {
		at = index[j-1].Byte
	}
	for at < pos {
		g, _, _, _ := uniseg.FirstGraphemeClusterInString(text[at:], -1)
		if at+len(g) > pos && !up {
			return at
		}
		at += len(g)
	}
	return at
}
func (m *model) inlineRow() int {
	if m.result == nil || m.changeCursor.blockOnly {
		return -1
	}
	if len(m.changeCursor.spans[0]) > 0 {
		return m.changeCursor.row
	}
	if s := m.selection; s.to.Line > 0 {
		row := m.full(position{s.side, s.to.Line})
		if m.row(row).Kind == core.Edit {
			return row
		}
	}
	if m.current >= 0 {
		row := m.result.Blocks[m.current]
		if m.row(row).Kind == core.Edit {
			return row
		}
	}
	return -1
}

func (m *model) moveInline(row, step int) {
	if row < 0 || m.result == nil {
		return
	}
	r := m.row(row)
	var lines [2]string
	var indices [2]core.Index
	for side, n := range r.Line {
		d := m.docs[side].doc
		lines[side], _ = d.Line(int(n))
		indices[side] = d.Long[int(n)]
	}
	m.paired = false
	m.aim = [2]readingPoint{}
	if r.Kind != core.Edit {
		m.changeCursor = inlineCursor{blockOnly: true}
		m.x = [2]float32{}
		if r.Kind == core.End {
			for side, s := range lines {
				width := m.bounds[side].Width - m.gutter(side) - rightInset
				col := indices[side].Column(s, len(s))
				m.aim[side] = readingPoint{line: int(r.Line[side]), col: col}
				m.paired = true
				if !m.geo.wrap {
					m.x[side] = max(0, float32(col)*m.cell+endingWidth-width+4)
				}
			}
		}
		return
	}
	p := &m.changeCursor
	if p.row != row || len(p.spans[0]) == 0 || step == 0 {
		*p = inlineCursor{row: row, spans: navigationSpans(lines, indices, m.options)}
		if step < 0 {
			p.index = len(p.spans[0]) - 1
		}
	} else {
		n := len(p.spans[0])
		p.index = (p.index + n + step) % n
	}
	if step != 0 {
		m.current = sort.SearchInts(m.result.Blocks, row+1) - 1
	}
	if len(p.spans[0]) == 0 {
		if step != 0 {
			m.note = "该行没有可单独定位的正文变化"
		}
		return
	}
	for side, s := range lines {
		col := indices[side].Column(s, p.spans[side][p.index].Start)
		m.aim[side] = readingPoint{line: int(r.Line[side]), col: col}
		m.paired = true
		if m.geo.wrap {
			continue
		}
		pos := float32(col) * m.cell
		width := m.bounds[side].Width - m.gutter(side) - rightInset
		if pos < m.x[side] || pos+2*m.cell > m.x[side]+width {
			m.x[side] = max(0, pos-width/4)
		}
	}
	if step != 0 {
		m.reveal(row, 2)
	}
}
