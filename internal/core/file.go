// Package core 只处理不可变的本地文本快照，不依赖桌面窗口。
package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

const Limit = 50 << 20

var Encodings = []string{"自动识别", "UTF-8", "UTF-16 LE", "UTF-16 BE", "GB18030", "Big5", "Windows-1252"}
var Changed = errors.New("文件已变化，请重新载入")
var invalid = errors.New("解码失败，请检查编码")

type Document struct {
	LF, CRLF, CR          int
	Long                  map[int]Index
	Text, Encoding        string
	BOM                   bool
	Size                  int64
	Replacement, Controls int
	ends                  []int32
	hash                  [32]byte
	stamp                 os.FileInfo
}

// SameFile 也能识别重命名后的快照和硬链接。
func (d *Document) SameFile(info os.FileInfo) bool {
	return info != nil && d.stamp != nil && os.SameFile(d.stamp, info)
}

// 文件信息显示当前原文的修改时间，不混入磁盘上较新版本的属性。
func (d *Document) Modified() time.Time {
	if d.stamp == nil {
		return time.Time{}
	}
	return d.stamp.ModTime()
}

func (d *Document) Count() int {
	if d == nil {
		return 0
	}
	return len(d.ends)
}

// rawLine 返回已确认存在的物理行，保留原始行结束符。
func (d *Document) rawLine(n int) string {
	start := 0
	if n > 1 {
		start = int(d.ends[n-2])
	}
	return d.Text[start:d.ends[n-1]]
}

// Line 使用从 1 开始的原始行号，0 留给对齐空位。
func (d *Document) Line(n int) (string, string) {
	if n <= 0 || n > d.Count() {
		return "", ""
	}
	text := d.rawLine(n)
	p := len(text)
	if text[p-1] == '\n' {
		p--
		if p > 0 && text[p-1] == '\r' {
			p--
		}
	} else if text[p-1] == '\r' {
		p--
	}
	return text[:p], text[p:]
}
func Describe(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("文件不存在")
	}
	if errors.Is(err, os.ErrPermission) {
		return errors.New("没有读取权限")
	}
	return errors.New("无法读取文件")
}
func Check(path string) error {
	_, err := CheckFile(path)
	return err
}

