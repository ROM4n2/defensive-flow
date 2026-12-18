//go:build windows

package app

import (
	"errors"
	"syscall"
)

const (
	processQueryLimitedInformation uint32        = 0x1000
	stillActive                    uint32        = 259
	errorAccessDenied              syscall.Errno = 5
	errorInvalidParameter          syscall.Errno = 87
)

// isProcessAlive 使用 Windows 标准库查询 PID 存活状态。
// 仅当明确不存在或已退出时返回 alive=false, known=true；权限拒绝保守判 active，其余未知。
func isProcessAlive(pid int) (bool, bool) {
	if pid <= 0 {
		return false, false
	}
	handle, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) {
			switch errno {
			case errorInvalidParameter:
				return false, true
			case errorAccessDenied:
				return true, true
			}
		}
		return false, false
	}
	defer func() { _ = syscall.CloseHandle(handle) }()
	var exitCode uint32
	if err := syscall.GetExitCodeProcess(handle, &exitCode); err != nil {
		var errno syscall.Errno
		if errors.As(err, &errno) && errno == errorAccessDenied {
			return true, true
		}
		return false, false
	}
	return exitCode == stillActive, true
}
