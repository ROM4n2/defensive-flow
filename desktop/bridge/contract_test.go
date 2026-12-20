package bridge

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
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
	wb := NewWorkbenchService(app.NewService())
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
	installBridgeFakeCodex(t, "ok")
	repo, outDir, task := makeDesktopFixture(t)
	wb, events, eventsMu := newContractService(t)

	initRes := wb.Init(app.InitRequest{Repo: repo, OutDir: outDir, Task: &task})
	if initRes.Error != nil || initRes.View == nil {
		t.Fatalf("init failed: %+v", initRes)
	}
	if res := wb.RunPlan(app.PlanRequest{RunDir: outDir}); res.Error != nil || res.View == nil {
		t.Fatalf("plan failed: %+v", res)
	}
	if planLatest := wb.ReadPlanArtifact(outDir, 0); planLatest.Error != nil || planLatest.Chunk == nil || strings.TrimSpace(planLatest.Chunk.Content) == "" {
		t.Fatalf("ReadPlanArtifact(0) failed: %+v", planLatest)
	}
	if planRev1 := wb.ReadPlanArtifact(outDir, 1); planRev1.Error != nil || planRev1.Chunk == nil || strings.TrimSpace(planRev1.Chunk.Content) == "" {
		t.Fatalf("ReadPlanArtifact(1) failed: %+v", planRev1)
	}
	if planBad := wb.ReadPlanArtifact(outDir, 99); planBad.Error == nil || planBad.Error.SuggestedAction == "" {
		t.Fatalf("ReadPlanArtifact(99) expected error with suggested_action, got: %+v", planBad)
	}
	if res := wb.ConfirmPlan(app.ConfirmPlanRequest{RunDir: outDir}); res.Error != nil || res.View == nil {
		t.Fatalf("confirm plan failed: %+v", res)
	}
	stepRes := wb.ExecuteStep(app.StepRequest{RunDir: outDir})
	if stepRes.Error != nil || stepRes.View == nil || stepRes.View.Candidate == "" {
		t.Fatalf("step failed: %+v", stepRes)
	}

	// ReadLog 支持 diagnostic 与 tail。
	diagPayload := strings.Repeat("D", 96) + "TAIL-END"
	diagPath := filepath.Join(outDir, "codex-cli-1.local.log")
	if err := os.WriteFile(diagPath, []byte(diagPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	logRes := wb.ReadLog(app.LogRequest{RunDir: outDir, Attempt: 0, Stream: "diagnostic", Tail: 8})
	if logRes.Error != nil || logRes.Chunk == nil || logRes.Chunk.Content != "TAIL-END" {
		t.Fatalf("ReadLog diagnostic/tail failed: %+v", logRes)
	}

	// ReadCandidateDiff 对比 base..最新候选。
	diffRes := wb.ReadCandidateDiff(app.DiffRequest{RunDir: outDir})
	if diffRes.Error != nil || diffRes.Diff == nil || diffRes.Diff.ToSHA != stepRes.View.Candidate {
		t.Fatalf("ReadCandidateDiff failed: %+v", diffRes)
	}

	host := currentHostForBridgeTest(t)
	const deadPID = 1 << 30
	writeBridgeLock(t, outDir, deadPID, host, "stale-bridge-lock")

	inspected := wb.Inspect(outDir)
	if inspected.Error != nil || inspected.View == nil || inspected.View.Lock.Status != app.LockStale || !inspected.View.Actions.CanUnlockStale {
		t.Fatalf("expected stale lock view from bridge: %+v", inspected)
	}

	eventsMu.Lock()
	beforeUnlock := len(*events)
	eventsMu.Unlock()

	unlockRes := wb.Unlock(app.UnlockRequest{RunDir: outDir, Source: "cli"})
	if unlockRes.Error != nil || unlockRes.Unlock == nil || !unlockRes.Unlock.Unlocked {
		t.Fatalf("stale unlock through bridge failed: %+v", unlockRes)
	}

	eventsMu.Lock()
	afterUnlock := len(*events)
	eventsMu.Unlock()
	if afterUnlock != beforeUnlock+1 {
		t.Fatalf("expected one update event after unlock, got %d -> %d", beforeUnlock, afterUnlock)
	}
	_ = time.Second
}

func TestBridgeToAppErrorSuggestedActionAutoFill(t *testing.T) {
	fallback := toAppError("executor", errors.New("executor boom"))
	if fallback == nil || fallback.Code != "executor" || fallback.SuggestedAction != app.ActionInspectLogs {
		t.Fatalf("unexpected fallback error: %+v", fallback)
	}
	if got := toAppError("input", errors.New("bad input")); got == nil || got.SuggestedAction != app.ActionFixInput {
		t.Fatalf("input fallback must map fix_input: %+v", got)
	}
	wb := NewWorkbenchService(app.NewService())
	if previewErr := wb.PreviewSpecFile(""); previewErr.Error == nil || previewErr.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("direct bridge error must include mapped suggested_action: %+v", previewErr)
	}
}

func TestWorkbenchServiceCatalogAndDefaultDirContract(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))

	repo, _, task := makeDesktopFixture(t)
	wb, _, _ := newContractService(t)

	customParent := filepath.Join(base, "custom-runs")
	upd := wb.UpdateSettings(app.UpdateSettingsRequest{DefaultRunsDir: &customParent})
	if upd.Error != nil || upd.Settings == nil || upd.Settings.EffectiveDefaultRunsDir != customParent {
		t.Fatalf("UpdateSettings failed: %+v", upd)
	}
	gotSettings := wb.GetSettings()
	if gotSettings.Error != nil || gotSettings.Settings == nil || gotSettings.Settings.DefaultRunsDir != customParent {
		t.Fatalf("GetSettings failed: %+v", gotSettings)
	}

	sugg := wb.SuggestRunDir(app.SuggestRunDirRequest{Repo: repo})
	if sugg.Error != nil || sugg.Suggestion == nil || !strings.HasPrefix(strings.ToLower(sugg.Suggestion.RunDir), strings.ToLower(customParent)) {
		t.Fatalf("SuggestRunDir failed: %+v", sugg)
	}

	// Init 省略 OutDir，自动落入默认目录并加入运行列表。
	initRes := wb.Init(app.InitRequest{Repo: repo, Task: &task})
	if initRes.Error != nil || initRes.View == nil {
		t.Fatalf("Init without OutDir failed: %+v", initRes)
	}

	listed := wb.ListRuns(app.ListRunsRequest{Repo: repo})
	if listed.Error != nil || listed.Result == nil || len(listed.Result.Runs) != 1 || len(listed.Result.Projects) != 1 {
		t.Fatalf("ListRuns unexpected result: %+v", listed)
	}
	if listed.Result.Runs[0].Source != "both" {
		t.Fatalf("expected source=both, got %q", listed.Result.Runs[0].Source)
	}

	// ForgetRun 仅移出索引，不删除磁盘目录。
	if fg := wb.ForgetRun(initRes.View.RunDir); fg.Error != nil {
		t.Fatalf("ForgetRun failed: %+v", fg)
	}
	if _, err := os.Stat(initRes.View.RunDir); err != nil {
		t.Fatalf("ForgetRun must not delete disk dir: %v", err)
	}
}