// CheckFile 返回本次打开的文件身份，供同批去重；不读取正文。
func CheckFile(path string) (os.FileInfo, error) {
	f, e := os.Stat(path)
	if e != nil {
		return nil, Describe(e)
	}
	if !f.Mode().IsRegular() {
		return nil, errors.New("仅支持本地普通文件")
	}
	h, e := os.Open(path)
	if e != nil {
		return nil, Describe(e)
	}
	info, err := h.Stat()
	closeErr := h.Close()
	if err != nil || closeErr != nil || !info.Mode().IsRegular() {
		return nil, Changed
	}
	return info, nil
}
func matches(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// SameSnapshot 比较原始文件版本，允许同一份字节以不同编码预览。
func (d *Document) SameSnapshot(other *Document) bool {
	return d != nil && other != nil && matches(d.stamp, other.stamp) && d.hash == other.hash
}

// Fresh 同时验证身份与内容，避免等长覆盖或恢复修改时间漏报。
func (d *Document) Fresh(path string) bool { return d.FreshContext(context.Background(), path) }

type checkedReader struct {
	ctx context.Context
	src io.Reader
}

func (r checkedReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

// FreshContext 允许在读取指纹的块之间停止，调用方通过 ctx.Err 区分取消和文件变化。
func (d *Document) FreshContext(ctx context.Context, path string) bool {
	if ctx.Err() != nil {
		return false
	}
	s, e := os.Stat(path)
	if e != nil || !matches(s, d.stamp) {
		return false
	}
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, checkedReader{ctx, io.LimitReader(f, d.Size+1)})
	after, statErr := os.Stat(path)
	return e == nil && statErr == nil && matches(s, after) && n == d.Size && bytes.Equal(h.Sum(nil), d.hash[:])
}
func Read(path, mode string, preview *Document) (*Document, error) {
	if e := Check(path); e != nil {
		return nil, e
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, Describe(e)
	}
	defer f.Close()
	s, e := f.Stat()
	if e != nil {
		return nil, Describe(e)
	}
	if s.Size() > Limit {
		return nil, fmt.Errorf("文件大小 %d 字节，超过每侧 %d MiB 上限", s.Size(), Limit>>20)
	}
	// 读取时同时计算原始字节指纹。UTF-8 正文直接复用构建器的只读字符串。
	var buf strings.Builder
	buf.Grow(int(s.Size()) + 1)
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(&buf, h), io.LimitReader(f, s.Size()+1))
	if n > Limit {
		// 读取期间增长时缓冲区只多读一个字节，不能把它当成最终大小。
		return nil, fmt.Errorf("已读取 %d 字节，超过每侧 %d MiB 上限", n, Limit>>20)
	}
	if e != nil {
		return nil, Describe(e)
	}
	if n != s.Size() {
		return nil, Changed
	}
	d := &Document{Size: s.Size(), stamp: s}
	copy(d.hash[:], h.Sum(nil))
	if preview != nil && !preview.SameSnapshot(d) {
		return nil, errors.New("文件已变化，请重新预览")
	}
	if !d.Fresh(path) {
		return nil, Changed
	}
	if e = d.decode(buf.String(), mode); e != nil {
		return nil, e
	}
	return d, nil
}
func (d *Document) decode(b, mode string) error {
	auto := mode == "" || mode == Encodings[0]
	for i, bom := range []string{"\xef\xbb\xbf", "\xff\xfe", "\xfe\xff"} {
		if strings.HasPrefix(b, bom) && (auto || mode == Encodings[i+1]) {
			mode = Encodings[i+1]
			b = b[len(bom):]
			d.BOM = true
			break
		}
	}
	if auto && !d.BOM {
		mode = "UTF-8"
	}
	d.Encoding = mode
	switch mode {
	case "UTF-8":
		if !utf8.ValidString(b) {
			if auto && !d.BOM {
				return errors.New("请选择文件编码")
			}
			return invalid
		}
		d.Text = b
	case "UTF-16 LE", "UTF-16 BE":
		if len(b)%2 != 0 {
			return invalid
		}
		bigEndian := mode == "UTF-16 BE"
		var out strings.Builder
		out.Grow(len(b))
		var high rune
		for i := 0; i < len(b); i += 2 {
			lo, hi := b[i], b[i+1]
			if bigEndian {
				lo, hi = hi, lo
			}
			x := rune(lo) | rune(hi)<<8
			if high != 0 {
				if x < 0xdc00 || x > 0xdfff {
					return invalid
				}
				x = utf16.DecodeRune(high, x)
				high = 0
			} else if x >= 0xd800 && x <= 0xdbff {
				high = x
				continue
			} else if utf16.IsSurrogate(x) {
				return invalid
			}
			out.WriteRune(x)
		}
		if high != 0 {
			return invalid
		}
		d.Text = out.String()
	default:
		enc := map[string]encoding.Encoding{"Big5": traditionalchinese.Big5, "GB18030": simplifiedchinese.GB18030, "Windows-1252": charmap.Windows1252}[mode]
		if enc == nil {
			return errors.New("不支持此编码")
		}
		var out strings.Builder
		// 常见 GB18030 和 Big5 汉字从双字节转为三个 UTF-8 字节。
		size := len(b)
		if mode != "Windows-1252" {
			size += size / 2
		}
		out.Grow(size)
		if _, e := io.Copy(&out, enc.NewDecoder().Reader(strings.NewReader(b))); e != nil {
			return invalid
		}
		// 传统编码解码器会静默替换非法字节，出现替换字符时再做回编码检查。
		d.Text = out.String()
		if strings.ContainsRune(d.Text, utf8.RuneError) {
			back, e := enc.NewEncoder().String(d.Text)
			if e != nil || b != back {
				return invalid
			}
		}
	}
	if strings.IndexByte(d.Text, 0) >= 0 {
		return errors.New("含 NUL，可能是二进制文件，请更换编码或文件")
	}
	d.index()
	return nil
}

// FromText 为已验证的剪贴板原文建索引。开头的 U+FEFF 是文本字符，不能按文件 BOM 剥离。
func FromText(text string) *Document {
	d := &Document{Text: text, Size: int64(len(text)), Encoding: "UTF-8"}
	d.index()
	return d
}

func (d *Document) index() {
	d.ends = make([]int32, 0, strings.Count(d.Text, "\n")+1)
	for i, r := range d.Text {
		switch r {
		case '\r':
			if i+1 < len(d.Text) && d.Text[i+1] == '\n' {
				continue
			}
			d.CR++
			d.ends = append(d.ends, int32(i+1))
		case '\n':
			if i > 0 && d.Text[i-1] == '\r' {
				d.CRLF++
			} else {
				d.LF++
			}
			d.ends = append(d.ends, int32(i+1))
		case '\t':
		case utf8.RuneError:
			d.Replacement++
		default:
			if unicode.IsControl(r) {
				d.Controls++
			}
		}
	}
	if len(d.Text) > 0 && (len(d.ends) == 0 || int(d.ends[len(d.ends)-1]) < len(d.Text)) {
		d.ends = append(d.ends, int32(len(d.Text)))
	}
	for i := 1; i <= d.Count(); i++ {
		s, _ := d.Line(i)
		d.indexLine(i, s)
	}
}

// Between 直接切取两处字节位置之间的原文，跨行时保留每个物理行结束符。
func (d *Document) Between(a, b Hit) string {
	if a.Line < 1 || b.Line < 1 || a.Line > d.Count() || b.Line > d.Count() {
		return ""
	}
	offset := func(p Hit) int {
		end := int(d.ends[p.Line-1])
		start := 0
		if p.Line > 1 {
			start = int(d.ends[p.Line-2])
		}
		return start + min(end-start, max(0, p.Start))
	}
	x, y := offset(a), offset(b)
	return d.Text[min(x, y):max(x, y)]
}
