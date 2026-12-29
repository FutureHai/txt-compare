//go:build darwin && cgo

package finder

/*
#cgo LDFLAGS: -framework Foundation
long txt_compare_document_count(void);
*/
import "C"

// DocumentCount 仅在 AppKit 的打开回调内读取当前事件，不保存 Apple 事件或用户文档路径。
func DocumentCount() int { return int(C.txt_compare_document_count()) }
