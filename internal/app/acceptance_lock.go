package app

import (
	"context"
	"path/filepath"
)

const acceptanceVerifyLockFile = "verify.flock"

func acceptanceVerifyBusyErr() error {
	return appErr("input", "当前支流已在验证中", "", "", true)
}

// acquireAcceptanceVerifyLock 串行化同一支流的验收执行、人工确认与汇流闸门：
// 底层由 gofrs/flock 提供内核级跨进程互斥（进程崩溃即自动释放，无需 15 分钟陈旧锁计时器）。
// 独立于 locks/tributary.flock，防止嵌套取锁死锁。
func (s *Service) acquireAcceptanceVerifyLock(ctx context.Context, sessionID, tribID, tribDir, mode string) (func(), bool, error) {
	key := tributaryRuntimeKey(sessionID, tribID) + ":verify"
	lockPath := filepath.Join(tribDir, "locks", acceptanceVerifyLockFile)
	release, acquired, err := s.acquireFileLock(ctx, key, lockPath, mode)
	if err != nil {
		if ae, ok := err.(*AppError); ok && ae.Code == "lock_active" {
			return nil, false, acceptanceVerifyBusyErr()
		}
		return nil, false, err
	}
	return release, acquired, nil
}
