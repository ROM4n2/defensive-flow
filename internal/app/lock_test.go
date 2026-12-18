package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type auditRecordForTest struct {
	Timestamp    time.Time `json:"timestamp"`
	Source       string    `json:"source"`
	Forced       bool      `json:"forced"`
	Reason       string    `json:"reason"`
	PreviousLock LockInfo  `json:"previous_lock"`
}

func newLockTestRun(t *testing.T) (*Service, string, string) {
	t.Helper()
	repo, out, task := makeRepoFixture(t, false)
	svc := NewService(nil)
	view, err := svc.Init(context.Background(), InitRequest{Repo: repo, OutDir: out, Builder: "codex", Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	return svc, out, view.SpecSHA256
}

func writeLockRecord(t *testing.T, runDir string, rec lockRecord) []byte {
	t.Helper()
	payload, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "run.lock"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	return payload
}

func readAuditRecords(t *testing.T, runDir string) []auditRecordForTest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(runDir, "lock-audit.local.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	records := make([]auditRecordForTest, 0, len(lines))
	for _, line := range lines {
		var rec auditRecordForTest
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("invalid audit line %q: %v", line, err)
		}
		records = append(records, rec)
	}
	return records
}

func TestLockStatusProbeMatrixAndCanUnlockStale(t *testing.T) {
	svc, out, _ := newLockTestRun(t)
	svc.hostname = func() (string, error) { return "host-a", nil }

	probeAlive, probeKnown, probeCalls := true, true, 0
	svc.processAlive = func(pid int) (bool, bool) {
		probeCalls++
		return probeAlive, probeKnown
	}

	started := time.Date(2026, 12, 18, 3, 30, 0, 0, time.UTC)
	unlocked, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if unlocked.Lock.Held || unlocked.Lock.Status != LockUnlocked || unlocked.Actions.CanUnlockStale {
		t.Fatalf("expected unlocked state, got lock=%+v actions=%+v", unlocked.Lock, unlocked.Actions)
	}

	payload := writeLockRecord(t, out, lockRecord{
		PID:       111,
		Host:      "host-a",
		LockID:    "lock-111",
		Source:    "cli",
		Operation: "step",
		StartedAt: started,
	})
	if string(payload) == "" {
		t.Fatal("expected lock payload")
	}

	check := func(name string, alive, known bool, wantStatus LockStatus) RunView {
		t.Helper()
		probeAlive, probeKnown = alive, known
		view, err := svc.Inspect(out)
		if err != nil {
			t.Fatalf("%s: inspect failed: %v", name, err)
		}
		if !view.Lock.Held || view.Lock.Status != wantStatus {
			t.Fatalf("%s: expected held status %q, got %+v", name, wantStatus, view.Lock)
		}
		wantUnlock := wantStatus == LockStale
		if view.Actions.CanUnlockStale != wantUnlock {
			t.Fatalf("%s: CanUnlockStale = %v, want %v", name, view.Actions.CanUnlockStale, wantUnlock)
		}
		if view.Actions.CanConfirmTask || view.Actions.CanExecuteStep || view.Actions.CanConfirmDelivery {
			t.Fatalf("%s: held lock must disable stage actions, got %+v", name, view.Actions)
		}
		return view
	}

	activeView := check("alive", true, true, LockActive)
	if activeView.Lock.PID != 111 || activeView.Lock.Host != "host-a" || activeView.Lock.LockID != "lock-111" ||
		activeView.Lock.Source != "cli" || activeView.Lock.Operation != "step" || !activeView.Lock.StartedAt.Equal(started) {
		t.Fatalf("unexpected active lock fields: %+v", activeView.Lock)
	}
	staleView := check("dead", false, true, LockStale)
	rawLock, err := json.Marshal(staleView.Lock)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawLock), `"status":"stale"`) {
		t.Fatalf("lock status must be part of json: %s", rawLock)
	}
	check("probe-unknown", false, false, LockUnknown)
	check("probe-alive-unknown", true, false, LockUnknown)

	// 跨主机锁即便探针认为进程已退出，也必须保守判为 unknown 且不调用本机探针。
	crossPayload := writeLockRecord(t, out, lockRecord{
		PID:       222,
		Host:      "host-b",
		LockID:    "lock-222",
		Source:    "cli",
		Operation: "step",
		StartedAt: started,
	})
	callsBefore := probeCalls
	probeAlive, probeKnown = false, true
	crossView, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if crossView.Lock.Status != LockUnknown || crossView.Actions.CanUnlockStale || probeCalls != callsBefore {
		t.Fatalf("cross-host lock must be unknown without probing: lock=%+v calls=%d/%d", crossView.Lock, probeCalls, callsBefore)
	}
	if len(crossPayload) == 0 {
		t.Fatal("expected cross-host payload")
	}

	// 旧格式 run.lock 向下兼容：解析原字段但保守判 unknown。
	legacyPayload := `{"pid":424242,"source":"cli","operation":"step","started_at":"2026-12-16T15:00:00Z"}`
	if err := os.WriteFile(filepath.Join(out, "run.lock"), []byte(legacyPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	legacyView, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if !legacyView.Lock.Held || legacyView.Lock.Status != LockUnknown || legacyView.Lock.PID != 424242 ||
		legacyView.Lock.Source != "cli" || legacyView.Lock.Operation != "step" || legacyView.Lock.StartedAt.IsZero() {
		t.Fatalf("unexpected legacy lock view: %+v", legacyView.Lock)
	}
	if legacyView.Actions.CanUnlockStale {
		t.Fatalf("legacy lock must not allow default unlock: %+v", legacyView.Actions)
	}

	// 损坏或非普通锁文件同样保守判 unknown。
	if err := os.WriteFile(filepath.Join(out, "run.lock"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	corruptView, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if !corruptView.Lock.Held || corruptView.Lock.Status != LockUnknown || corruptView.Actions.CanUnlockStale {
		t.Fatalf("corrupt lock must be unknown: %+v", corruptView)
	}
}

func TestAcquireRunLockSuggestedActionForStaleAndActive(t *testing.T) {
	svc, out, specSHA := newLockTestRun(t)
	svc.hostname = func() (string, error) { return "host-a", nil }
	probeAlive := false
	svc.processAlive = func(pid int) (bool, bool) { return probeAlive, true }

	started := time.Date(2026, 12, 18, 4, 0, 0, 0, time.UTC)
	stalePayload := writeLockRecord(t, out, lockRecord{
		PID:       4242,
		Host:      "host-a",
		LockID:    "stale-lock",
		Source:    "cli",
		Operation: "step",
		StartedAt: started,
	})
	runJSONBefore, err := os.ReadFile(filepath.Join(out, "run.json"))
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.ConfirmTask(context.Background(), out, specSHA)
	var appErrObj *AppError
	if !errors.As(err, &appErrObj) || appErrObj.Code != "run_locked" || !appErrObj.Retryable {
		t.Fatalf("expected retryable run_locked for stale lock, got %+v (%v)", appErrObj, err)
	}
	if appErrObj.SuggestedAction != ActionUnlockStale {
		t.Fatalf("stale run_locked must suggest unlock_stale, got %+v", appErrObj)
	}
	if !strings.Contains(appErrObj.Detail, "4242") {
		t.Fatalf("expected holder PID in detail, got %+v", appErrObj)
	}
	lockAfter, err := os.ReadFile(filepath.Join(out, "run.lock"))
	if err != nil || !bytes.Equal(lockAfter, stalePayload) {
		t.Fatalf("stale lock must not be stolen silently: err=%v body=%q", err, lockAfter)
	}
	runJSONAfter, err := os.ReadFile(filepath.Join(out, "run.json"))
	if err != nil || !bytes.Equal(runJSONAfter, runJSONBefore) {
		t.Fatalf("run.json must stay unchanged after lock conflict: err=%v", err)
	}

	// 活锁返回 run_locked + refresh，而非 unlock_stale。
	writeLockRecord(t, out, lockRecord{
		PID:       4243,
		Host:      "host-a",
		LockID:    "active-lock",
		Source:    "desktop",
		Operation: "step",
		StartedAt: started,
	})
	probeAlive = true
	_, err = svc.ConfirmTask(context.Background(), out, specSHA)
	appErrObj = nil
	if !errors.As(err, &appErrObj) || appErrObj.Code != "run_locked" || appErrObj.SuggestedAction != ActionRefresh {
		t.Fatalf("active run_locked must suggest refresh, got %+v (%v)", appErrObj, err)
	}
	if _, statErr := os.Lstat(filepath.Join(out, "run.lock")); statErr != nil {
		t.Fatalf("active lock must remain after conflict: %v", statErr)
	}
}

func TestUnlockStaleWritesAuditAndKeepsReplayValid(t *testing.T) {
	svc, out, _ := newLockTestRun(t)
	svc.hostname = func() (string, error) { return "host-a", nil }
	svc.processAlive = func(pid int) (bool, bool) { return false, true }
	svc.now = func() time.Time { return time.Date(2026, 12, 18, 5, 0, 0, 0, time.UTC) }

	runJSONBefore, err := os.ReadFile(filepath.Join(out, "run.json"))
	if err != nil {
		t.Fatal(err)
	}

	// 无锁时幂等返回 unlocked=false，不写审计日志。
	noLockResult, err := svc.Unlock(context.Background(), UnlockRequest{RunDir: out, Source: "cli"})
	if err != nil {
		t.Fatal(err)
	}
	if noLockResult.Unlocked || noLockResult.Forced || noLockResult.Previous.Held || noLockResult.Previous.Status != LockUnlocked {
		t.Fatalf("unexpected no-lock unlock result: %+v", noLockResult)
	}
	if noLockResult.AuditLog != "" {
		t.Fatalf("no-lock unlock must not report audit log: %+v", noLockResult)
	}
	if _, err := os.Lstat(filepath.Join(out, "lock-audit.local.log")); !os.IsNotExist(err) {
		t.Fatalf("no-lock unlock must not create audit file, stat err=%v", err)
	}
	if noLockResult.CurrentView.RunDir != out || noLockResult.CurrentView.Stage == "" {
		t.Fatalf("unexpected no-lock current view: %+v", noLockResult.CurrentView)
	}

	started := time.Date(2026, 12, 18, 4, 30, 0, 0, time.UTC)
	writeLockRecord(t, out, lockRecord{
		PID:       5150,
		Host:      "host-a",
		LockID:    "stale-5150",
		Source:    "cli",
		Operation: "step",
		StartedAt: started,
	})
	result, err := svc.Unlock(context.Background(), UnlockRequest{RunDir: out, Source: "cli"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Unlocked || result.Forced {
		t.Fatalf("unexpected stale unlock result: %+v", result)
	}
	if result.RunDir != out || result.Previous.Held != true || result.Previous.Status != LockStale ||
		result.Previous.PID != 5150 || result.Previous.Host != "host-a" || result.Previous.LockID != "stale-5150" ||
		result.Previous.Source != "cli" || result.Previous.Operation != "step" || !result.Previous.StartedAt.Equal(started) {
		t.Fatalf("unexpected previous lock info: %+v", result.Previous)
	}
	auditPath := filepath.Join(out, "lock-audit.local.log")
	if result.AuditLog != auditPath {
		t.Fatalf("unexpected audit log path: %q", result.AuditLog)
	}
	if _, err := os.Lstat(filepath.Join(out, "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("stale lock must be removed, stat err=%v", err)
	}
	if result.CurrentView.Lock.Held || result.CurrentView.Lock.Status != LockUnlocked || result.CurrentView.Actions.CanUnlockStale {
		t.Fatalf("current view must reflect unlocked state: %+v", result.CurrentView)
	}
	records := readAuditRecords(t, out)
	if len(records) != 1 {
		t.Fatalf("expected one audit record, got %+v", records)
	}
	rec := records[0]
	if rec.Timestamp.IsZero() || rec.Source != "cli" || rec.Forced || rec.Reason != "" ||
		rec.PreviousLock.PID != 5150 || rec.PreviousLock.LockID != "stale-5150" || rec.PreviousLock.Status != LockStale {
		t.Fatalf("unexpected audit record: %+v", rec)
	}
	runJSONAfter, err := os.ReadFile(filepath.Join(out, "run.json"))
	if err != nil || !bytes.Equal(runJSONAfter, runJSONBefore) {
		t.Fatalf("unlock must not modify run.json: err=%v", err)
	}
	inspected, err := svc.Inspect(out)
	if err != nil {
		t.Fatalf("inspect after unlock must pass replay validation: %v", err)
	}
	if inspected.Lock.Held || inspected.Lock.Status != LockUnlocked {
		t.Fatalf("unexpected inspected lock after unlock: %+v", inspected.Lock)
	}
}

func TestUnlockRefusesActiveAndUnknownWithoutForceAndAllowsForced(t *testing.T) {
	svc, out, _ := newLockTestRun(t)
	svc.hostname = func() (string, error) { return "host-a", nil }
	svc.processAlive = func(pid int) (bool, bool) { return true, true }
	started := time.Date(2026, 12, 18, 6, 0, 0, 0, time.UTC)

	writeLockRecord(t, out, lockRecord{
		PID:       6001,
		Host:      "host-a",
		LockID:    "active-6001",
		Source:    "desktop",
		Operation: "step",
		StartedAt: started,
	})
	_, err := svc.Unlock(context.Background(), UnlockRequest{RunDir: out, Source: "cli"})
	var appErrObj *AppError
	if !errors.As(err, &appErrObj) || appErrObj.Code != "lock_active" || appErrObj.SuggestedAction != ActionRefresh {
		t.Fatalf("active lock must refuse with lock_active+refresh, got %+v (%v)", appErrObj, err)
	}
	if _, statErr := os.Lstat(filepath.Join(out, "run.lock")); statErr != nil {
		t.Fatalf("active lock must remain after refusal: %v", statErr)
	}

	_, err = svc.Unlock(context.Background(), UnlockRequest{RunDir: out, Force: true, Reason: "   ", Source: "cli"})
	if err == nil {
		t.Fatal("force unlock without reason must fail")
	}
	if _, statErr := os.Lstat(filepath.Join(out, "run.lock")); statErr != nil {
		t.Fatalf("active lock must remain after missing-reason refusal: %v", statErr)
	}
	if _, statErr := os.Lstat(filepath.Join(out, "lock-audit.local.log")); !os.IsNotExist(statErr) {
		t.Fatalf("refused unlock must not create audit log, stat err=%v", statErr)
	}

	forced, err := svc.Unlock(context.Background(), UnlockRequest{RunDir: out, Force: true, Reason: "已确认持有进程退出", Source: "cli"})
	if err != nil {
		t.Fatal(err)
	}
	if !forced.Unlocked || !forced.Forced || forced.Previous.Status != LockActive || forced.Previous.PID != 6001 {
		t.Fatalf("unexpected forced unlock result: %+v", forced)
	}
	records := readAuditRecords(t, out)
	if len(records) != 1 || !records[0].Forced || records[0].Reason != "已确认持有进程退出" || records[0].Source != "cli" || records[0].PreviousLock.Status != LockActive {
		t.Fatalf("unexpected forced audit record: %+v", records)
	}

	// 旧格式（unknown）锁默认必须拒绝，带 Force+Reason 才允许清理。
	legacyPayload := `{"pid":6002,"source":"cli","operation":"step","started_at":"2026-12-18T06:00:00Z"}`
	if err := os.WriteFile(filepath.Join(out, "run.lock"), []byte(legacyPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Unlock(context.Background(), UnlockRequest{RunDir: out, Source: "cli"})
	appErrObj = nil
	if !errors.As(err, &appErrObj) || appErrObj.Code != "lock_active" {
		t.Fatalf("unknown lock must refuse with lock_active, got %+v (%v)", appErrObj, err)
	}
	forcedLegacy, err := svc.Unlock(context.Background(), UnlockRequest{RunDir: out, Force: true, Reason: "人工核实旧锁", Source: "cli"})
	if err != nil {
		t.Fatal(err)
	}
	if !forcedLegacy.Unlocked || !forcedLegacy.Forced || forcedLegacy.Previous.Status != LockUnknown || forcedLegacy.Previous.PID != 6002 {
		t.Fatalf("unexpected forced legacy unlock result: %+v", forcedLegacy)
	}
	records = readAuditRecords(t, out)
	if len(records) != 2 || records[1].PreviousLock.Status != LockUnknown || records[1].Reason != "人工核实旧锁" {
		t.Fatalf("unexpected audit records after legacy unlock: %+v", records)
	}
	if inspected, err := svc.Inspect(out); err != nil || inspected.Lock.Held {
		t.Fatalf("inspect after forced legacy unlock failed: view=%+v err=%v", inspected, err)
	}
}

func TestUnlockRefusesWhenLockChangesBeforeRemoval(t *testing.T) {
	svc, out, _ := newLockTestRun(t)
	svc.hostname = func() (string, error) { return "host-a", nil }
	probeAlive := false
	svc.processAlive = func(pid int) (bool, bool) { return probeAlive, true }
	started := time.Date(2026, 12, 18, 7, 0, 0, 0, time.UTC)

	writeLockRecord(t, out, lockRecord{
		PID:       7001,
		Host:      "host-a",
		LockID:    "stale-7001",
		Source:    "cli",
		Operation: "step",
		StartedAt: started,
	})
	newPayload := writeLockRecord(t, out, lockRecord{
		PID:       7002,
		Host:      "host-a",
		LockID:    "winner-7002",
		Source:    "desktop",
		Operation: "step",
		StartedAt: started.Add(time.Minute),
	})
	// 还原原始失活锁作为 Unlock 的初始快照，并在删除前竞态窗口写入新锁。
	oldPayload := writeLockRecord(t, out, lockRecord{
		PID:       7001,
		Host:      "host-a",
		LockID:    "stale-7001",
		Source:    "cli",
		Operation: "step",
		StartedAt: started,
	})
	if bytes.Equal(oldPayload, newPayload) {
		t.Fatal("test setup must produce distinct lock payloads")
	}
	hookCalls := 0
	svc.beforeLockRemove = func() {
		hookCalls++
		probeAlive = true
		if err := os.WriteFile(filepath.Join(out, "run.lock"), newPayload, 0o600); err != nil {
			t.Fatalf("failed to replace lock in race hook: %v", err)
		}
	}

	_, err := svc.Unlock(context.Background(), UnlockRequest{RunDir: out, Source: "cli"})
	var appErrObj *AppError
	if !errors.As(err, &appErrObj) || appErrObj.Code != "run_locked" || !appErrObj.Retryable || appErrObj.SuggestedAction != ActionRefresh {
		t.Fatalf("expected retryable run_locked on lock change, got %+v (%v)", appErrObj, err)
	}
	if hookCalls != 1 {
		t.Fatalf("expected one race hook invocation, got %d", hookCalls)
	}
	remaining, err := os.ReadFile(filepath.Join(out, "run.lock"))
	if err != nil || !bytes.Equal(remaining, newPayload) {
		t.Fatalf("new lock must be preserved intact: err=%v body=%q", err, remaining)
	}
	if _, err := os.Lstat(filepath.Join(out, "lock-audit.local.log")); !os.IsNotExist(err) {
		t.Fatalf("failed unlock must not write audit log, stat err=%v", err)
	}
	view, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if view.Lock.LockID != "winner-7002" || view.Lock.Status != LockActive || view.Actions.CanUnlockStale {
		t.Fatalf("unexpected view after preserved new lock: lock=%+v actions=%+v", view.Lock, view.Actions)
	}
}

func TestProcessAliveSelfAndInvalidPID(t *testing.T) {
	alive, known := isProcessAlive(os.Getpid())
	if !alive || !known {
		t.Fatalf("current process must be alive and known, got alive=%v known=%v", alive, known)
	}
	alive, known = isProcessAlive(0)
	if alive || known {
		t.Fatalf("non-positive pid must be unknown/dead, got alive=%v known=%v", alive, known)
	}
}
