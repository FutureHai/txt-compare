package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"txt-compare/internal/core"
)

// 只保存阅读偏好。主题沿用旧版 appearance 文件，比较规则和查找内容不落盘。
type readingPreferences struct {
	Wrap  bool    `json:"wrap,omitempty"`
	Font  int     `json:"font"`
	Split float32 `json:"split"`
	White bool    `json:"white"`
	Lines *int    `json:"contextLines,omitempty"`
}

func (m *model) loadPreferences(dir string) {
	m.prefDir = dir
	m.loadHistory()
	if data, err := os.ReadFile(filepath.Join(dir, "appearance")); err == nil {
		if v, err := strconv.Atoi(string(data)); err == nil && v >= 0 && v < len(themes) {
			m.theme = v
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		m.note = "无法读取主题偏好"
	}
	data, err := os.ReadFile(filepath.Join(dir, "reading.json"))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var p readingPreferences
	if err != nil || json.Unmarshal(data, &p) != nil || p.Font < minFont || p.Font > maxFont || p.Split < .1 || p.Split > .9 || p.Lines != nil && (*p.Lines < 0 || *p.Lines > maxContextLines) {
		m.note = "阅读偏好无效或无法读取，已使用默认设置"
		return
	}
	if p.Lines != nil {
		m.contextLines = *p.Lines
	}
	m.wrap = p.Wrap
	m.font, m.split, m.white = p.Font, p.Split, p.White
}

// 在同一目录完成写入后再替换，避免写入中断损坏上次的设置。
func (m *model) writePreference(name string, data []byte) error {
	if m.prefDir == "" {
		return errors.New("用户配置目录不可用")
	}
	if err := os.MkdirAll(m.prefDir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(m.prefDir, "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(m.prefDir, name))
}

func (m *model) saveReading() {
	data, err := json.Marshal(readingPreferences{Wrap: m.wrap, Font: m.font, Split: m.split, White: m.white, Lines: &m.contextLines})
	if err != nil || m.writePreference("reading.json", data) != nil {
		m.note = "无法保存阅读偏好"
	}
}

func (m *model) setFont(size int) {
	size = max(minFont, min(maxFont, size))
	if m.font == size {
		return
	}
	m.font = size
	m.saveReading()
}

func (m *model) restorePreferences() {
	m.setContextLines(core.DefaultContextLines)
	m.wrap = false
	m.font, m.split, m.white = defaultFont, .5, false
	m.saveReading()
	m.setTheme(0)
}
