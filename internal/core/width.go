package core

import (
	"github.com/rivo/uniseg"
	"sort"
	"strings"
)

// 每隔约 512 字节记录字素边界和显示列。滚动到行尾时无需从头遍历。
type Stop struct{ Byte, Column int }
type Index []Stop

func Width(s string) int { return uniseg.StringWidth(s) + 4*strings.Count(s, "\t") }
func (d *Document) indexLine(n int, s string) {
	if len(s) <= 2048 {
		return
	}
	if d.Long == nil {
		d.Long = map[int]Index{}
	}
	a := Index{{}}
	col := 0
	for start := 0; start < len(s); {
		if start-a[len(a)-1].Byte >= 512 {
			a = append(a, Stop{start, col})
		}
		// Tab 自成字素，后面即使是多字节字符也要与正文一样占四列。
		if s[start] == '\t' {
			col += 4
			start++
			continue
		}
		if s[start] < 128 && (start+1 == len(s) || s[start+1] < 128) {
			col++
			start++
			continue
		}
		run, _, w, _ := uniseg.FirstGraphemeClusterInString(s[start:], -1)
		col += w
		start += len(run)
	}
	d.Long[n] = append(a, Stop{len(s), col})
}
func (a Index) At(col int) Stop {
	i := sort.Search(len(a), func(i int) bool { return a[i].Column > col })
	if i == 0 {
		return Stop{}
	}
	return a[i-1]
}
func (a Index) Column(s string, p int) int {
	i := sort.Search(len(a), func(i int) bool { return a[i].Byte > p })
	var start Stop
	if i > 0 {
		start = a[i-1]
	}
	return start.Column + Width(s[start.Byte:p])
}
