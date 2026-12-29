package core

import (
	"github.com/rivo/uniseg"
	"golang.org/x/text/cases"
	"strings"
	"unicode"
)

type Span struct{ Start, Stop int }
type Hit struct {
	Line int
	Span
}

func mapped(s string, trim, fold bool) ([]rune, []Span) {
	start := 0
	if trim {
		start = len(s) - len(strings.TrimLeftFunc(s, unicode.IsSpace))
		s = strings.TrimSpace(s)
	}
	var letters []rune
	var pos []Span
	g := uniseg.NewGraphemes(s)
	f := cases.Fold()
	for g.Next() {
		a, b := g.Positions()
		v := g.Str()
		if fold {
			v = f.String(v)
		}
		for _, r := range v {
			letters = append(letters, r)
			pos = append(pos, Span{a + start, b + start})
		}
	}
	return letters, pos
}

// Inline 的两侧区间按变化顺序一一对应，纯插入或删除时另一侧为零宽位置。
func Inline(a, b string, r Rules) [2][]Span {
	var out [2][]Span
	if len(a)+len(b) > 4096 {
		return out
	}
	x, xp := mapped(a, r[1], r[0])
	y, yp := mapped(b, r[1], r[0])
	if len(x)*len(y) > 400000 {
		return out
	}
	// 非 nil 的空切片表示正文等价，区别于超过预算时未细分的行。
	out = [2][]Span{{}, {}}
	w := len(y) + 1
	dp := make([]uint16, (len(x)+1)*w)
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			k := i*w + j
			if x[i] == y[j] {
				dp[k] = dp[k+w+1] + 1
			} else {
				dp[k] = max(dp[k+1], dp[k+w])
			}
		}
	}
	// 两侧按同一段变化配对。纯插入或删除用零宽位置标记另一侧的光标。
	span := func(s string, pos []Span, start, end int) Span {
		if start < end {
			return Span{pos[start].Start, pos[end-1].Stop}
		}
		at := len(s)
		if start < len(pos) {
			at = pos[start].Start
		} else if start > 0 {
			at = pos[start-1].Stop
		}
		return Span{at, at}
	}
	for i, j := 0, 0; i < len(x) || j < len(y); {
		if i < len(x) && j < len(y) && x[i] == y[j] {
			i++
			j++
			continue
		}
		a0, b0 := i, j
		for (i < len(x) || j < len(y)) && (i == len(x) || j == len(y) || x[i] != y[j]) {
			if j == len(y) || i < len(x) && dp[(i+1)*w+j] >= dp[i*w+j+1] {
				i++
			} else {
				j++
			}
		}
		out[0] = append(out[0], span(a, xp, a0, i))
		out[1] = append(out[1], span(b, yp, b0, j))
	}
	return out
}
