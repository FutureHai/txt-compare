package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkSnapshots 使用精确的原始字节数，包含读取、指纹和一次全文比较。
func BenchmarkSnapshots(b *testing.B) {
	for _, mb := range []int{1, 10, 50} {
		b.Run(fmt.Sprintf("%dMiB", mb), func(b *testing.B) {
			dir := b.TempDir()
			line := strings.Repeat("x", 79) + "\n"
			n := mb << 20
			data := []byte(strings.Repeat(line, n/80+1)[:n])
			var paths [2]string
			for i := range 2 {
				paths[i] = filepath.Join(dir, fmt.Sprint(i))
				data[n/2] = byte('A' + i)
				if e := os.WriteFile(paths[i], data, 0600); e != nil {
					b.Fatal(e)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				var docs [2]*Document
				for i, path := range paths {
					d, e := Read(path, "", nil)
					if e != nil {
						b.Fatal(e)
					}
					docs[i] = d
				}
				result := Compare(docs, Rules{})
				if len(result.Blocks) != 1 || result.Counts[Edit] != 1 {
					b.Fatal("未检测到单行修改")
				}
			}
		})
	}
}
