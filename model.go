package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"txt-compare/internal/core"
	"unicode/utf8"
)

type slot struct {
	loadedAt                   time.Time
	text                       string
	path, mode, msg            string
	pendingMode, retryEncoding string
	pendingPreview             *core.Document
	doc                        *core.Document
	busy, stale, skipRecent    bool
	seq                        uint64
}
type selection struct {
	side     int
	from, to core.Hit
	column   int
	vertical bool
}
type model struct {
	report                                    reportOptions
	exporting                                 *reportJob
	comparedAt                                time.Time
	wholeWord, useRegex, onlyDiff, resultList bool
	hitSide, resultStart                      int
	resultNumber, resultError, regexError     string
	kindMask                                  core.KindMask
	copyFiltered                              bool
	kindsOpen                                 bool
	selectedKinds                             [5]bool

	wrap, paired                                       bool
	geo                                                geometry
	paneWidth                                          [2]float32
	sub                                                int
	aim                                                [2]readingPoint
	copiedTimer                                        *time.Timer
	cancelCopy                                         context.CancelFunc
	writingCopy                                        bool
	contextLines                                       int
	linesOpen                                          bool
	linesInput, linesError                             string
	popup                                              textPopup
	changeCursor                                       inlineCursor
	native                                             *app.Application
	menuState                                          commandState
	infoSlot                                           *slot
	infoMessage                                        string
	revealing                                          bool
	diffKind                                           int
	diffNumber, diffError                              string
	history                                            *historyData
	historyOpen, historySingles, pairPending, skipPair bool
	historyEpoch                                       uint64
	historyStart                                       int
	historyError, replaceMode                          string
	pendingTarget                                      position
	pasteTarget                                        int
	prefDir                                            string
	picking                                            bool
	pane, picker                                       int
	opener                                             *bool
	menuFocus                                          int
	wheel                                              float32
	cell                                               float32
	docs                                               [2]*slot
	options                                            core.Rules
	result                                             *core.Result
	preview                                            core.PreviewMarks
	cancelCompare, cancelFind                          context.CancelFunc
	previewTop, previewRows                            int
	generation, encodingID, findID                     uint64
	checking, stopped                                  bool
	compareError                                       string
	note, info, infoTitle                              string
	mode, current, top, rows, font, active, focus      int
	order                                              core.View
	split                                              float32
	x, maxX                                            [2]float32
	bounds                                             [2]gfx.Rect
	handlers                                           [2]ui.Handlers
	divider                                            ui.Handlers
	selection                                          selection
	drag                                               int
	dragX, dragY                                       float32
	scrollTimer                                        *time.Timer
	scrollID                                           uint64
	diffOpen                                           bool
	diffStart                                          int
	sideOpen, viewOpen, ruleOpen, themeOpen            bool
	menus                                              [6]bool
	queue                                              []openRequest
	finder                                             finderBatch
	recent                                             [64]string
	nextRequest                                        int
	replace, pendingText                               string
	encOpen                                            bool
	encSide                                            int
	candidate, encError                                string
	sample                                             *core.Document
	findOpen, gotoLine, fieldFocus                     bool
	query, findMsg                                     string
	findSide, matchNumber, pendingMoves                int
	ignoreCase                                         bool
	matches                                            *searchResults
	hit                                                core.Hit
	white                                              bool
	theme                                              int
	dark                                               bool
	palette                                            ui.Theme
	appearance
	logo    gfx.Bitmap
	wake    app.Invalidator
	events  chan func()
	done    chan struct{}
	workers [7]chan func()
}

const (
	minFont     = 10
	defaultFont = 15
	maxFont     = 20
)

func newModel() *model {
	m := &model{contextLines: core.DefaultContextLines, pasteTarget: -1, pane: -1, picker: -1, menuFocus: -1, font: defaultFont, rows: 28, split: .5, current: -1, focus: -1, events: make(chan func(), 64), done: make(chan struct{})}
	for i := range 2 {
		m.docs[i] = new(slot)
		m.handlers[i] = ui.Handlers{Key: func(e gfx.KeyEvent) gfx.EventResult { return m.keys(i, e) }, Scroll: func(e gfx.ScrollEvent) gfx.EventResult { return m.scroll(i, e) }, Pointer: func(e gfx.PointerEvent) gfx.EventResult { return m.pointer(i, e) }, Cursor: gfx.PointerCursorText}
	}
	m.divider = ui.Handlers{Pointer: m.resize, Key: m.splitKey}
	for i := range m.workers {
		jobs := make(chan func(), 1)
		m.workers[i] = jobs
		go func() {
			for {
				select {
				case <-m.done:
					return
				case run := <-jobs:
					run()
				}
			}
		}()
	}
	m.colors(false)
	return m
}

