package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type lockSnapshot struct {
	exists bool
	raw    []byte
	info   LockInfo
}

type lockAuditEntry struct {
	Timestamp    time.Time `json:"timestamp"`
	Source       string    `json:"source"`
	Forced       bool      `json:"forced"`
	Reason       string    `json:"reason"`
	PreviousLock LockInfo  `json:"previous_lock"`
}

func newLockID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func (s *Service) currentHost() string {
	if s.hostname == nil {
		return ""
	}
	host, err := s.hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(host)
}

func (s *Service) processAliveProbe() func(pid int) (bool, bool) {
	if s.processAlive != nil {
		return s.processAlive
	}
	return isProcessAlive
}

func classifyLockStatus(rec lockRecord, host string, probe func(pid int) (bool, bool)) LockStatus {
	if rec.PID <= 0 || strings.TrimSpace(rec.Host) == "" || strings.TrimSpace(rec.LockID) == "" {
		return LockUnknown
	}
	if host == "" || !strings.EqualFold(strings.TrimSpace(rec.Host), host) {
		return LockUnknown
	}
	alive, known := probe(rec.PID)
	if !known {
		return LockUnknown
	}
	if alive {
		return LockActive
	}
	return LockStale
}

func (s *Service) readLockSnapshot(runDir string) lockSnapshot {
	lockPath := filepath.Join(runDir, "run.lock")
	stat, err := os.Lstat(lockPath)
	if err != nil {
		if os.IsNotExist(err) {
			return lockSnapshot{info: LockInfo{Status: LockUnlocked}}
		}
		return lockSnapshot{exists: true, info: LockInfo{Held: true, Status: LockUnknown}}
	}
	if !stat.Mode().IsRegular() {
		return lockSnapshot{exists: true, info: LockInfo{Held: true, Status: LockUnknown}}
	}
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return lockSnapshot{exists: true, info: LockInfo{Held: true, Status: LockUnknown}}
	}
	var rec lockRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return lockSnapshot{
			exists: true,
			raw:    data,
			info:   LockInfo{Held: true, Status: LockUnknown},
		}
	}
	status := classifyLockStatus(rec, s.currentHost(), s.processAliveProbe())
	return lockSnapshot{
		exists: true,
		raw:    data,
		info: LockInfo{
			Held:      true,
			Status:    status,
			PID:       rec.PID,
			Host:      rec.Host,
			LockID:    rec.LockID,
			Source:    rec.Source,
			Operation: rec.Operation,
			StartedAt: rec.StartedAt,
		},
	}
}

func (s *Service) inspectLockFile(runDir string) LockInfo {
	return s.readLockSnapshot(runDir).info
}

func (s *Service) acquireRunLock(runDir, source, operation string) (func(), error) {
	if strings.TrimSpace(source) == "" {
		source = "app"
	}
	lockPath := filepath.Join(runDir, "run.lock")
	lockID, err := newLockID()
	if err != nil {
		return nil, appErr("input", "生成运行锁标识失败", err.Error(), lockPath, false)
	}
	rec := lockRecord{
		PID:       os.Getpid(),
		Host:      s.currentHost(),
		LockID:    lockID,
		Source:    source,
		Operation: operation,
		StartedAt: s.now(),
	}
	payload, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if os.IsExist(err) {
			info := s.inspectLockFile(runDir)
			detail := fmt.Sprintf("目录 %s 已被锁占用", runDir)
			if info.PID > 0 {
				detail = fmt.Sprintf("PID=%d 来源=%s 操作=%s 开始时间=%s", info.PID, info.Source, info.Operation, info.StartedAt.Format(time.RFC3339))
			}
			lockedErr := appErr("run_locked", "当前运行目录正被另一进程占用，请刷新后重试", detail, lockPath, true)
			if info.Status == LockStale {
				lockedErr.Message = "当前运行目录存在已失活的残留锁，请先安全解锁后再重试"
				lockedErr.SuggestedAction = ActionUnlockStale
			}
			return nil, lockedErr
		}
		return nil, appErr("input", "无法创建运行目录写锁", err.Error(), lockPath, false)
	}
	if _, err := f.Write(payload); err != nil {
		_ = f.Close()
		_ = os.Remove(lockPath)
		return nil, appErr("input", "写入运行锁失败", err.Error(), lockPath, false)
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		_ = os.Remove(lockPath)
		return nil, appErr("input", "刷盘运行锁失败", err.Error(), lockPath, false)
	}
	return func() {
		// 仅释放自己持有的锁；若期间被强制解锁并重新加锁，绝不再误删新锁。
		data, err := readRegularFile(lockPath)
		if err != nil {
			return
		}
		var current lockRecord
		if json.Unmarshal(data, &current) != nil {
			return
		}
		if current.LockID == lockID && current.PID == rec.PID {
			_ = os.Remove(lockPath)
		}
	}, nil
}

