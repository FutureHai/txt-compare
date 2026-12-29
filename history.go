package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"txt-compare/internal/core"
)

const historyLimit = 20
const historyFile = "recent.json"

// 历史文件的存在表示已主动开启。只保存路径与读取模式，不序列化工作区。
type fileRef struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
}
type historyEntry struct {
	Left  fileRef `json:"left"`
	Right fileRef `json:"right,omitzero"`
}
type historyData struct {
	Files []historyEntry `json:"files"`
	Pairs []historyEntry `json:"pairs"`
}

func (ref fileRef) valid() bool {
	return filepath.IsAbs(ref.Path) && utf8.ValidString(ref.Path) && !strings.ContainsRune(ref.Path, 0) && (ref.Mode == "" || slices.Contains(core.Encodings, ref.Mode))
}
func (h historyData) valid() bool {
	if len(h.Files) > historyLimit || len(h.Pairs) > historyLimit {
		return false
	}
	for _, e := range h.Files {
		if !e.Left.valid() || e.Right != (fileRef{}) {
			return false
		}
	}
	for _, e := range h.Pairs {
		if !e.Left.valid() || !e.Right.valid() {
			return false
		}
	}
	return true
}

func (m *model) loadHistory() {
	f, err := os.Open(filepath.Join(m.prefDir, historyFile))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	// 限制异常配置占用的内存，超限时不解析截断的数据。
	const limit = 8 << 20
	var data []byte
	if err == nil {
		defer f.Close()
		data, err = io.ReadAll(io.LimitReader(f, limit+1))
	}
	var h *historyData
	if err != nil || len(data) > limit || !utf8.Valid(data) || json.Unmarshal(data, &h) != nil || h == nil || !h.valid() {
		m.historyError = "最近记录无法读取，可清除后重新开启"
		m.note = m.historyError
		return
	}
	m.history = h
}

// 删除和关闭也先更新磁盘，失败时不把尚未清除的记录显示为已删除。
func (m *model) saveHistory(h *historyData) bool {
	var err error
	if h == nil {
		if m.prefDir == "" {
			return false
		}
		err = os.Remove(filepath.Join(m.prefDir, historyFile))
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	} else {
		var data []byte
		data, err = json.Marshal(h)
		if err == nil {
			err = m.writePreference(historyFile, data)
		}
	}
	if err != nil {
		m.historyError = "无法更新最近记录，请检查配置目录权限"
		m.note = m.historyError
		return false
	}
	if m.note == m.historyError {
		m.note = ""
	}
	m.historyError = ""
	m.history = h
	return true
}

func (m *model) editHistory(h *historyData) {
	if m.saveHistory(h) {
		m.historyEpoch++
		m.pairPending = false
	}
}

func (m *model) remember(e historyEntry) {
	if m.history == nil {
		return
	}
	if !e.Left.valid() || e.Right != (fileRef{}) && !e.Right.valid() {
		m.note = "文件路径无法保存到最近记录"
		return
	}
	h := *m.history
	entries := &h.Files
	if e.Right.Path != "" {
		entries = &h.Pairs
	}
	if len(*entries) > 0 && (*entries)[0] == e {
		return
	}
	list := []historyEntry{e}
	for _, v := range *entries {
		if v.Left.Path != e.Left.Path || v.Right.Path != e.Right.Path {
			list = append(list, v)
			if len(list) == historyLimit {
				break
			}
		}
	}
	*entries = list
	m.saveHistory(&h)
}

func (s *slot) ref() fileRef {
	path, err := filepath.Abs(s.path)
	if err != nil {
		return fileRef{}
	}
	return fileRef{Path: path, Mode: s.mode}
}

func (m *model) deleteHistory(index int) {
	h := *m.history
	entries := &h.Pairs
	if m.historySingles {
		entries = &h.Files
	}
	deleted := (*entries)[index]
	*entries = slices.Delete(slices.Clone(*entries), index, index+1)
	if !m.saveHistory(&h) {
		return
	}
	// 仅阻止属于被删记录的在途任务写回，其他文件仍可正常加入列表。
	if m.historySingles {
		for _, s := range m.docs {
			if s.busy && s.path != "" && s.ref().Path == deleted.Left.Path {
				s.skipRecent = true
			}
		}
	} else if m.docs[0].path != "" && m.docs[1].path != "" && m.docs[0].ref().Path == deleted.Left.Path && m.docs[1].ref().Path == deleted.Right.Path {
		m.pairPending, m.skipPair = false, true
	}
}

// 双文件先一起检查，保留记录中的方向、同一文件双开及各自的编码。
func (m *model) reopen(e historyEntry) {
	for i, ref := range []fileRef{e.Left, e.Right} {
		if ref.Path == "" {
			continue
		}
		if err := core.Check(ref.Path); err != nil {
			m.note = filepath.Base(ref.Path) + " · " + err.Error()
			if e.Right.Path != "" {
				m.note = sides[i] + " · " + m.note
			}
			return
		}
	}
	m.note = ""
	if e.Right.Path == "" {
		if side := m.freeSide(); side >= 0 {
			m.assignFile(side, e.Left)
		} else {
			m.replace, m.replaceMode = e.Left.Path, e.Left.Mode
		}
		return
	}
	if !m.empty() {
		m.note = "已替换两侧文件"
	}
	m.assignFile(0, e.Left)
	m.assignFile(1, e.Right)
}
