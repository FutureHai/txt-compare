package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestReadingContrast(t *testing.T) {
	linear := func(v float32) float64 {
		x := float64(v)
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	luminance := func(c gfx.Color) float64 { return .2126*linear(c.Red) + .7152*linear(c.Green) + .0722*linear(c.Blue) }
	var m model
	for _, dark := range []bool{false, true} {
		m.colors(dark)
		p := m.palette
		check := func(name string, fg, bg gfx.Color, minimum float64) {
			t.Helper()
			a, b := luminance(fg), luminance(bg)
			ratio := (max(a, b) + .05) / (min(a, b) + .05)
			if ratio < minimum || fg.Alpha != 1 || bg.Alpha != 1 {
				t.Errorf("dark=%v %s contrast %.2f, want %.1f or higher and opaque", dark, name, ratio, minimum)
			}
		}
		check("正文", p.Foreground, p.Background, 10)
		check("行号", m.number, m.gutterBG, 4.5)
		check("当前行号", p.Primary, m.gutterBG, 4.5)
		check("辅助", p.MutedForeground, m.panel, 4.5)
		check("滚动条", m.thumb, m.track, 3)
		check("选区", p.SelectionForeground, p.Selection, 6)
		check("查找", p.Foreground, m.match, 6)
		check("行内", p.Foreground, m.inline, 6)
		for k := 1; k < len(m.marker); k++ {
			check(kinds[k], m.marker[k], m.activeBG[k], 3)
			check(kinds[k], p.Foreground, m.rowBG[k], 6)
			check(kinds[k], p.Foreground, m.activeBG[k], 6)
		}
	}
}

func TestReadingLayout(t *testing.T) {
	m, s := workspace(t)
	dir := t.TempDir()
	for i, part := range []string{"old", "new"} {
		path := saveSample(t, filepath.Join(dir, "示例_👩‍💻_release_20261224_long_filename_"+part+".sql"), strings.Repeat("SELECT '"+part+"';\n", 40))
		m.assign(i, path)
	}
	waitFor(t, m, func() bool { return m.result != nil })
	m.jump(0)
	if !m.currentRow(20, m.row(20).Kind) {
		t.Fatal("未强调差异块后续行")
	}
	requireOK(t, s.Resize(720, 600))
	m.colors(true)
	for font := minFont; font <= maxFont; font++ {
		m.font = font
		requireOK(t, s.Frame())
		if m.lh() < float32(font+6) || m.numberSize() > float32(font) {
			t.Fatal(font)
		}
	}
	if text := strings.Join(s.Texts(), " "); !strings.Contains(text, "…") || !strings.Contains(text, "old.sql") || !strings.Contains(text, "new.sql") {
		t.Fatal("未截断长文件名")
	}
	if out := os.Getenv("TXT_COMPARE_QA"); out != "" {
		requireOK(t, s.Screenshot(filepath.Join(out, "long.png")))
	}
}

func TestPaneDividerAlignment(t *testing.T) {
	m, s := workspace(t)
	m.assign(0, "testdata/京都漫步.md")
	m.assign(1, "testdata/京都漫步-修订.md")
	waitFor(t, m, func() bool { return m.result != nil })
	for _, width := range []int{720, 1360} {
		requireOK(t, s.Resize(width, 600))
		x := float32(width)/2 + 22
		m.resize(gfx.PointerEvent{Kind: gfx.PointerDown, X: x, Viewport: gfx.Size{Width: float32(width)}})
		requireOK(t, s.Frame())
		left, right := m.bounds[0], m.bounds[1]
		center := (left.X + left.Width + right.X) / 2
		if math.Abs(float64(center-x)) > 1 || left.X != paneInset || right.X+right.Width != float32(width)-paneInset || left.Y != right.Y {
			t.Fatalf("width=%d pointer=%v panes=%v", width, x, m.bounds)
		}
	}
}
