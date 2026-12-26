package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func drainDeltaVersions(ch <-chan workflow.StateDeltaEvent, count int, timeout time.Duration) []workflow.StateDeltaEvent {
	var out []workflow.StateDeltaEvent
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for len(out) < count {
		select {
		case ev := <-ch:
			out = append(out, ev)
		case <-timer.C:
			return out
		}
	}
	return out
}

func TestSnapshotIsStrictlyReadOnly(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	var builderCalls atomic.Int32
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		builderCalls.Add(1)
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc := newReviewAcceptanceService(t, rt, nil)
	sessionID, tribID, _, _ := startReviewTributary(t, svc, repo, "readonly-snap")

	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			acceptanceArtifactCriterion("ac-out", "out.txt"),
			{ID: "manual-check", Title: "Check UI", Required: true, Kind: workflow.CriterionKindManual},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID}); err != nil {
		t.Fatal(err)
	}

	snap1, err := svc.GetSessionSnapshot(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	snap2, err := svc.GetSessionSnapshot(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if builderCalls.Load() != 1 {
		t.Fatalf("GetSessionSnapshot must never re-run Builder, calls=%d", builderCalls.Load())
	}
	if snap1.StateVersion != snap2.StateVersion {
		t.Fatalf("read-only snapshots must not increment StateVersion: %d vs %d", snap1.StateVersion, snap2.StateVersion)
	}
	if len(snap1.Tributaries) != 1 || snap1.Tributaries[0].Phase != workflow.PhaseAwaitingManual {
		t.Fatalf("expected awaiting_manual tributary, got %+v", snap1.Tributaries)
	}
	if len(snap1.PendingActions) != 1 || snap1.PendingActions[0].Kind != workflow.PendingManualCriterion || snap1.PendingActions[0].CriterionID != "manual-check" {
		t.Fatalf("expected single manual_criterion pending action, got %+v", snap1.PendingActions)
	}
}

func TestStateVersionMonotonicAcrossMutationsAndRestart(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc := newReviewAcceptanceService(t, rt, nil)
	sess, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	sessionID := sess.Session.ID
	ch, unsub := svc.SubscribeStateEvents(sessionID)
	defer unsub()

	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID: sessionID, Title: "monotonic", Brief: "b", WorkerProfile: "codex-cli", SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	tribID := started.View.Tributary.ID
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-out", "out.txt")},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{
		SessionID: sessionID, TributaryID: tribID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err != nil {
		t.Fatal(err)
	}

	events := drainDeltaVersions(ch, 5, 2*time.Second)
	if len(events) < 4 {
		t.Fatalf("expected >=4 state delta events, got %d (%+v)", len(events), events)
	}
	for i := 1; i < len(events); i++ {
		if events[i].StateVersion <= events[i-1].StateVersion {
			t.Fatalf("StateVersion not strictly monotonic: %+v -> %+v", events[i-1], events[i])
		}
	}
	prevMax := events[len(events)-1].StateVersion

	// 模拟进程重启：新建 Service 实例必须延续持久化 last_state_version 楼层。
	restarted := newIsolatedTestService(t, Dependencies{Sessions: rt, SessionsDir: svc.sessionsDir})
	snapAfterRestart, err := restarted.GetSessionSnapshot(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if snapAfterRestart.StateVersion < prevMax {
		t.Fatalf("StateVersion regressed after restart: got %d, prevMax %d", snapAfterRestart.StateVersion, prevMax)
	}
	ch2, unsub2 := restarted.SubscribeStateEvents(sessionID)
	defer unsub2()
	if _, err := restarted.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-out", "out.txt")},
	}); err != nil {
		t.Fatal(err)
	}
	nextEv := drainDeltaVersions(ch2, 1, 2*time.Second)
	if len(nextEv) != 1 || nextEv[0].StateVersion <= prevMax {
		t.Fatalf("post-restart StateVersion must exceed %d, got %+v", prevMax, nextEv)
	}
}

