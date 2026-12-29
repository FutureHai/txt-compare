package main

import (
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"txt-compare/internal/finder"
)

const (
	requestPrefix = "--txt-compare-request="
	finderIdle    = 110 * time.Millisecond
	finderLimit   = 600 * time.Millisecond
	finderNotice  = "本次按时间窗口聚合。如分组不符，请重新选择"
)

type openRequest struct {
	paths     []string
	id        string
	estimated bool
}

// 快速操作每次生成独立 UUID，保留到单实例转发之后。普通路径不参与跨请求缓存。
func launchRequest(args []string) (openRequest, error) {
	var req openRequest
	for len(args) > 0 && strings.HasPrefix(args[0], "-psn_") {
		args = args[1:]
	}
	if len(args) > 0 && strings.HasPrefix(args[0], requestPrefix) {
		id := strings.TrimPrefix(args[0], requestPrefix)
		if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
			return req, errors.New("无效的打开批次")
		}
		b, err := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
		if err != nil || len(b) != 16 {
			return req, errors.New("无效的打开批次")
		}
		req.id = strings.ToLower(id)
		args = args[1:]
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	for _, path := range args {
		if path == "" {
			continue
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return openRequest{}, errors.New("无法解析文件位置")
		}
		req.paths = append(req.paths, abs)
	}
	return req, nil
}

func (r openRequest) arguments() []string {
	if r.id == "" {
		return r.paths
	}
	return append([]string{requestPrefix + r.id}, r.paths...)
}

// Finder 对一个 Apple 事件中的每个文件调用一次 ViVa 回调。能取得文件数时立即
// 按事件边界提交；只有缺少边界或实际回调不足时才使用空闲和最长等待两个定时器。
type finderBatch struct {
	paths               []string
	startup             []string
	expected            int
	after               func(time.Duration, func()) func()
	stopIdle, stopLimit func()
	deliver             func(openRequest)
}

func (f *finderBatch) add(path string, count int) {
	if path == "" {
		return
	}
	if len(f.paths) > 0 && f.expected != count {
		f.flush()
	}
	if len(f.paths) == 0 {
		f.expected = count
	}
	f.paths = append(f.paths, path)
	if len(f.paths) == count {
		f.flush()
		return
	}
	if f.stopLimit == nil {
		f.stopLimit = f.after(finderLimit, f.flush)
	}
	if f.stopIdle != nil {
		f.stopIdle()
	}
	f.stopIdle = f.after(finderIdle, f.flush)
}

func (f *finderBatch) stop() {
	if f.stopIdle != nil {
		f.stopIdle()
		f.stopIdle = nil
	}
	if f.stopLimit != nil {
		f.stopLimit()
		f.stopLimit = nil
	}
	f.paths = nil
	f.expected = 0
}

func (f *finderBatch) flush() {
	if len(f.paths) == 0 {
		return
	}
	req := openRequest{paths: f.paths, estimated: len(f.paths) != f.expected}
	f.stop()
	f.deliver(req)
}

func (m *model) listenForFiles(a *app.Application, w *app.Window, initial openRequest) {
	m.finder.after = a.PostAfter
	// LaunchServices 可将冷启动文件同时放进参数和第一个 Apple 事件。
	// 仅对启动期内的第一组匹配，普通重开与快速操作使用独立的请求边界。
	if initial.id == "" && len(initial.paths) > 0 {
		m.finder.startup = initial.paths
		a.PostAfter(finderLimit, func() { m.finder.startup = nil })
	}
	m.finder.deliver = func(req openRequest) {
		w.Show()
		m.receiveFinder(req)
		m.wake.Invalidate()
	}
	a.OnReopen(func() { m.finder.startup = nil; w.Show() })
	m.enqueue(initial)
	var pending []string
	starting := true
	a.OnOpenFile(func(path string) {
		if starting {
			pending = append(pending, path)
			return
		}
		m.finder.add(path, finder.DocumentCount())
	})
	starting = false
	if !slices.Equal(initial.paths, pending) {
		for _, path := range pending {
			m.finder.add(path, 0)
		}
	}
	m.wake.Invalidate()
}

func (m *model) receiveFinder(req openRequest) {
	startup := m.finder.startup
	m.finder.startup = nil
	if !slices.Equal(startup, req.paths) {
		m.enqueue(req)
	}
}

func (m *model) accept(paths []string) {
	m.open(openRequest{paths: paths})
}

func (m *model) open(req openRequest) {
	if len(req.paths) == 0 {
		return
	}
	m.finder.flush()
	m.finder.startup = nil
	m.enqueue(req)
}

func (m *model) enqueue(req openRequest) {
	if len(req.paths) == 0 || req.id != "" && slices.Contains(m.recent[:], req.id) {
		return
	}
	if len(m.queue) >= 16 {
		m.note = "打开请求已满，请稍后重试"
		return
	}
	if req.id != "" {
		m.recent[m.nextRequest] = req.id
		m.nextRequest = (m.nextRequest + 1) % len(m.recent)
	}
	m.queue = append(m.queue, req)
	m.advance()
}