func (s *Service) lockActiveError(runDir string, info LockInfo) *AppError {
	lockPath := filepath.Join(runDir, "run.lock")
	detail := fmt.Sprintf("status=%s", info.Status)
	if info.PID > 0 {
		detail = fmt.Sprintf("status=%s pid=%d host=%s source=%s operation=%s", info.Status, info.PID, info.Host, info.Source, info.Operation)
	}
	return appErr("lock_active", "当前运行锁仍处于活动或未知状态，拒绝自动清理，请核实后使用强制解锁", detail, lockPath, false)
}

func appendLockAudit(runDir string, entry lockAuditEntry) (string, error) {
	auditPath := filepath.Join(runDir, "lock-audit.local.log")
	if stat, err := os.Lstat(auditPath); err == nil {
		if !stat.Mode().IsRegular() {
			return auditPath, appErr("evidence", "解锁审计日志不是普通文件", auditPath, auditPath, false)
		}
	} else if !os.IsNotExist(err) {
		return auditPath, appErr("evidence", "无法检查解锁审计日志", err.Error(), auditPath, false)
	}
	payload, err := json.Marshal(entry)
	if err != nil {
		return auditPath, appErr("evidence", "序列化解锁审计记录失败", err.Error(), auditPath, false)
	}
	payload = append(payload, '\n')
	f, err := os.OpenFile(auditPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return auditPath, appErr("evidence", "追加解锁审计日志失败", err.Error(), auditPath, false)
	}
	_, werr := f.Write(payload)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		return auditPath, appErr("evidence", "追加解锁审计日志失败", err.Error(), auditPath, false)
	}
	return auditPath, nil
}

// Unlock 安全清理运行目录的残留锁：默认仅允许清理已失活（stale）锁，
// active/unknown 锁必须显式传 Force 与非空 Reason，并在删除前复核锁文件未发生变化。
func (s *Service) Unlock(_ context.Context, req UnlockRequest) (UnlockResult, error) {
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return UnlockResult{}, err
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "app"
	}
	reason := strings.TrimSpace(req.Reason)
	lockPath := filepath.Join(resolvedDir, "run.lock")

	snap := s.readLockSnapshot(resolvedDir)
	if !snap.exists {
		view, err := s.Inspect(resolvedDir)
		if err != nil {
			return UnlockResult{}, err
		}
		return UnlockResult{
			RunDir:      resolvedDir,
			Unlocked:    false,
			Previous:    snap.info,
			CurrentView: view,
		}, nil
	}
	if snap.info.Status != LockStale {
		if !req.Force {
			return UnlockResult{}, s.lockActiveError(resolvedDir, snap.info)
		}
		if reason == "" {
			return UnlockResult{}, appErr("input", "强制解锁必须填写非空原因", "active/unknown 锁需明确填写 --reason", lockPath, false)
		}
	}

	if s.beforeLockRemove != nil {
		s.beforeLockRemove()
	}
	current := s.readLockSnapshot(resolvedDir)
	if !current.exists || !bytes.Equal(current.raw, snap.raw) || current.info.LockID != snap.info.LockID {
		return UnlockResult{}, appErr("run_locked", "运行锁在解锁前已发生变化，可能已被其他进程重新占用，请刷新后重试", lockPath, lockPath, true)
	}
	if err := os.Remove(lockPath); err != nil {
		if os.IsNotExist(err) {
			return UnlockResult{}, appErr("run_locked", "运行锁在解锁前已发生变化，请刷新后重试", err.Error(), lockPath, true)
		}
		return UnlockResult{}, appErr("input", "删除运行锁失败", err.Error(), lockPath, false)
	}

	auditPath, auditErr := appendLockAudit(resolvedDir, lockAuditEntry{
		Timestamp:    s.now(),
		Source:       source,
		Forced:       req.Force,
		Reason:       reason,
		PreviousLock: snap.info,
	})
	view, inspectErr := s.Inspect(resolvedDir)
	result := UnlockResult{
		RunDir:      resolvedDir,
		Unlocked:    true,
		Forced:      req.Force,
		Previous:    snap.info,
		AuditLog:    auditPath,
		CurrentView: view,
	}
	if auditErr != nil {
		return result, auditErr
	}
	if inspectErr != nil {
		return result, inspectErr
	}
	return result, nil
}