// 任务按职责串行，最多保留一项尚未启动的最新请求。只有事件线程提交状态。
func (m *model) run(i int, job func()) {
	q := m.workers[i]
	select {
	case <-q:
	default:
	}
	q <- job
}
func (m *model) post(fn func()) {
	select {
	case <-m.done:
		return
	case m.events <- fn:
		m.wake.Invalidate()
	}
}
func (m *model) drain() {
	for {
		select {
		case fn := <-m.events:
			fn()
		default:
			return
		}
	}
}
func (s *slot) empty() bool      { return s.path == "" && s.text == "" }
func (m *model) empty() bool     { return m.docs[0].empty() && m.docs[1].empty() }
func (m *model) replacing() bool { return m.replace != "" || m.pendingText != "" }
func (m *model) status() string {
	if m.docs[0].busy && m.docs[1].busy {
		return "两侧正在读取"
	}
	for i, s := range m.docs {
		if s.busy {
			return sides[i] + "正在读取"
		}
		if s.stale && m.result != nil {
			return "此前快照"
		}
	}
	if m.compareError != "" {
		return "比较失败 · " + m.compareError
	}
	if m.result != nil {
		if len(m.result.Blocks) == 0 {
			return "内容相同"
		}
		return fmt.Sprintf("%d 处差异", len(m.result.Blocks))
	}
	if m.empty() {
		return "等待打开文件或粘贴文本"
	}
	for _, s := range m.docs {
		if s.msg != "" {
			return sides[m.index(s)] + " · 需要处理"
		}
	}
	if m.docs[0].doc == nil || m.docs[1].doc == nil {
		return "等待另一侧内容"
	}
	if m.stopped {
		return "已停止比较"
	}
	if m.previewVisible() {
		return "局部预览"
	}
	return "正在比较全文"
}
func (m *model) index(s *slot) int {
	if m.docs[0] == s {
		return 0
	}
	return 1
}
func (m *model) pick(side int) {
	// macOS 模态选择器会运行嵌套事件循环，期间禁止再次打开选择器。
	if m.picking {
		return
	}
	m.picking = true
	defer func() { m.picking = false }()
	paths, e := app.OpenFiles(app.OpenFileOptions{Title: "选择文本文件", AllowMultiple: side < 0})
	if errors.Is(e, app.ErrCanceled) {
		return
	}
	if e != nil {
		m.note = "无法打开文件选择器"
		return
	}
	if len(paths) == 0 {
		return
	}
	if side < 0 {
		m.accept(paths)
	} else if e := core.Check(paths[0]); e != nil {
		m.note = sides[side] + " · " + e.Error()
	} else {
		m.assign(side, paths[0])
	}
}

// 剪贴板只在用户主动粘贴时读取一次，确认替换期间保留本次文本。
func (m *model) paste(side int) {
	text, err := app.ClipboardText()
	switch {
	case err != nil:
		m.note = "无法读取剪贴板"
	case text == "":
		m.note = "剪贴板中没有文本"
	case len(text) > core.Limit:
		m.note = fmt.Sprintf("剪贴板文本 %d 字节，超过每侧 %d MiB 上限", len(text), core.Limit>>20)
	case !utf8.ValidString(text) || strings.IndexByte(text, 0) >= 0:
		m.note = "剪贴板内容不是有效的纯文本"
	default:
		if side < 0 {
			side = m.freeSide()
		}
		if side < 0 || m.docs[side].text != "" {
			m.pasteTarget = side
			m.pendingText = text
			return
		}
		m.assignText(side, text)
	}
}

func (m *model) freeSide() int {
	for i, s := range m.docs {
		if s.empty() {
			return i
		}
	}
	return -1
}

