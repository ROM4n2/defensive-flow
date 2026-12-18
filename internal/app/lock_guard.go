package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var errRunGuardBusy = errors.New("run directory already guarded")

// guardRunDir 由 OS 持有到文件关闭或进程退出。所有写入与恢复共用一个
// 固定文件；不得删除该文件，否则旧句柄和新文件可能各自获得排他锁。
func guardRunDir(runDir string) (*os.File, error) {
	path := filepath.Join(runDir, "run.lock.guard")
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("run lock guard is not a regular file: %s", path)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockRunGuard(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func runGuardError(runDir string, err error) *AppError {
	if errors.Is(err, errRunGuardBusy) {
		return appErr("run_locked", "当前运行目录正在写入或恢复，请刷新后重试", err.Error(), filepath.Join(runDir, "run.lock"), true)
	}
	return appErr("input", "无法获取运行目录互斥锁", err.Error(), filepath.Join(runDir, "run.lock.guard"), false)
}
