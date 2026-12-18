package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type bridgeEvent struct {
	name    string
	payload any
}

func newContractService(t *testing.T) (*WorkbenchService, *[]bridgeEvent, *sync.Mutex) {
	t.Helper()
	var (
		mu     sync.Mutex
		events []bridgeEvent
	)
	svc := app.NewService(func(source string) (trial.Builder, error) {
		return &desktopStubBuilder{
			source: source,
			fn: func(_ context.Context, dir string, _ workflow.Task, _ string) error {
				return os.WriteFile(filepath.Join(dir, "p.go"), []byte("package desk\nfunc Value() int { return 2 }\n"), 0o600)
			},
		}, nil
	})
	wb := NewWorkbenchService(svc)
	wb.SetEmitter(func(name string, payload any) {
		mu.Lock()
		events = append(events, bridgeEvent{name: name, payload: payload})
		mu.Unlock()
	})
	return wb, &events, &mu
}

func writeBridgeLock(t *testing.T, outDir string, pid int, host, lockID string) []byte {
	t.Helper()
	payload := map[string]any{
		"pid":        pid,
		"host":       host,
		"lock_id":    lockID,
		"source":     "cli",
		"operation":  "step",
		"started_at": "2026-12-18T03:30:00Z",
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "run.lock"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return raw
}

func currentHostForBridgeTest(t *testing.T) string {
	t.Helper()
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		t.Fatalf("os.Hostname failed: host=%q err=%v", host, err)
	}
	return strings.TrimSpace(host)
}