func (m *model) advance() {
	for !m.report.open && !m.replacing() && !m.encOpen && !m.historyOpen && !m.linesOpen && !m.kindsOpen && !m.popup.open && m.info == "" && len(m.queue) > 0 {
		req := m.queue[0]
		m.queue[0] = openRequest{}
		m.queue = m.queue[1:]
		m.applyPaths(req.paths)
		if req.estimated {
			m.note = strings.TrimSpace(m.note + "  " + finderNotice)
		}
	}
}
func (m *model) applyPaths(paths []string) {
	var use, skipped []string
	var first os.FileInfo
	duplicates := 0
	seen := map[string]bool{}
	for _, p := range paths {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		if seen[p] {
			duplicates++
			continue
		}
		seen[p] = true
		// 收齐两个不同文件后，只展示其余文件名，不再打开或检查溢出项。
		if len(use) == 2 {
			skipped = append(skipped, filepath.Base(p))
			continue
		}
		info, err := core.CheckFile(p)
		if err != nil {
			m.note = filepath.Base(p) + " · " + err.Error() + "，本批次未打开"
			return
		}
		if first != nil && os.SameFile(first, info) {
			duplicates++
			continue
		}
		first = info
		use = append(use, p)
	}
	if len(use) == 0 {
		return
	}

	m.note = ""
	if duplicates > 0 {
		m.note = fmt.Sprintf("已忽略 %d 个重复项", duplicates)
	}
	if len(use) == 1 {
		if i := m.freeSide(); i >= 0 {
			m.assign(i, use[0])
		} else {
			m.replace = use[0]
		}
		return
	}
	sort.Slice(use, func(i, j int) bool {
		a, b := strings.ToLower(filepath.Base(use[i])), strings.ToLower(filepath.Base(use[j]))
		if a == b {
			return use[i] < use[j]
		}
		return a < b
	})
	if !m.empty() {
		m.note = strings.TrimSpace("已替换两侧文件  " + m.note)
	}
	if len(skipped) > 0 {
		m.note = strings.TrimSpace(m.note + "  未打开 " + strings.Join(skipped, "、"))
	}
	for i, p := range use {
		m.assign(i, p)
	}
}
func (m *model) assign(i int, p string) {
	m.assignFile(i, fileRef{Path: p})
}
func (m *model) assignFile(i int, ref fileRef) {
	m.setSource(i, &slot{path: ref.Path})
	m.read(i, ref.Mode, nil)
}

func (m *model) assignText(i int, text string) {
	m.note = ""
	m.setSource(i, &slot{text: text})
	m.read(i, "", nil)
}

// 替换槽位对象使在途读取失效，先丢弃旧对齐关系再访问新原文。
func (m *model) setSource(i int, source *slot) {
	if m.searches(i) {
		m.resetFind()
	}
	m.result = nil
	m.diffOpen = false
	m.order = core.View{}
	m.current = -1
	m.preview = core.PreviewMarks{}
	// 补齐另一侧时保留仍在查看的原文位置。
	if m.aim[i].line > 0 {
		m.aim = [2]readingPoint{}
		m.paired = false
	}
	if p := m.pendingTarget; p.side == i || !m.pendingVisible(p) {
		m.pendingTarget = position{}
		m.top, m.sub = 0, 0
	}
	m.docs[i] = source
	m.pairPending = false
	m.mode, m.kindMask = 0, 0
	m.x[i], m.maxX[i] = 0, 0
}

func (m *model) clearSide(side int) {
	if m.empty() || side >= 0 && m.docs[side].empty() {
		return
	}
	for i := range m.docs {
		if side < 0 || side == i {
			m.setSource(i, new(slot))
		}
	}
	m.note = ""
	if m.empty() {
		m.findOpen, m.fieldFocus, m.sideOpen = false, false, false
		m.query = ""
		m.focus = 0
	} else if m.findSide != bothSides && m.docs[m.findSide].empty() {
		m.findSide = 1 - m.findSide
	}
	m.compare()
}

func (m *model) reloadChanged() {
	for i, s := range m.docs {
		if s.path != "" && s.stale && !s.busy {
			m.read(i, s.mode, nil)
		}
	}
}

