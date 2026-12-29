package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 在指定检查点触发真实取消，避免依赖机器速度或休眠时长。
type checkpointContext struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
}

func (c *checkpointContext) Err() error {
	c.remaining--
	if c.remaining == 0 {
		c.cancel()
	}
	return c.Context.Err()
}
func cancelAt(t *testing.T, n int) *checkpointContext {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	return &checkpointContext{ctx, cancel, n}
}

func TestComparisonCancellation(t *testing.T) {
	left := doc(t, strings.Repeat("a\nb\n", 8192))
	right := doc(t, strings.Repeat("b\na\n", 8192))
	d := [2]*Document{left, right}
	for _, rules := range []Rules{{}, {2: true}} {
		ctx := cancelAt(t, 4)
		if !Preview(ctx, d, rules, 0, 30).Empty() || ctx.Context.Err() != context.Canceled {
			t.Fatal("预览未被取消")
		}
		ctx = cancelAt(t, 5)
		if CompareContext(ctx, d, rules) != nil || ctx.Context.Err() != context.Canceled {
			t.Fatal("匹配阶段未停止")
		}
	}
	ctx := cancelAt(t, 4)
	if CompareContext(ctx, [2]*Document{left, left}, Rules{}) != nil || ctx.Context.Err() != context.Canceled {
		t.Fatal("共同前缀未停止")
	}
	res := Compare(d, Rules{})
	if res.Len() == 0 || len(res.Blocks) == 0 {
		t.Fatal("后续比较未恢复")
	}
	// 使用交替的相同与修改行，确保筛选阶段跨过多个取消检查点。
	res = Compare([2]*Document{left, doc(t, strings.Repeat("a\nc\n", 8192))}, Rules{})
	ctx = cancelAt(t, 3)
	if res.ViewContext(ctx, 1).Len() != 0 || ctx.Context.Err() != context.Canceled {
		t.Fatal("取消的筛选不应发布部分索引")
	}
}

func TestCancelFingerprint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample")
	if err := os.WriteFile(path, []byte(strings.Repeat("a\n", 128<<10)), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := Read(path, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := cancelAt(t, 3)
	if d.FreshContext(ctx, path) || ctx.Context.Err() != context.Canceled || !d.Fresh(path) {
		t.Fatal("指纹检查取消后快照应仍然有效")
	}
}