func TestWorkbenchServiceReadLogDiffAndUnlockContract(t *testing.T) {
	repo, outDir, task := makeDesktopFixture(t)
	wb, events, eventsMu := newContractService(t)

	initRes := wb.Init(app.InitRequest{Repo: repo, OutDir: outDir, Builder: "claude", Task: &task})
	if initRes.Error != nil || initRes.View == nil {
		t.Fatalf("init failed: %+v", initRes)
	}
	if res := wb.ConfirmTask(outDir, initRes.View.SpecSHA256); res.Error != nil || res.View == nil {
		t.Fatalf("confirm failed: %+v", res)
	}
	stepRes := wb.ExecuteStep(app.StepRequest{RunDir: outDir})
	if stepRes.Error != nil || stepRes.View == nil || stepRes.View.Candidate == "" {
		t.Fatalf("step failed: %+v", stepRes)
	}

	// ReadLog 支持 diagnostic 与 tail，并透传 app.LogRequest/LogChunk 结构。
	diagPayload := strings.Repeat("D", 96) + "TAIL-END"
	diagPath := filepath.Join(outDir, "claude-1.local.log")
	if err := os.WriteFile(diagPath, []byte(diagPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	logRes := wb.ReadLog(app.LogRequest{RunDir: outDir, Attempt: 0, Stream: "diagnostic", Tail: 8})
	if logRes.Error != nil || logRes.Chunk == nil {
		t.Fatalf("ReadLog diagnostic/tail failed: %+v", logRes)
	}
	wantLog, err := os.Stat(diagPath)
	if err != nil {
		t.Fatal(err)
	}
	gotLog, err := os.Stat(logRes.Chunk.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(wantLog, gotLog) {
		t.Fatalf("ReadLog diagnostic path %q does not identify fixture %q", logRes.Chunk.Path, diagPath)
	}
	if logRes.Chunk.Content != "TAIL-END" || logRes.Chunk.Total != int64(len(diagPayload)) ||
		logRes.Chunk.Offset != int64(len(diagPayload)-8) || logRes.Chunk.Next != int64(len(diagPayload)) || !logRes.Chunk.EOF {
		t.Fatalf("unexpected diagnostic tail chunk: %+v", logRes.Chunk)
	}
	stdoutRes := wb.ReadLog(app.LogRequest{RunDir: outDir, Attempt: 1, Stream: "stdout"})
	if stdoutRes.Error != nil || stdoutRes.Chunk == nil || stdoutRes.Chunk.Content == "" {
		t.Fatalf("ReadLog stdout failed: %+v", stdoutRes)
	}
	badLog := wb.ReadLog(app.LogRequest{RunDir: outDir, Attempt: 1, Stream: "diagnostic", Offset: 1, Tail: 1})
	if badLog.Error == nil || badLog.Chunk != nil || badLog.Error.Code != "input" || badLog.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("ReadLog mutual exclusion must return input/fix_input: %+v", badLog)
	}

	// ReadCandidateDiff 复用 app.DiffView，默认对比 base..最新候选。
	diffRes := wb.ReadCandidateDiff(app.DiffRequest{RunDir: outDir})
	if diffRes.Error != nil || diffRes.Diff == nil {
		t.Fatalf("ReadCandidateDiff failed: %+v", diffRes)
	}
	if diffRes.Diff.Attempt != 1 || diffRes.Diff.Against != "base" || diffRes.Diff.ToSHA != stepRes.View.Candidate {
		t.Fatalf("unexpected diff identity: %+v", diffRes.Diff)
	}
	if len(diffRes.Diff.Files) != 1 || diffRes.Diff.Files[0].Path != "p.go" || !strings.Contains(diffRes.Diff.Patch, "Value") {
		t.Fatalf("unexpected diff content: %+v", diffRes.Diff)
	}
	diffJSON, err := json.Marshal(diffRes)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(diffJSON), `"diff":{`) {
		t.Fatalf("DiffResponse must serialize diff payload: %s", diffJSON)
	}

	// 未登记候选返回 stale_candidate + refresh；畸形候选返回 input + fix_input。
	staleDiff := wb.ReadCandidateDiff(app.DiffRequest{RunDir: outDir, Candidate: strings.Repeat("a", 40)})
	if staleDiff.Error == nil || staleDiff.Diff != nil || staleDiff.Error.Code != "stale_candidate" || staleDiff.Error.SuggestedAction != app.ActionRefresh {
		t.Fatalf("unexpected unregistered candidate error: %+v", staleDiff)
	}
	badDiff := wb.ReadCandidateDiff(app.DiffRequest{RunDir: outDir, Candidate: "not-a-sha"})
	if badDiff.Error == nil || badDiff.Error.Code != "input" || badDiff.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("unexpected malformed candidate error: %+v", badDiff)
	}

	host := currentHostForBridgeTest(t)
	const deadPID = 1 << 30
	writeBridgeLock(t, outDir, deadPID, host, "stale-bridge-lock")

	// Inspect 透传扩展后的 LockInfo 与 CanUnlockStale。
	inspected := wb.Inspect(outDir)
	if inspected.Error != nil || inspected.View == nil || inspected.View.Lock.Status != app.LockStale || !inspected.View.Actions.CanUnlockStale {
		t.Fatalf("expected stale lock view from bridge: %+v", inspected)
	}

	eventsMu.Lock()
	beforeUnlock := len(*events)
	eventsMu.Unlock()

	unlockRes := wb.Unlock(app.UnlockRequest{RunDir: outDir, Source: "cli"})
	if unlockRes.Error != nil || unlockRes.Unlock == nil {
		t.Fatalf("stale unlock through bridge failed: %+v", unlockRes)
	}
	if !unlockRes.Unlock.Unlocked || unlockRes.Unlock.Forced || unlockRes.Unlock.Previous.Status != app.LockStale ||
		unlockRes.Unlock.Previous.PID != deadPID || unlockRes.Unlock.Previous.LockID != "stale-bridge-lock" ||
		unlockRes.Unlock.CurrentView.Lock.Status != app.LockUnlocked || unlockRes.Unlock.CurrentView.Lock.Held ||
		unlockRes.Unlock.CurrentView.Actions.CanUnlockStale {
		t.Fatalf("unexpected unlock result: %+v", unlockRes.Unlock)
	}
	if _, err := os.Lstat(filepath.Join(outDir, "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("stale lock must be removed, stat err=%v", err)
	}
	unlockJSON, err := json.Marshal(unlockRes)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unlockJSON), `"unlock":{`) {
		t.Fatalf("UnlockResponse must serialize unlock payload: %s", unlockJSON)
	}

	// 成功解锁必须触发一次 workbench:updated，并携带解锁后的 RunView。
	eventsMu.Lock()
	afterUnlock := len(*events)
	var unlockEvent bridgeEvent
	if afterUnlock > beforeUnlock {
		unlockEvent = (*events)[afterUnlock-1]
	}
	eventsMu.Unlock()
	if afterUnlock != beforeUnlock+1 {
		t.Fatalf("expected exactly one update event after unlock, got %d -> %d", beforeUnlock, afterUnlock)
	}
	if unlockEvent.name != eventWorkbenchUpdated {
		t.Fatalf("unexpected unlock event name: %q", unlockEvent.name)
	}
	updatedView, ok := unlockEvent.payload.(app.RunView)
	if !ok || updatedView.RunDir != initRes.View.RunDir || updatedView.Lock.Held || updatedView.Lock.Status != app.LockUnlocked {
		t.Fatalf("unexpected unlock event payload: %#v (expected canonical RunDir %q)", unlockEvent.payload, initRes.View.RunDir)
	}

	// 审计日志由 bridge 以 desktop 来源记录，且不修改 run.json 重放。
	auditRaw, err := os.ReadFile(filepath.Join(outDir, "lock-audit.local.log"))
	if err != nil {
		t.Fatal(err)
	}
	var auditRecord struct {
		Timestamp    time.Time    `json:"timestamp"`
		Source       string       `json:"source"`
		Forced       bool         `json:"forced"`
		Reason       string       `json:"reason"`
		PreviousLock app.LockInfo `json:"previous_lock"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(auditRaw))), &auditRecord); err != nil {
		t.Fatalf("invalid audit log: %v (%s)", err, auditRaw)
	}
	if auditRecord.Source != "desktop" || auditRecord.Forced || auditRecord.PreviousLock.Status != app.LockStale || auditRecord.PreviousLock.LockID != "stale-bridge-lock" {
		t.Fatalf("unexpected audit record: %+v", auditRecord)
	}
	replayed := wb.Inspect(outDir)
	if replayed.Error != nil || replayed.View == nil || replayed.View.Lock.Held || replayed.View.Lock.Status != app.LockUnlocked {
		t.Fatalf("inspect after unlock must keep replay valid: %+v", replayed)
	}
}

func TestWorkbenchServiceUnlockOnlyForcesUnknown(t *testing.T) {
	repo, outDir, task := makeDesktopFixture(t)
	wb, events, eventsMu := newContractService(t)

	initRes := wb.Init(app.InitRequest{Repo: repo, OutDir: outDir, Builder: "claude", Task: &task})
	if initRes.Error != nil || initRes.View == nil {
		t.Fatalf("init failed: %+v", initRes)
	}

	host := currentHostForBridgeTest(t)
	writeBridgeLock(t, outDir, os.Getpid(), host, "active-bridge-lock")

	inspected := wb.Inspect(outDir)
	if inspected.Error != nil || inspected.View == nil || inspected.View.Lock.Status != app.LockActive || inspected.View.Actions.CanUnlockStale {
		t.Fatalf("expected active lock view from bridge: %+v", inspected)
	}

	eventsMu.Lock()
	before := len(*events)
	eventsMu.Unlock()

	refused := wb.Unlock(app.UnlockRequest{RunDir: outDir})
	if refused.Error == nil || refused.Unlock != nil || refused.Error.Code != "lock_active" || refused.Error.SuggestedAction != app.ActionRefresh {
		t.Fatalf("active unlock must be refused with lock_active/refresh: %+v", refused)
	}
	if _, err := os.Lstat(filepath.Join(outDir, "run.lock")); err != nil {
		t.Fatalf("active lock must remain after refusal: %v", err)
	}
	eventsMu.Lock()
	afterRefusal := len(*events)
	eventsMu.Unlock()
	if afterRefusal != before {
		t.Fatalf("refused unlock must not emit update event: %d -> %d", before, afterRefusal)
	}

	forcedActive := wb.Unlock(app.UnlockRequest{RunDir: outDir, Force: true, Reason: "人工核实"})
	if forcedActive.Error == nil || forcedActive.Unlock != nil || forcedActive.Error.Code != "lock_active" {
		t.Fatalf("active lock must not be forcibly removed: %+v", forcedActive)
	}
	if _, err := os.Lstat(filepath.Join(outDir, "run.lock")); err != nil {
		t.Fatalf("active lock must remain even with force: %v", err)
	}
	writeBridgeLock(t, outDir, os.Getpid(), "other-"+host, "unknown-bridge-lock")
	forced := wb.Unlock(app.UnlockRequest{RunDir: outDir, Force: true, Reason: "已核实未知锁无持有进程"})
	if forced.Error != nil || forced.Unlock == nil || !forced.Unlock.Unlocked || !forced.Unlock.Forced ||
		forced.Unlock.Previous.Status != app.LockUnknown || forced.Unlock.Previous.LockID != "unknown-bridge-lock" {
		t.Fatalf("unexpected unknown lock recovery: %+v", forced)
	}
	if _, err := os.Lstat(filepath.Join(outDir, "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("forced unlock must remove lock, stat err=%v", err)
	}
	eventsMu.Lock()
	afterForced := len(*events)
	var last bridgeEvent
	if afterForced > 0 {
		last = (*events)[afterForced-1]
	}
	eventsMu.Unlock()
	if afterForced != before+1 || last.name != eventWorkbenchUpdated {
		t.Fatalf("forced unlock must emit one update event, got %d -> %d payload=%q", before, afterForced, last.name)
	}
}

func TestBridgeToAppErrorSuggestedActionAutoFill(t *testing.T) {
	fallback := toAppError("executor", errors.New("executor boom"))
	if fallback == nil || fallback.Code != "executor" || fallback.SuggestedAction != app.ActionInspectLogs || fallback.Message != "executor boom" {
		t.Fatalf("unexpected fallback error: %+v", fallback)
	}
	if got := toAppError("input", errors.New("bad input")); got == nil || got.SuggestedAction != app.ActionFixInput {
		t.Fatalf("input fallback must map fix_input: %+v", got)
	}
	if got := toAppError("evidence", nil); got != nil {
		t.Fatalf("nil error must return nil, got %+v", got)
	}

	original := &app.AppError{Code: "stale_candidate", Message: "候选过期", Retryable: true}
	filled := toAppError("evidence", original)
	if filled == nil || filled.Code != "stale_candidate" || filled.Retryable != true || filled.SuggestedAction != app.ActionRefresh {
		t.Fatalf("existing AppError must auto-fill suggested_action: %+v", filled)
	}
	if original.SuggestedAction != "" {
		t.Fatalf("toAppError must not mutate caller error: %+v", original)
	}

	explicit := &app.AppError{Code: "run_locked", Message: "失活锁", Retryable: true, SuggestedAction: app.ActionUnlockStale}
	kept := toAppError("evidence", explicit)
	if kept == nil || kept.SuggestedAction != app.ActionUnlockStale {
		t.Fatalf("explicit suggested_action must be preserved: %+v", kept)
	}

	wb := NewWorkbenchService(app.NewService(nil))
	previewErr := wb.PreviewSpecFile("")
	if previewErr.Error == nil || previewErr.Error.Code != "input" || previewErr.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("direct bridge error must include mapped suggested_action: %+v", previewErr)
	}
	missing := wb.Inspect(filepath.Join(t.TempDir(), "missing-run"))
	if missing.Error == nil || missing.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("missing run inspect must include suggested_action: %+v", missing)
	}
}
