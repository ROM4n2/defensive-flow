package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type countingE2ERuntime struct {
	calls atomic.Int32
}

func (r *countingE2ERuntime) Prompt(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
	r.calls.Add(1)
	if err := os.WriteFile(filepath.Join(req.WorkDir, "deliverable.txt"), []byte("wave2a-ok\n"), 0o600); err != nil {
		return executor.InvokeResult{}, err
	}
	if req.OnLifecycle != nil {
		req.OnLifecycle(workflow.LifecycleEvent{
			Seq: 1, SessionID: req.SessionKey, TributaryID: req.TributaryID, AttemptID: req.AttemptID,
			Kind: workflow.LifecycleStarted, Phase: workflow.PhaseRunning, Timestamp: time.Now().UTC(),
		})
		req.OnLifecycle(workflow.LifecycleEvent{
			Seq: 2, SessionID: req.SessionKey, TributaryID: req.TributaryID, AttemptID: req.AttemptID,
			Kind: workflow.LifecycleExited, Status: "exited", Timestamp: time.Now().UTC(),
		})
	}
	return executor.InvokeResult{Text: "implemented deliverable.txt"}, nil
}
func (r *countingE2ERuntime) Cancel(string) bool                  { return false }
func (r *countingE2ERuntime) Close(context.Context, string) error { return nil }
func (r *countingE2ERuntime) CloseAll(context.Context)            {}
func (r *countingE2ERuntime) Status(key string) executor.SessionStatus {
	return executor.SessionStatus{SessionKey: key, State: executor.SessionIdle}
}

