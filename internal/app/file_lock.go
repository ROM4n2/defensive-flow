package app

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

const defaultFileLockWait = 5 * time.Second

func lockBusyErr(msg string) error {
	return appErr("lock_active", msg, "", "", true)
}

// acquireFileLock 使用进程内 mutex + github.com/gofrs/flock 实现跨进程崩溃自动释放锁。
// 约定：解锁时严禁删除 .flock 文件本身，避免竞态进程各自锁住不同 inode 破坏互斥性。
// mode: "try" 立即返回 busy；"skip" 返回 acquired=false；"block" 在 5s 内等待释放。
func (s *Service) acquireFileLock(ctx context.Context, memKey, lockPath, mode string) (func(), bool, error) {
	mu := s.sessionFileMu(memKey)
	switch mode {
	case "try":
		if !mu.TryLock() {
			return nil, false, lockBusyErr("当前支流正在处理中")
		}
	case "skip":
		if !mu.TryLock() {
			return nil, false, nil
		}
	default:
		mu.Lock()
	}

	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		mu.Unlock()
		return nil, false, err
	}
	fl := flock.New(lockPath)
	if mode == "try" || mode == "skip" {
		locked, err := fl.TryLock()
		if err != nil {
			mu.Unlock()
			return nil, false, err
		}
		if !locked {
			mu.Unlock()
			if mode == "skip" {
				return nil, false, nil
			}
			return nil, false, lockBusyErr("当前支流正在处理中")
		}
		return func() {
			_ = fl.Unlock()
			mu.Unlock()
		}, true, nil
	}

	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	waitCtx, cancel := context.WithTimeout(baseCtx, defaultFileLockWait)
	defer cancel()
	locked, err := fl.TryLockContext(waitCtx, 25*time.Millisecond)
	if err != nil {
		mu.Unlock()
		if baseCtx.Err() != nil {
			return nil, false, baseCtx.Err()
		}
		return nil, false, lockBusyErr("等待支流文件锁超时")
	}
	if !locked {
		mu.Unlock()
		return nil, false, lockBusyErr("等待支流文件锁超时")
	}
	return func() {
		_ = fl.Unlock()
		mu.Unlock()
	}, true, nil
}