func (m *model) reloadBoth() {
	if m.docs[0].path == "" && m.docs[1].path == "" {
		m.note = "没有可重载的文件"
		return
	}
	for i, s := range m.docs {
		if s.path != "" && !s.busy {
			m.read(i, s.mode, nil)
		}
	}
}
func (m *model) read(i int, mode string, preview *core.Document) {
	s := m.docs[i]
	if m.searches(i) && m.cancelFind != nil {
		m.resetFind()
	}
	s.seq++
	seq := s.seq
	s.busy = true
	s.skipRecent, m.skipPair = false, false
	s.pendingMode = mode
	s.retryEncoding = ""
	s.pendingPreview = preview
	s.msg = ""
	if m.encSide == i {
		m.encodingID++
		m.sample = nil
		m.encError = ""
		m.encOpen = false
	}
	m.compare()
	path, text := s.path, s.text
	epoch := m.historyEpoch
	m.run(i, func() {
		var d *core.Document
		var e error
		if text != "" {
			d = core.FromText(text)
		} else {
			d, e = core.Read(path, mode, preview)
		}
		m.post(func() {
			if s.seq != seq || (m.docs[0] != s && m.docs[1] != s) {
				return
			}
			s.busy = false
			s.pendingPreview = nil
			if e != nil {
				s.msg = e.Error()
				s.stale = s.doc != nil
				if preview != nil {
					s.retryEncoding = mode
					if s.doc != nil {
						s.msg += "，已保留原文"
					}
				} else if s.doc == nil {
					s.mode = mode
				}
			} else {
				if m.findSide == bothSides || m.docs[m.findSide] == s {
					m.resetFind()
				}
				if m.docs[m.pendingTarget.side] == s {
					m.pendingTarget = position{}
				}
				s.doc = d
				s.loadedAt = time.Now()
				s.mode = mode
				if path != "" && m.history != nil && m.historyEpoch == epoch {
					if !s.skipRecent {
						m.remember(historyEntry{Left: s.ref()})
					}
					m.pairPending = !m.skipPair
				}
				s.stale = false
				s.msg = ""
			}
			m.compare()
		})
	})
}
func (m *model) swap() {
	m.skipPair = false
	m.pairPending = m.history != nil
	m.pendingTarget = position{}
	m.aim[0], m.aim[1] = m.aim[1], m.aim[0]
	m.docs[0], m.docs[1] = m.docs[1], m.docs[0]
	if m.findOpen && m.findSide != bothSides {
		m.findSide = 1 - m.findSide
	}
	m.x[0], m.x[1] = m.x[1], m.x[0]
	for i, s := range m.docs {
		if s.busy {
			m.read(i, s.pendingMode, s.pendingPreview)
		}
	}
	m.resetFind()
	m.compare()
}
func (m *model) changed(s *slot, encodingID uint64) {
	s.stale = true
	s.msg = "文件已变化或不可读，请重载"
	if !m.encOpen || m.docs[m.encSide] != s || m.encError != "" {
		return
	}
	// 检查期间可能已重新发起预览，只取消当时在途的请求或仍对应旧原文的候选。
	if m.sample.SameSnapshot(s.doc) || (m.sample == nil && m.encodingID == encodingID) {
		m.expireEncoding()
	}
}
func (m *model) check() {
	if m.checking {
		return
	}
	m.checking = true
	slots := m.docs
	docs := [2]*core.Document{slots[0].doc, slots[1].doc}
	sample, side, encodingID := m.sample, m.encSide, m.encodingID
	m.run(4, func() {
		var stale [2]bool
		for i, d := range docs {
			stale[i] = d != nil && slots[i].path != "" && !d.Fresh(slots[i].path)
		}
		// 未解码或重试时，候选可能是唯一可用的新快照。同版本复用原文校验结果。
		expired := false
		if sample != nil {
			if sample.SameSnapshot(docs[side]) {
				expired = stale[side]
			} else {
				expired = !sample.Fresh(slots[side].path)
			}
		}
		m.post(func() {
			m.checking = false
			if expired && m.encOpen && m.sample == sample {
				m.expireEncoding()
			}
			for i, s := range slots {
				// 异步检查期间可能已换文件；仅仍在窗口中的槽位可以使当前比较失效。
				if s != m.docs[0] && s != m.docs[1] {
					continue
				}
				if stale[i] && s.doc == docs[i] && !s.busy && !s.stale {
					m.changed(s, encodingID)
					if m.result == nil {
						m.invalidateComparison()
					}
				}
			}
		})
	})
}

// 预览只能使用完整可见的原始行，不能把续行数当成原始行数。
func (m *model) previewWindow() (int, int) {
	if !m.geo.wrap {
		return m.top, m.rows
	}
	top := m.top
	if m.sub != 0 {
		top++
	}
	return top, max(0, m.screenAt(m.rows).row-top)
}
func (m *model) previewVisible() bool {
	if m.result != nil || m.preview.Empty() {
		return false
	}
	top, rows := m.previewWindow()
	return m.previewTop == top && m.previewRows == rows
}

// 在事件线程取消正在执行或等待中的比较，已排队的回调仍用代次校验。
func (m *model) invalidateComparison() {
	m.report.open = false
	m.cancelReport()
	m.cancelDifferenceCopy()
	m.generation++
	m.compareError = ""
	m.stopped = false
	if m.cancelCompare != nil {
		m.cancelCompare()
		m.cancelCompare = nil
	}
	m.preview = core.PreviewMarks{}
}