func TestWave2AClosedLoopCrashRecoverVerifyReopenAbsorbNoAutoMerge(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	sessionsDir := filepath.Join(base, "sessions")

	repo, _, task := makeDesktopFixture(t)
	origMainHead := task.BaseSHA
	rt := &countingE2ERuntime{}
	wb, _ := newContractServiceWithDeps(app.Dependencies{Sessions: rt, SessionsDir: sessionsDir})
	t.Cleanup(func() { wb.CloseSessions() })

	// 1. Create session & dispatch tributary.
	created := wb.CreateSession(app.CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if created.Error != nil || created.Session == nil {
		t.Fatalf("CreateSession failed: %+v", created.Error)
	}
	sessionID := created.Session.Session.ID
	started := wb.StartTributary(app.StartTributaryRequest{
		SessionID: sessionID, Title: "wave2a-e2e", Brief: "create deliverable.txt",
		WorkerProfile: "codex-cli", SkipAutoVerify: true,
	})
	if started.Error != nil || started.Result == nil {
		t.Fatalf("StartTributary failed: %+v", started.Error)
	}
	tribID := started.Result.View.Tributary.ID
	candSHA := started.Result.View.Tributary.LatestCommitSHA
	wantBranch := "refs/heads/dfs/wb-" + sessionID + "-" + tribID
	if started.Result.View.Tributary.WorktreeBranch != wantBranch {
		t.Fatalf("WorktreeBranch = %q, want %q", started.Result.View.Tributary.WorktreeBranch, wantBranch)
	}

	// 2. Confirm A1 spec (command + artifact + manual).
	if cf := wb.ConfirmAcceptanceSpec(app.ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			{ID: "git-head", Title: "HEAD ok", Required: true, Kind: workflow.CriterionKindCommand, Command: []string{"git", "rev-parse", "HEAD"}},
			{ID: "artifact-deliv", Title: "deliverable.txt exists", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: "deliverable.txt"},
			{ID: "manual-sign", Title: "Human sign-off", Required: true, Kind: workflow.CriterionKindManual},
		},
	}); cf.Error != nil {
		t.Fatalf("ConfirmAcceptanceSpec failed: %+v", cf.Error)
	}

	// 3. Simulate crash before tributary.json & checkpoint.json recorded candidate SHA.
	tribDir := filepath.Join(sessionsDir, sessionID, "tributaries", tribID)
	cpPath := filepath.Join(tribDir, "checkpoint.json")
	cpRaw, err := os.ReadFile(cpPath)
	if err != nil {
		t.Fatal(err)
	}
	var cpMap map[string]any
	if err := json.Unmarshal(cpRaw, &cpMap); err != nil {
		t.Fatal(err)
	}
	cpMap["status"] = "running"
	cpMap["candidate_sha"] = ""
	cpMap["candidate_source"] = ""
	patchedCP, _ := json.MarshalIndent(cpMap, "", "  ")
	if err := os.WriteFile(cpPath, patchedCP, 0o600); err != nil {
		t.Fatal(err)
	}
	tribPath := filepath.Join(tribDir, "tributary.json")
	tribRaw, err := os.ReadFile(tribPath)
	if err != nil {
		t.Fatal(err)
	}
	var tribMap map[string]any
	if err := json.Unmarshal(tribRaw, &tribMap); err != nil {
		t.Fatal(err)
	}
	tribMap["status"] = "running"
	tribMap["latest_commit_sha"] = ""
	delete(tribMap, "verify_commit_sha")
	tribMap["verify_ran"] = false
	tribMap["verify_passed"] = false
	patchedTrib, _ := json.MarshalIndent(tribMap, "", "  ")
	if err := os.WriteFile(tribPath, patchedTrib, 0o600); err != nil {
		t.Fatal(err)
	}

	// 4. Restart bridge + reconcile: recovers candidate into A1 without re-running Builder.
	wb.CloseSessions()
	restarted, _ := newContractServiceWithDeps(app.Dependencies{Sessions: rt, SessionsDir: sessionsDir})
	t.Cleanup(func() { restarted.CloseSessions() })
	recResp := restarted.ReconcileTributary(sessionID, tribID)
	if recResp.Error != nil || recResp.Result == nil {
		t.Fatalf("ReconcileTributary failed: %+v", recResp.Error)
	}
	if recResp.Result.Observation.Disposition != workflow.RecoveryRecoveredCandidate {
		t.Fatalf("expected recovered_candidate, got %+v", recResp.Result.Observation)
	}
	if rt.calls.Load() != 1 {
		t.Fatalf("Builder must NOT re-run during reconcile, calls=%d", rt.calls.Load())
	}

	// 5. Disconnect & reopen read-only snapshot -> awaiting_manual + exact CandidateSHA + PendingAction.
	restarted.SetEmitter(nil)
	restarted.SetEmitter(func(string, any) {})
	snap1 := restarted.GetSessionSnapshot(sessionID)
	if snap1.Error != nil || snap1.Snapshot == nil || len(snap1.Snapshot.Tributaries) != 1 {
		t.Fatalf("GetSessionSnapshot failed: %+v", snap1)
	}
	ts := snap1.Snapshot.Tributaries[0]
	if ts.CandidateSHA != candSHA || ts.Phase != workflow.PhaseAwaitingManual {
		t.Fatalf("expected awaiting_manual with %s, got %+v", candSHA, ts)
	}
	if len(snap1.Snapshot.PendingActions) != 1 || snap1.Snapshot.PendingActions[0].CriterionID != "manual-sign" {
		t.Fatalf("expected manual-sign pending action, got %+v", snap1.Snapshot.PendingActions)
	}

	// 6. Human confirms manual item -> ready_to_absorb & pending action gone.
	if mc := restarted.ConfirmManualCriterion(app.ConfirmManualCriterionRequest{
		SessionID: sessionID, TributaryID: tribID, CriterionID: "manual-sign",
		CandidateSHA: candSHA, SpecVersion: 1, Note: "e2e verified",
	}); mc.Error != nil {
		t.Fatalf("ConfirmManualCriterion failed: %+v", mc.Error)
	}
	snap2 := restarted.GetSessionSnapshot(sessionID)
	if snap2.Error != nil || snap2.Snapshot == nil || snap2.Snapshot.Tributaries[0].Phase != workflow.PhaseReadyToAbsorb {
		t.Fatalf("expected ready_to_absorb, got %+v", snap2)
	}
	if len(snap2.Snapshot.PendingActions) != 1 || snap2.Snapshot.PendingActions[0].Kind != workflow.PendingAbsorbTributary {
		t.Fatalf("expected only absorb_tributary pending action, got %+v", snap2.Snapshot.PendingActions)
	}

	// 7. Absorb to main -> main repo HEAD untouched (zero auto-merge).
	if ab := restarted.AbsorbTributaryToMain(sessionID, tribID); ab.Error != nil {
		t.Fatalf("AbsorbTributaryToMain failed: %+v", ab.Error)
	}
	headInfo := restarted.InspectRepo(repo)
	if headInfo.Error != nil || headInfo.Repo == nil || headInfo.Repo.HeadSHA != origMainHead {
		t.Fatalf("main repo HEAD moved (auto-merge violation): got %+v want %s", headInfo, origMainHead)
	}
}
