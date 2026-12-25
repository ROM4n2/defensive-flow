package bridge

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type gatedBridgeRuntime struct {
	mu      sync.Mutex
	calls   atomic.Int32
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (r *gatedBridgeRuntime) Prompt(ctx context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
	r.calls.Add(1)
	if req.OnLifecycle != nil {
		req.OnLifecycle(workflow.LifecycleEvent{
			Seq: 1, SessionID: req.SessionKey, TributaryID: req.TributaryID, AttemptID: req.AttemptID,
			Kind: workflow.LifecycleStarted, Phase: workflow.PhaseRunning, Timestamp: time.Now().UTC(),
		})
	}
	r.once.Do(func() { close(r.started) })
	select {
	case <-r.release:
	case <-ctx.Done():
		return executor.InvokeResult{}, ctx.Err()
	}
	if err := os.WriteFile(filepath.Join(req.WorkDir, "feature.txt"), []byte("done\n"), 0o600); err != nil {
		return executor.InvokeResult{}, err
	}
	if req.OnLifecycle != nil {
		req.OnLifecycle(workflow.LifecycleEvent{
			Seq: 2, SessionID: req.SessionKey, TributaryID: req.TributaryID, AttemptID: req.AttemptID,
			Kind: workflow.LifecycleExited, Status: "exited", Timestamp: time.Now().UTC(),
		})
	}
	return executor.InvokeResult{Text: "implemented feature.txt"}, nil
}
func (r *gatedBridgeRuntime) Cancel(string) bool                  { return false }
func (r *gatedBridgeRuntime) Close(context.Context, string) error { return nil }
func (r *gatedBridgeRuntime) CloseAll(context.Context)            {}
func (r *gatedBridgeRuntime) Status(key string) executor.SessionStatus {
	return executor.SessionStatus{SessionKey: key, State: executor.SessionIdle}
}

func TestBridgeDisconnectReopenPreservesSnapshotAndPendingAction(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	repo, _, task := makeDesktopFixture(t)
	origMainHead := task.BaseSHA

	rt := &gatedBridgeRuntime{started: make(chan struct{}), release: make(chan struct{})}
	wb, events := newContractServiceWithDeps(app.Dependencies{
		Sessions:    rt,
		SessionsDir: filepath.Join(base, "sessions"),
	})
	t.Cleanup(func() { wb.CloseSessions() })

	created := wb.CreateSession(app.CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if created.Error != nil || created.Session == nil {
		t.Fatalf("CreateSession failed: %+v", created.Error)
	}
	sessionID := created.Session.Session.ID

	startDone := make(chan StartTributaryResponse, 1)
	var tribID atomic.Value
	go func() {
		startDone <- wb.StartTributary(app.StartTributaryRequest{
			SessionID:      sessionID,
			Title:          "disconnect-reopen",
			Brief:          "write feature.txt",
			WorkerProfile:  "codex-cli",
			SkipAutoVerify: true,
		})
	}()

	select {
	case <-rt.started:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for gated builder start")
	}

	// 模拟桌面客户端断开连接（清空 emitter），绝不中止后台执行中的步骤。
	wb.SetEmitter(nil)
	close(rt.release)

	res := <-startDone
	if res.Error != nil || res.Result == nil {
		t.Fatalf("StartTributary failed while client disconnected: %+v", res.Error)
	}
	tid := res.Result.View.Tributary.ID
	candSHA := res.Result.View.Tributary.LatestCommitSHA
	tribID.Store(tid)

	// 后台确认验收规约（含 1 条人工项）并在独立检出执行验收，推进至 awaiting_manual。
	if cf := wb.ConfirmAcceptanceSpec(app.ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tid,
		Criteria: []workflow.CriterionSpec{
			{ID: "feat-file", Title: "feature.txt exists", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: "feature.txt"},
			{ID: "manual-ux", Title: "Manual UX review", Required: true, Kind: workflow.CriterionKindManual},
		},
	}); cf.Error != nil {
		t.Fatalf("ConfirmAcceptanceSpec failed: %+v", cf.Error)
	}
	if vr := wb.VerifyTributaryAcceptance(app.VerifyTributaryAcceptanceRequest{
		SessionID: sessionID, TributaryID: tid,
	}); vr.Error != nil {
		t.Fatalf("VerifyTributaryAcceptance failed: %+v", vr.Error)
	}

	// 客户端重开：重新挂接 emitter 并只读读取权威快照。
	var reopenMu sync.Mutex
	var reopenEvents []bridgeEvent
	wb.SetEmitter(func(name string, payload any) {
		reopenMu.Lock()
		reopenEvents = append(reopenEvents, bridgeEvent{name: name, payload: payload})
		reopenMu.Unlock()
	})

	snapResp := wb.GetSessionSnapshot(sessionID)
	if snapResp.Error != nil || snapResp.Snapshot == nil {
		t.Fatalf("GetSessionSnapshot failed: %+v", snapResp.Error)
	}
	snap := snapResp.Snapshot
	if len(snap.Tributaries) != 1 || snap.Tributaries[0].CandidateSHA != candSHA || snap.Tributaries[0].Phase != workflow.PhaseAwaitingManual {
		t.Fatalf("unexpected reopened tributary snapshot: %+v", snap.Tributaries)
	}
	if len(snap.PendingActions) != 1 || snap.PendingActions[0].Kind != workflow.PendingManualCriterion || snap.PendingActions[0].CriterionID != "manual-ux" {
		t.Fatalf("expected manual-ux pending action after reopen, got %+v", snap.PendingActions)
	}
	// 重复快照读取必须严格只读（Builder 仅启动一次，零自动审批）。
	_ = wb.GetSessionSnapshot(sessionID)
	if rt.calls.Load() != 1 {
		t.Fatalf("Builder must run only once, got %d", rt.calls.Load())
	}

	// 人工确认后快照跃迁为 ready_to_absorb，待办消失且触发 state:delta 推送。
	if mc := wb.ConfirmManualCriterion(app.ConfirmManualCriterionRequest{
		SessionID: sessionID, TributaryID: tid, CriterionID: "manual-ux",
		CandidateSHA: candSHA, SpecVersion: 1, Note: "approved after reopen",
	}); mc.Error != nil {
		t.Fatalf("ConfirmManualCriterion failed: %+v", mc.Error)
	}
	snapFinal := wb.GetSessionSnapshot(sessionID)
	if snapFinal.Error != nil || snapFinal.Snapshot == nil || snapFinal.Snapshot.Tributaries[0].Phase != workflow.PhaseReadyToAbsorb {
		t.Fatalf("expected ready_to_absorb after manual confirm, got %+v", snapFinal)
	}
	for _, pa := range snapFinal.Snapshot.PendingActions {
		if pa.Kind == workflow.PendingManualCriterion {
			t.Fatalf("manual pending action must disappear after confirm: %+v", snapFinal.Snapshot.PendingActions)
		}
	}

	// 汇入主线后验证主仓 HEAD 未被自动合并。
	if ab := wb.AbsorbTributaryToMain(sessionID, tid); ab.Error != nil {
		t.Fatalf("AbsorbTributaryToMain failed: %+v", ab.Error)
	}
	headInfo := wb.InspectRepo(repo)
	if headInfo.Error != nil || headInfo.Repo == nil || headInfo.Repo.HeadSHA != origMainHead {
		t.Fatalf("main repo HEAD must remain untouched (no auto-merge): got %+v want %s", headInfo, origMainHead)
	}
	// 验证至少转发了 state:delta 事件。
	reopenMu.Lock()
	sawDelta := false
	for _, ev := range reopenEvents {
		if ev.name == eventStateDelta {
			sawDelta = true
		}
	}
	reopenMu.Unlock()
	if !sawDelta {
		t.Fatalf("expected state:delta forwarded after reopen (initial events=%d)", len(*events))
	}
}