func (m *model) stopComparison() {
	if m.cancelCompare != nil {
		m.invalidateComparison()
		m.stopped = true
	}
}

func (m *model) shutdown() {
	m.finder.stop()
	m.resetFind()
	m.stopDrag()
	m.invalidateComparison()
	close(m.done)
	if m.exporting != nil {
		<-m.exporting.done
	}
}

func (m *model) compare() {
	m.compareWith(core.CompareContext)
}

func (m *model) compareWith(compare func(context.Context, [2]*core.Document, core.Rules) *core.Result) {
	if m.onlyDiff {
		m.resetFind()
	}
	m.kindsOpen = false
	anchor := m.anchor()
	m.invalidateComparison()
	m.changeCursor = inlineCursor{}
	if m.paired {
		m.paired = false
		m.aim = [2]readingPoint{}
	}
	m.popup.open = false
	id, encodingID := m.generation, m.encodingID
	m.result = nil
	m.diffOpen = false
	m.current = -1
	m.order = core.View{}
	m.stopDrag()
	m.selection = selection{}
	m.top = max(0, anchor.Line-1)
	var docs [2]*core.Document
	var paths [2]string
	for i, s := range m.docs {
		if s.busy || s.doc == nil || s.stale {
			return
		}
		docs[i] = s.doc
		paths[i] = s.path
	}
	opts, mode, lines, mask := m.options, m.mode, m.contextLines, m.kindMask
	top, rows := m.previewWindow()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelCompare = cancel
	// 取消也能解除对已满事件队列的等待，给最新请求让出比较线程。
	publish := func(fn func()) {
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
		case m.events <- func() {
			if id == m.generation {
				fn()
			}
		}:
			m.wake.Invalidate()
		}
	}
	m.run(2, func() {
		defer cancel()
		stage := "文件校验"
		defer func() {
			if recover() != nil {
				// 异常值可能含原文或路径，只向界面报告可信的阶段名称。
				publish(func() {
					m.cancelCompare = nil
					m.preview = core.PreviewMarks{}
					m.compareError = stage + "发生内部错误"
				})
			}
		}()
		fresh := func() bool {
			ok := true
			for side, doc := range docs {
				if paths[side] != "" && !doc.FreshContext(ctx, paths[side]) {
					if ctx.Err() != nil {
						return false
					}
					ok = false
					publish(func() {
						m.cancelCompare = nil
						m.changed(m.docs[side], encodingID)
						m.preview = core.PreviewMarks{}
					})
				}
			}
			return ok && ctx.Err() == nil
		}
		if !fresh() {
			return
		}
		stage = "局部预览"
		if marks := core.Preview(ctx, docs, opts, top, top+rows); !marks.Empty() {
			publish(func() {
				m.preview = marks
				m.previewTop = top
				m.previewRows = rows
			})
		}
		stage = "全文对齐"
		r := compare(ctx, docs, opts)
		if r == nil {
			return
		}
		stage = "筛选索引生成"
		order := r.FilteredView(ctx, mode, lines, mask)
		stage = "文件复核"
		if !fresh() {
			return
		}
		publish(func() {
			m.cancelCompare = nil
			// 查找或跳行可能发生在原文显示期间。用户已滚离时不再把视口拉回。
			target := m.pendingTarget
			follow := m.pendingVisible(target)
			pos := m.anchor()
			m.popup.open = false
			m.result = r
			m.comparedAt = time.Now()
			if m.pairPending && paths[0] != "" && paths[1] != "" {
				m.remember(historyEntry{Left: m.docs[0].ref(), Right: m.docs[1].ref()})
			}
			m.pairPending = false
			m.order = order
			if m.mode == 2 && m.contextLines != lines {
				m.order = r.FilteredView(context.Background(), 2, m.contextLines, m.kindMask)
			}
			if m.mode != 0 && m.selection.from != m.selection.to && m.selectionHidden() {
				m.mode, m.order, m.kindMask = 0, r.View(0), 0
			}
			m.preview = core.PreviewMarks{}
			m.restore(pos)
			m.pendingTarget = position{}
			if follow {
				m.reveal(m.full(target), 0)
			}
			m.advance()
		})
	})
}
func (m *model) watch() {
	tick := time.NewTicker(6 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			m.post(m.check)
		case <-m.done:
			return
		}
	}
}
