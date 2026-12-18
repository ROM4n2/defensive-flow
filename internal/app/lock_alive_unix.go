//go:build !windows

package app

import (
	"errors"
	"syscall"
)

// isProcessAlive 使用 kill(pid, 0) 探测进程存活状态。
// EPERM 表示进程存在但无权发信号，保守判 active；仅 ESRCH 明确判 stale。
func isProcessAlive(pid int) (bool, bool) {
	if pid <= 0 {
		return false, false
	}
	err := syscall.Kill(pid, 0)
	switch {
	case err == nil:
		return true, true
	case errors.Is(err, syscall.EPERM):
		return true, true
	case errors.Is(err, syscall.ESRCH):
		return false, true
	default:
		return false, false
	}
}
