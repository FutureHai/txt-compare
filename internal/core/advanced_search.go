package core

import (
	"context"
	"io"
	"regexp"
	"regexp/syntax"
	"unicode"
	"unicode/utf8"
)

type SearchOptions struct {
	Fold, Whole, Regex bool
	Differences        *Result
	Side               int
}

// 词边界按原文的 Unicode 字母、数字、组合标记和连接标点判断。
func wordRune(c rune) bool {
	return unicode.IsLetter(c) || unicode.IsNumber(c) || unicode.IsMark(c) || unicode.Is(unicode.Pc, c)
}
func (m *Matches) inScope(start int) bool {
	if r := m.options.Differences; r != nil {
		if start >= m.runEnd {
			// 顺序查找，在同一压缩行段内复用类型，避免密集命中逐项反查行号。
			for m.runIndex < len(r.runs) {
				run := r.runs[m.runIndex]
				m.runIndex++
				m.runEnd = m.doc.lineStart(int(run.lines[m.options.Side]) + 1)
				m.changed = run.kind != Same
				if start < m.runEnd {
					break
				}
			}
		}
		return m.changed
	}
	return true
}

func (m *Matches) accept(start, stop int) bool {
	if !m.inScope(start) {
		return false
	}
	if m.options.Whole {
		prev, _ := utf8.DecodeLastRuneInString(m.doc.Text[:start])
		next, _ := utf8.DecodeRuneInString(m.doc.Text[stop:])
		if wordRune(prev) || wordRune(next) {
			return false
		}
	}
	return true
}

// 超长行按需供给正则引擎，在整行无匹配时也能停止，保留锚点和跨段匹配语义。
type searchReader struct {
	ctx  context.Context
	text string
	at   int
}

func (r *searchReader) ReadRune() (rune, int, error) {
	if r.at == len(r.text) || r.at%4096 < utf8.UTFMax && r.ctx.Err() != nil {
		return 0, 0, io.EOF
	}
	v, n := utf8.DecodeRuneInString(r.text[r.at:])
	r.at += n
	return v, n, nil
}

// 单字符集合的无上限贪婪重复，从段内任意有效起点匹配都停在同一处。
// 仅在右边界不合法时跳过整段，保留左边界失败后的重叠候选。
func greedyRun(pattern string) bool {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return false
	}
	for re.Op == syntax.OpCapture {
		re = re.Sub[0]
	}
	if re.Flags&syntax.NonGreedy != 0 || !(re.Op == syntax.OpStar || re.Op == syntax.OpPlus || re.Op == syntax.OpRepeat && re.Max < 0) {
		return false
	}
	atom := re.Sub[0]
	for atom.Op == syntax.OpCapture {
		atom = atom.Sub[0]
	}
	return atom.Op == syntax.OpLiteral && len(atom.Rune) == 1 || atom.Op == syntax.OpCharClass || atom.Op == syntax.OpAnyChar || atom.Op == syntax.OpAnyCharNotNL
}

func (m *Matches) regex(ctx context.Context, pattern string) error {
	if m.options.Fold {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return err
	}
	// 后续搜索带上一个真实前导字符，避免截短的后缀重新匹配 ^、\A 或错误的 \b。
	after, err := regexp.Compile("(?s:.)(?:" + pattern + ")")
	// Go 允许 \Q 引用到表达式末尾，补上分组前先结束这段引用。
	if err != nil {
		after, err = regexp.Compile("(?s:.)(?:" + pattern + "\\E)")
	}
	if err != nil {
		return err
	}
	skipRun := m.options.Whole && greedyRun(pattern)
	reader := searchReader{ctx: ctx}
	for line := 1; line <= m.doc.Count(); line++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		base := m.doc.lineStart(line)
		if !m.inScope(base) {
			continue
		}
		text, _ := m.doc.Line(line)
		for pos := 0; pos < len(text); {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			from, rx := pos, re
			if pos != 0 {
				_, size := utf8.DecodeLastRuneInString(text[:pos])
				from -= size
				rx = after
			}
			var pair []int
			if len(text)-from > 64<<10 {
				reader.text, reader.at = text[from:], 0
				pair = rx.FindReaderIndex(&reader)
			} else {
				pair = rx.FindStringIndex(text[from:])
			}
			if pair == nil {
				break
			}
			start, end := from+pair[0], from+pair[1]
			if pos != 0 {
				_, n := utf8.DecodeRuneInString(text[start:])
				start += n
			}
			if end > start && m.accept(base+start, base+end) {
				m.add(base+start, base+end)
				pos = end
				continue
			}
			if skipRun && end > start && end < len(text) {
				if next, _ := utf8.DecodeRuneInString(text[end:]); wordRune(next) {
					pos = end
					continue
				}
			}
			// 被全词筛掉的候选内部仍可能有合法起点。整段词字符只扫描一次。
			pos = start
			for pos < len(text) {
				if pos%4096 < utf8.UTFMax && ctx.Err() != nil {
					return ctx.Err()
				}
				r, n := utf8.DecodeRuneInString(text[pos:])
				pos += n
				if !m.options.Whole || !wordRune(r) {
					break
				}
			}
		}
	}
	return ctx.Err()
}