func TestExecutorExitedSeparateFromAcceptancePassAndStaleAttemptDropped(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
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
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc := newReviewAcceptanceService(t, rt, nil)
	sessionID, tribID, tribDir, rec := startReviewTributary(t, svc, repo, "exit-vs-pass")

	// 规约要求不存在的产物，确保执行器正常退出但验收失败。
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			acceptanceArtifactCriterion("ac-missing", "does-not-exist.txt"),
			{ID: "manual-ok", Title: "Manual", Required: true, Kind: workflow.CriterionKindManual},
		},
	}); err != nil {
		t.Fatal(err)
	}
	// 无改动提交会导致 LatestCommitSHA 为空，写一个假提交以确保独立检出运行。
	runGitInDir(t, rec.WorktreePath, "commit", "--allow-empty", "-m", "empty candidate")
	candSHA := runGitInDir(t, rec.WorktreePath, "rev-parse", "HEAD")
	loaded, _ := loadTributaryRecord(tribDir)
	loaded.LatestCommitSHA = candSHA
	_ = saveTributaryRecord(tribDir, loaded)

	if _, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID}); err != nil {
		t.Fatal(err)
	}
	snap, err := svc.GetSessionSnapshot(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	ts := snap.Tributaries[0]
	if !ts.ExecutorExited || ts.ExecutorOutcome != "exited" {
		t.Fatalf("expected executor exited recorded honestly, got %+v", ts)
	}
	if ts.Acceptance == nil || ts.Acceptance.AllRequiredPassed || ts.Acceptance.GateEligible {
		t.Fatalf("executor exit must NOT mark acceptance passed: %+v", ts.Acceptance)
	}
	if ts.Phase != workflow.PhaseFailed {
		t.Fatalf("failing automated check must report failed even with pending manual item, got %+v", ts)
	}

	// 旧 attempt_id 的迟到生命周期事件必须被丢弃。
	accepted := svc.RecordTributaryLifecycle(sessionID, tribID, workflow.LifecycleEvent{
		Seq: 99, SessionID: sessionID, TributaryID: tribID, AttemptID: "att-0000-stale",
		Kind: workflow.LifecycleFailed, Phase: workflow.PhaseFailed, Detail: "late failure", Timestamp: time.Now().UTC(),
	})
	if accepted {
		t.Fatal("late lifecycle event from superseded attempt must be rejected")
	}
	snapAfter, err := svc.GetSessionSnapshot(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if snapAfter.Tributaries[0].LastLifecycle != nil && snapAfter.Tributaries[0].LastLifecycle.AttemptID == "att-0000-stale" {
		t.Fatalf("stale lifecycle overwrote snapshot: %+v", snapAfter.Tributaries[0].LastLifecycle)
	}

	// 规约升版后旧候选的 pending manual_criterion 立即消失且后端拒绝旧规约提交。
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			{ID: "manual-v2", Title: "Manual v2", Required: true, Kind: workflow.CriterionKindManual},
		},
	}); err != nil {
		t.Fatal(err)
	}
	snapV2, _ := svc.GetSessionSnapshot(t.Context(), sessionID)
	for _, pa := range snapV2.PendingActions {
		if pa.CriterionID == "manual-ok" {
			t.Fatalf("old spec pending action must disappear immediately: %+v", snapV2.PendingActions)
		}
	}
	if _, err := svc.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID: sessionID, TributaryID: tribID, CriterionID: "manual-ok",
		CandidateSHA: candSHA, SpecVersion: 1,
	}); err == nil {
		t.Fatal("stale manual approval for v1 must be rejected after v2")
	}
}

func TestSnapshotIncludesIncompatibleSchemaTributary(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	svc, _, _ := newIsolatedCatalogService(t)
	sess, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	badTribID := "trib-future-99"
	badDir, err := svc.tributaryDirPath(sess.Session.ID, badTribID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(badDir, 0o700); err != nil {
		t.Fatal(err)
	}
	raw := []byte("{\n  \"schema_version\": 99,\n  \"id\": \"trib-future-99\"\n}\n")
	path := filepath.Join(badDir, tributaryFileName)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	before := evidence.Sum(raw)

	snap, err := svc.GetSessionSnapshot(t.Context(), sess.Session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Tributaries) != 1 || snap.Tributaries[0].TributaryID != badTribID {
		t.Fatalf("incompatible schema tributary must still appear in snapshot: %+v", snap.Tributaries)
	}
	ts := snap.Tributaries[0]
	if ts.Phase != workflow.PhaseNeedsConfirmation || ts.Recovery == nil || ts.Recovery.Disposition != workflow.RecoveryIncompatibleSchema {
		t.Fatalf("expected needs_confirmation/incompatible_schema, got %+v", ts)
	}
	foundAction := false
	for _, pa := range snap.PendingActions {
		if pa.Kind == workflow.PendingConfirmRecovery && pa.TributaryID == badTribID {
			foundAction = true
		}
	}
	if !foundAction {
		t.Fatalf("expected confirm_recovery pending action for incompatible schema tributary, got %+v", snap.PendingActions)
	}
	after, _ := os.ReadFile(path)
	if evidence.Sum(after) != before {
		t.Fatal("snapshot read must never mutate incompatible tributary.json")
	}
}

func TestPublishSessionDeltaClearsLastPendingActionOnWire(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc := newReviewAcceptanceService(t, rt, nil)
	sessionID, tribID, _, _ := startReviewTributary(t, svc, repo, "clear-last-pending")

	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-out", "out.txt")},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{
		SessionID: sessionID, TributaryID: tribID,
	}); err != nil {
		t.Fatal(err)
	}
	preSnap, err := svc.GetSessionSnapshot(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(preSnap.PendingActions) != 1 || preSnap.PendingActions[0].Kind != workflow.PendingAbsorbTributary {
		t.Fatalf("expected single absorb_tributary pending action before absorb, got %+v", preSnap.PendingActions)
	}

	ch, unsub := svc.SubscribeStateEvents(sessionID)
	defer unsub()
	if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err != nil {
		t.Fatal(err)
	}
	events := drainDeltaVersions(ch, 1, 2*time.Second)
	if len(events) == 0 {
		t.Fatal("expected state delta event after absorbing tributary")
	}
	ev := events[len(events)-1]
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"pending_actions":[]`) {
		t.Fatalf("publishSessionDelta must emit explicit empty pending_actions array, got %s", raw)
	}
	var evRT workflow.StateDeltaEvent
	if err := json.Unmarshal(raw, &evRT); err != nil {
		t.Fatal(err)
	}
	if evRT.StateVersion != preSnap.StateVersion+1 {
		t.Fatalf("expected state_version %d -> %d, got %d (events=%d)", preSnap.StateVersion, preSnap.StateVersion+1, evRT.StateVersion, len(events))
	}
	out := workflow.ApplyStateDelta(preSnap, evRT)
	if out.Action != workflow.DeltaApply {
		t.Fatalf("expected DeltaApply, got %+v", out)
	}
	if out.Snapshot.PendingActions == nil || len(out.Snapshot.PendingActions) != 0 {
		t.Fatalf("expected client pending_actions cleared to empty slice, got %+v", out.Snapshot.PendingActions)
	}
}
