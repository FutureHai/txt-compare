//go:build !darwin || !cgo

package finder

// DocumentCount 在没有原生事件信息的平台返回零。
func DocumentCount() int { return 0 }
