package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	acceptanceVerifyLockName  = "verify.lock"
	acceptanceVerifyLockStale = 15 * time.Minute
)

func acceptanceVerifyBusyErr() error {
	return appErr("input", "当前支流已在验证中", "", "", true)
}

func tryCreateVerifyLockFile(path, token string) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, writeErr := f.WriteString(token)
			closeErr := f.Close()
			if writeErr != nil {
				_ = os.Remove(path)
				return false, writeErr
			}
			if closeErr != nil {
				_ = os.Remove(path)
				return false, closeErr
			}
			return true, nil
		}
		if !os.IsExist(err) {
			return false, err
		}
		info, statErr := os.Stat(path)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				continue
			}
			return false, statErr
		}
		if time.Since(info.ModTime()) <= acceptanceVerifyLockStale {
			return false, nil
		}
		if rmErr := os.Remove(path); rmErr != nil && !os.IsNotExist(rmErr) {
			return false, rmErr
		}
	}
	return false, nil
}

func removeVerifyLockFile(path, token string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if strings.TrimSpace(string(data)) != token {
		return
	}
	_ = os.Remove(path)
}

// acquireAcceptanceVerifyLock 串行化同一支流的验收执行与人工确认：
// - 进程内复用 RunTributaryVerify 的 :verify 互斥锁；
// - 进程外使用 acceptance/verify.lock 持久互斥（15 分钟陈旧锁回收），覆盖 CLI 与桌面端跨进程边界。
// mode: "try" 立即返回 busy；"skip" 返回 acquired=false；"block" 在 5 秒内等待释放。
func (s *Service) acquireAcceptanceVerifyLock(ctx context.Context, sessionID, tribID, tribDir, mode string) (func(), bool, error) {
	key := tributaryRuntimeKey(sessionID, tribID)
	mu := s.sessionFileMu(key + ":verify")
	switch mode {
	case "try":
		if !mu.TryLock() {
			return nil, false, acceptanceVerifyBusyErr()
		}
	case "skip":
		if !mu.TryLock() {
			return nil, false, nil
		}
	default:
		mu.Lock()
	}
	path := filepath.Join(acceptanceRoot(tribDir), acceptanceVerifyLockName)
	token := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	deadline := time.Now().Add(5 * time.Second)
	for {
		acquired, err := tryCreateVerifyLockFile(path, token)
		if err != nil {
			mu.Unlock()
			return nil, false, err
		}
		if acquired {
			release := func() {
				removeVerifyLockFile(path, token)
				mu.Unlock()
			}
			return release, true, nil
		}
		if mode == "skip" {
			mu.Unlock()
			return nil, false, nil
		}
		if mode == "try" {
			mu.Unlock()
			return nil, false, acceptanceVerifyBusyErr()
		}
		if ctx != nil && ctx.Err() != nil {
			mu.Unlock()
			return nil, false, ctx.Err()
		}
		if time.Now().After(deadline) {
			mu.Unlock()
			return nil, false, acceptanceVerifyBusyErr()
		}
		time.Sleep(50 * time.Millisecond)
	}
}
