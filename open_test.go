package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFinderBoundaryAndTimeout(t *testing.T) {
	type timer struct {
		delay    time.Duration
		fire     func()
		canceled bool
	}
	var timers []*timer
	var got []openRequest
	batch := finderBatch{
		after: func(d time.Duration, fn func()) func() {
			timer := &timer{delay: d, fire: fn}
			timers = append(timers, timer)
			return func() { timer.canceled = true }
		},
		deliver: func(r openRequest) { got = append(got, r) },
	}
	batch.add("z", 3)
	batch.add("b", 3)
	batch.add("a", 3)
	batch.add("a", 1)
	if len(got) != 2 || got[0].estimated || !slices.Equal(got[0].paths, []string{"z", "b", "a"}) || got[1].estimated {
		t.Fatal("明确批次被延迟或合并")
	}
	for _, timer := range timers {
		if !timer.canceled {
			t.Fatal("已知批次结束后仍在等待")
		}
	}
	timers = nil
	batch.add("a", 0)
	batch.add("b", 0)
	if len(timers) != 3 || !timers[1].canceled || timers[2].delay != 110*time.Millisecond || timers[0].canceled || timers[0].delay != 600*time.Millisecond {
		t.Fatal("最长等待应从首个事件起算，空闲计时随输入重置")
	}
	timers[0].fire()
	if len(got) != 3 || !got[2].estimated || len(got[2].paths) != 2 || !timers[2].canceled {
		t.Fatal("最长等待没有准确提交一次")
	}
	batch.add("a", 0)
	timers[len(timers)-1].fire()
	if len(got) != 4 || !got[3].estimated {
		t.Fatal("空闲后未提交独立请求")
	}
	batch.add("a", 0)
	batch.add("b", 1)
	if len(got) != 6 || !got[4].estimated || got[5].estimated {
		t.Fatal("显式批次并入了推测批次")
	}
}

func TestLaunchIdentityAndImmediateReopen(t *testing.T) {
	m, _ := workspace(t)
	dir := t.TempDir()
	file := saveSample(t, filepath.Join(dir, "中文 ' $ 空格.txt"), "sample")
	id := "35F6A22D-206E-4141-AC19-A82FC4B3B65F"
	req, err := launchRequest([]string{"-psn_123", requestPrefix + id, "--", file})
	requireOK(t, err)
	m.open(req)
	again, err := launchRequest(req.arguments())
	requireOK(t, err)
	m.open(again)
	if m.docs[1].path != "" || m.docs[0].path != file {
		t.Fatal("重复转发改变了文件槽位")
	}
	next, err := launchRequest([]string{requestPrefix + "45" + id[2:], file})
	requireOK(t, err)
	m.open(next)
	if m.docs[1].path != file {
		t.Fatal("不同请求不能按路径限时去重")
	}
	m.accept([]string{file})
	m.accept([]string{file})
	if m.replace != file || len(m.queue) != 1 {
		t.Fatal("独立重开应排队")
	}
	for _, bad := range []string{"", strings.Repeat("x", 36), "bad" + id} {
		if _, err := launchRequest([]string{requestPrefix + bad, file}); err == nil {
			t.Fatal("应拒绝非法批次号")
		}
	}
}

func TestQueuedFinderNoticeAndLimit(t *testing.T) {
	m, s := workspace(t)
	m.infoTitle, m.info = "关于 Txt Compare", "test"
	dir := t.TempDir()
	a, b := saveSample(t, filepath.Join(dir, "a"), "a"), saveSample(t, filepath.Join(dir, "b"), "b")
	m.accept([]string{a, b})
	m.enqueue(openRequest{paths: []string{a}, estimated: true})
	for range 14 {
		m.accept([]string{b})
	}
	req := openRequest{paths: []string{a}, id: "retry"}
	m.open(req)
	if !m.empty() || len(m.queue) != 16 || !strings.Contains(m.note, "已满") {
		t.Fatal("队列超限覆盖了已接受请求")
	}
	requireOK(t, s.Frame())
	requireOK(t, s.Keys("esc"))
	requireOK(t, s.Frame())
	if m.replace != a || !strings.Contains(m.note, finderNotice) || len(m.queue) != 14 {
		t.Fatal("估计合批提示没有随相应请求出队")
	}
	m.open(req)
	m.open(req)
	if len(m.queue) != 15 {
		t.Fatal("超限请求未能重新提交或已接受请求重复入队")
	}
}

func TestFinderStartupEchoConsumedOnce(t *testing.T) {
	m, _ := workspace(t)
	file := saveSample(t, filepath.Join(t.TempDir(), "a.txt"), "a")
	req := openRequest{paths: []string{file}}
	m.enqueue(req)
	m.finder.startup = req.paths
	m.receiveFinder(req)
	if m.docs[1].path != "" {
		t.Fatal("冷启动投递副本不应占用另一侧")
	}
	m.receiveFinder(req)
	if m.docs[1].path != file {
		t.Fatal("第二次系统操作必须允许立即重开")
	}
	m.finder.startup = req.paths
	m.accept([]string{file})
	m.receiveFinder(req)
	if m.replace != file || len(m.queue) != 1 {
		t.Fatal("独立请求到达后仍在匹配启动副本")
	}
}

func TestDesktopMultiFileLaunch(t *testing.T) {
	dir := t.TempDir()
	left := saveSample(t, filepath.Join(dir, "B 中文 & 示例.sql"), "old")
	right := saveSample(t, filepath.Join(dir, "Z 数据.json"), "new")
	extra := saveSample(t, filepath.Join(dir, "A 额外.txt"), "extra")
	for _, entry := range []string{"SendTo", "Desktop"} {
		t.Run(entry, func(t *testing.T) {
			m, _ := workspace(t)
			args := []string{right, right, left, extra}
			if entry == "SendTo" {
				args = append([]string{"--"}, args...)
			}
			req, err := launchRequest(args)
			requireOK(t, err)
			// 模拟冷启动及随后通过单实例转发同一批参数。
			for range 2 {
				m.open(req)
				if m.docs[0].path != left || m.docs[1].path != right || !strings.Contains(m.note, filepath.Base(extra)) || m.replace != "" {
					t.Fatal("多选丢失批次边界、顺序或溢出提示")
				}
				waitFor(t, m, func() bool { return m.result != nil })
				req, err = launchRequest(req.arguments())
				requireOK(t, err)
			}
		})
	}
}
