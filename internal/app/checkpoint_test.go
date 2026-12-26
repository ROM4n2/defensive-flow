package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func runGitInDir(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestCheckpointBranchRefMatchesAuthoritativeWorkspaceRef(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc := newReviewAcceptanceService(t, rt, nil)
	sessionID, tribID, tribDir, rec := startReviewTributary(t, svc, repo, "branch-ref-align")

	wantBranch := "refs/heads/dfs/wb-" + sessionID + "-" + tribID
	if rec.WorktreeBranch != wantBranch {
		t.Fatalf("WorktreeBranch = %q, want authoritative %q", rec.WorktreeBranch, wantBranch)
	}
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		t.Fatalf("expected checkpoint.json persisted: %v", err)
	}
	if cp.BranchRef != wantBranch || cp.CandidateSHA != rec.LatestCommitSHA || cp.CandidateSource != workflow.CandidateSourceFlowCommit {
		t.Fatalf("unexpected checkpoint record: %+v", cp)
	}
	// 验证提交携带 DFS-Attempt-ID 与 DFS-Tributary-ID trailer。
	attTrailer := runGitInDir(t, rec.WorktreePath, "log", "-1", "--format=%(trailers:key=DFS-Attempt-ID,valueonly)", rec.LatestCommitSHA)
	tribTrailer := runGitInDir(t, rec.WorktreePath, "log", "-1", "--format=%(trailers:key=DFS-Tributary-ID,valueonly)", rec.LatestCommitSHA)
	if attTrailer != cp.AttemptID || tribTrailer != tribID {
		t.Fatalf("missing commit trailers: attempt=%q (want %q) trib=%q (want %q)", attTrailer, cp.AttemptID, tribTrailer, tribID)
	}
}

func TestReconcileRecoversTrailerCommitIntoA1WithoutRerunningBuilderAndIsIdempotent(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	var builderCalls atomic.Int32
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		builderCalls.Add(1)
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("recovered\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc := newReviewAcceptanceService(t, rt, nil)
	sessionID, tribID, tribDir, rec := startReviewTributary(t, svc, repo, "crash-recover")
	if builderCalls.Load() != 1 {
		t.Fatalf("expected 1 builder call, got %d", builderCalls.Load())
	}
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-out", "out.txt")},
	}); err != nil {
		t.Fatal(err)
	}

	// 模拟崩溃：Builder 已完成带 trailer 的提交，但 tributary.json 与 checkpoint.json 仍停在 running 且未登记候选。
	crashedSHA := rec.LatestCommitSHA
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	cp.Status = workflow.AttemptStatusRunning
	cp.CandidateSHA = ""
	cp.CandidateSource = ""
	if err := evidence.SaveAttemptCheckpoint(tribDir, cp); err != nil {
		t.Fatal(err)
	}
	freshRec, err := loadTributaryRecord(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	freshRec.Status = "running"
	freshRec.LatestCommitSHA = ""
	clearTributaryVerification(&freshRec)
	if err := saveTributaryRecord(tribDir, freshRec); err != nil {
		t.Fatal(err)
	}

	// 新建 Service 实例模拟进程重启。
	restarted := newIsolatedTestService(t, Dependencies{Sessions: rt, SessionsDir: svc.sessionsDir})
	res, err := restarted.ReconcileTributaryAttempt(t.Context(), sessionID, tribID)
	if err != nil {
		t.Fatalf("ReconcileTributaryAttempt failed: %v", err)
	}
	if res.Observation.Disposition != workflow.RecoveryRecoveredCandidate {
		t.Fatalf("expected recovered_candidate, got %+v", res.Observation)
	}
	if builderCalls.Load() != 1 {
		t.Fatalf("reconcile must NOT re-run Builder, calls=%d", builderCalls.Load())
	}
	if res.View.Tributary.LatestCommitSHA != crashedSHA {
		t.Fatalf("expected recovered candidate %s, got %s", crashedSHA, res.View.Tributary.LatestCommitSHA)
	}
	if res.View.Tributary.Acceptance == nil || !res.View.Tributary.Acceptance.AllRequiredPassed {
		t.Fatalf("expected recovered candidate verified via A1 independent checkout, got %+v", res.View.Tributary.Acceptance)
	}

	// 重复核对必须严格幂等（不重复派工、不改候选 SHA）。
	res2, err := restarted.ReconcileTributaryAttempt(t.Context(), sessionID, tribID)
	if err != nil {
		t.Fatalf("second ReconcileTributaryAttempt failed: %v", err)
	}
	if builderCalls.Load() != 1 || res2.View.Tributary.LatestCommitSHA != crashedSHA || res2.Mutated {
		t.Fatalf("expected idempotent no-op second reconcile, got mutated=%v calls=%d rec=%+v", res2.Mutated, builderCalls.Load(), res2.View.Tributary)
	}
}

func TestDirtyAndTrailerlessWorktreeStopAtNeedsConfirmationWithManualRecovery(t *testing.T) {
	runParallel(t)
	t.Run("dirty-blocks-claim-until-abandoned", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
			return executor.InvokeResult{Text: "ok"}, nil
		})
		svc := newReviewAcceptanceService(t, rt, nil)
		sessionID, tribID, tribDir, rec := startReviewTributary(t, svc, repo, "dirty-confirm")

		// 制造脏改动并模拟崩溃在 running。
		dirtyFile := filepath.Join(rec.WorktreePath, "uncommitted.txt")
		if err := os.WriteFile(dirtyFile, []byte("keep-me\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cp, _ := evidence.LoadAttemptCheckpoint(tribDir)
		cp.Status = workflow.AttemptStatusRunning
		cp.CandidateSHA = ""
		cp.CandidateSource = ""
		_ = evidence.SaveAttemptCheckpoint(tribDir, cp)
		freshRec, _ := loadTributaryRecord(tribDir)
		freshRec.Status = "running"
		freshRec.LatestCommitSHA = ""
		_ = saveTributaryRecord(tribDir, freshRec)

		res, err := svc.ReconcileTributaryAttempt(t.Context(), sessionID, tribID)
		if err != nil {
			t.Fatalf("reconcile dirty failed: %v", err)
		}
		if res.Observation.Disposition != workflow.RecoveryNeedsConfirmation || res.Observation.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation with CanClaimCandidate=false, got %+v", res.Observation)
		}
		// 脏文件绝不得被清理或覆盖。
		if _, err := os.Stat(dirtyFile); err != nil {
			t.Fatalf("dirty file must remain untouched: %v", err)
		}
		// ClaimRecoveredCandidate 必须拒绝脏区。
		if _, err := svc.ClaimRecoveredCandidate(t.Context(), ClaimRecoveredCandidateRequest{
			SessionID: sessionID, TributaryID: tribID, AttemptID: cp.AttemptID,
		}); err == nil {
			t.Fatal("ClaimRecoveredCandidate must reject dirty worktree")
		}
		// SendTributaryMessage 在未解决前必须被拦截。
		if _, err := svc.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{
			SessionID: sessionID, TributaryID: tribID, Message: "try resume",
		}); err == nil {
			t.Fatal("SendTributaryMessage must refuse dispatch while needs_confirmation")
		}
		// 显式放弃后状态转为 abandoned，允许后续新尝试。
		ab, err := svc.AbandonUnconfirmedAttempt(t.Context(), AbandonUnconfirmedAttemptRequest{
			SessionID: sessionID, TributaryID: tribID, AttemptID: cp.AttemptID, Reason: "handled manually",
		})
		if err != nil {
			t.Fatalf("AbandonUnconfirmedAttempt failed: %v", err)
		}
		afterCP, _ := evidence.LoadAttemptCheckpoint(tribDir)
		if afterCP.Status != workflow.AttemptStatusAbandoned || ab.View.Tributary.Status == "running" {
			t.Fatalf("expected abandoned checkpoint and unlocked tributary, got cp=%+v trib=%+v", afterCP, ab.View.Tributary)
		}
	})

	t.Run("trailerless-commit-claim-enforces-a1-verification", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
			return executor.InvokeResult{Text: "ok"}, nil
		})
		svc := newReviewAcceptanceService(t, rt, nil)
		sessionID, tribID, tribDir, rec := startReviewTributary(t, svc, repo, "trailerless-claim")

		// 规约要求 missing.txt（该提交中不存在），证明认领后仍强制独立验收绝不假绿。
		if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
			SessionID: sessionID, TributaryID: tribID,
			Criteria: []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-miss", "missing.txt")},
		}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(rec.WorktreePath, "self.txt"), []byte("self\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runGitInDir(t, rec.WorktreePath, "add", "self.txt")
		runGitInDir(t, rec.WorktreePath, "commit", "-m", "builder self commit without trailer")
		selfSHA := runGitInDir(t, rec.WorktreePath, "rev-parse", "HEAD")

		cp, _ := evidence.LoadAttemptCheckpoint(tribDir)
		cp.Status = workflow.AttemptStatusRunning
		cp.CandidateSHA = ""
		cp.CandidateSource = ""
		_ = evidence.SaveAttemptCheckpoint(tribDir, cp)
		freshRec, _ := loadTributaryRecord(tribDir)
		freshRec.Status = "running"
		freshRec.LatestCommitSHA = ""
		_ = saveTributaryRecord(tribDir, freshRec)

		res, err := svc.ReconcileTributaryAttempt(t.Context(), sessionID, tribID)
		if err != nil {
			t.Fatal(err)
		}
		if res.Observation.Disposition != workflow.RecoveryNeedsConfirmation || !res.Observation.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation with claim allowed, got %+v", res.Observation)
		}
		claimed, err := svc.ClaimRecoveredCandidate(t.Context(), ClaimRecoveredCandidateRequest{
			SessionID: sessionID, TributaryID: tribID, AttemptID: cp.AttemptID, Note: "verified commit origin",
		})
		if err != nil {
			t.Fatalf("ClaimRecoveredCandidate failed: %v", err)
		}
		if claimed.View.Tributary.LatestCommitSHA != selfSHA {
			t.Fatalf("expected claimed candidate %s, got %s", selfSHA, claimed.View.Tributary.LatestCommitSHA)
		}
		if claimed.View.Tributary.Acceptance == nil || claimed.View.Tributary.Acceptance.AllRequiredPassed || claimed.View.Tributary.Acceptance.Counts.Failed != 1 {
			t.Fatalf("claimed candidate MUST fail A1 check for missing.txt, got %+v", claimed.View.Tributary.Acceptance)
		}
		afterCP, _ := evidence.LoadAttemptCheckpoint(tribDir)
		if afterCP.CandidateSource != workflow.CandidateSourceManualClaim {
			t.Fatalf("expected CandidateSourceManualClaim, got %q", afterCP.CandidateSource)
		}
	})
}

func TestUnknownSchemaAndCorruptRecordsRefusedWithoutMutation(t *testing.T) {
	runParallel(t)
	t.Run("future-tributary-schema", func(t *testing.T) {
		dir := t.TempDir()
		raw := []byte("{\n  \"schema_version\": 99,\n  \"id\": \"trib-future\"\n}\n")
		path := filepath.Join(dir, tributaryFileName)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		before := evidence.Sum(raw)
		_, err := loadTributaryRecord(dir)
		var ae *AppError
		if !errors.As(err, &ae) || ae.Code != "incompatible_schema" || ae.Retryable {
			t.Fatalf("expected permanent incompatible_schema error, got %v", err)
		}
		after, _ := os.ReadFile(path)
		if evidence.Sum(after) != before {
			t.Fatal("future tributary.json was mutated")
		}
	})

	t.Run("future-session-schema", func(t *testing.T) {
		dir := t.TempDir()
		raw := []byte("{\n  \"schema_version\": 99,\n  \"id\": \"sess-future\"\n}\n")
		path := filepath.Join(dir, sessionFileName)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		before := evidence.Sum(raw)
		_, err := loadSessionRecord(dir)
		var ae *AppError
		if !errors.As(err, &ae) || ae.Code != "incompatible_schema" || ae.Retryable {
			t.Fatalf("expected permanent incompatible_schema error, got %v", err)
		}
		after, _ := os.ReadFile(path)
		if evidence.Sum(after) != before {
			t.Fatal("future session.json was mutated")
		}
	})

	t.Run("corrupt-tributary-json", func(t *testing.T) {
		dir := t.TempDir()
		raw := []byte(`{"schema_version": 1, broken`)
		path := filepath.Join(dir, tributaryFileName)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		before := evidence.Sum(raw)
		_, err := loadTributaryRecord(dir)
		var ae *AppError
		if !errors.As(err, &ae) || ae.Code != "corrupt_record" || ae.Retryable {
			t.Fatalf("expected permanent corrupt_record error, got %v", err)
		}
		after, _ := os.ReadFile(path)
		if evidence.Sum(after) != before {
			t.Fatal("corrupt tributary.json was mutated")
		}
	})
}

func TestPersistedApprovalBindingSurvivesRestartAndInvalidatesOnChange(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	turnNum := 0
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		turnNum++
		content := []byte("v1\n")
		if turnNum > 1 {
			content = []byte("v2\n")
		}
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), content, 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc := newReviewAcceptanceService(t, rt, nil)
	sessionID, tribID, tribDir, rec := startReviewTributary(t, svc, repo, "approval-binding")

	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			acceptanceArtifactCriterion("ac-out", "out.txt"),
			{ID: "manual-ok", Title: "Manual OK", Required: true, Kind: workflow.CriterionKindManual},
		},
	}); err != nil {
		t.Fatal(err)
	}
	vView, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil || vView.Counts.PendingManual != 1 {
		t.Fatalf("expected 1 pending manual, got %+v err=%v", vView, err)
	}
	if _, err := svc.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID: sessionID, TributaryID: tribID, CriterionID: "manual-ok",
		CandidateSHA: rec.LatestCommitSHA, SpecVersion: 1, Note: "approved",
	}); err != nil {
		t.Fatalf("ConfirmManualCriterion failed: %v", err)
	}

	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil || len(cp.ApprovalBindings) != 1 || cp.ApprovalBindings[0].CriterionID != "manual-ok" {
		t.Fatalf("expected persisted approval binding in checkpoint.json, got %+v err=%v", cp, err)
	}

	// 重启并重新运行独立验收（同一候选与规约 v1）：有效绑定自动复用，不再重复要求人工确认。
	restarted := newIsolatedTestService(t, Dependencies{Sessions: rt, SessionsDir: svc.sessionsDir})
	vAgain, err := restarted.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil || !vAgain.AllRequiredPassed || vAgain.Counts.PendingManual != 0 {
		t.Fatalf("expected valid approval binding to persist across restart/reverify, got %+v err=%v", vAgain, err)
	}

	// 规约升至 v2：旧审批绑定自动失效，重新进入 pending_manual。
	if _, err := restarted.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			acceptanceArtifactCriterion("ac-out", "out.txt"),
			{ID: "manual-ok", Title: "Manual OK v2", Required: true, Kind: workflow.CriterionKindManual},
		},
	}); err != nil {
		t.Fatal(err)
	}
	v2, err := restarted.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil || v2.AllRequiredPassed || v2.Counts.PendingManual != 1 {
		t.Fatalf("bumped spec version MUST invalidate old approval binding, got %+v err=%v", v2, err)
	}

	// 新候选提交（新 turn/attempt）：旧审批绑定同样失效。
	if _, err := restarted.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{
		SessionID: sessionID, TributaryID: tribID, Message: "bump file", SkipAutoVerify: true,
	}); err != nil {
		t.Fatal(err)
	}
	vNewCand, err := restarted.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil || vNewCand.AllRequiredPassed || vNewCand.Counts.PendingManual != 1 {
		t.Fatalf("new candidate MUST invalidate old approval binding, got %+v err=%v", vNewCand, err)
	}
}

func TestFlockFileNotUnlinkedAndCancelledTurnWritesCheckpoint(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	var cancelNext atomic.Bool
	rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if cancelNext.Load() {
			return executor.InvokeResult{}, context.Canceled
		}
		return executor.InvokeResult{Text: "ok"}, nil
	})
	svc := newReviewAcceptanceService(t, rt, nil)
	sessionID, tribID, tribDir, _ := startReviewTributary(t, svc, repo, "cancel-cp")

	lockPath := filepath.Join(tribDir, "locks", "tributary.flock")
	release, ok, err := svc.acquireFileLock(t.Context(), "test:flock", lockPath, "try")
	if err != nil || !ok {
		t.Fatalf("expected flock acquire ok, got ok=%v err=%v", ok, err)
	}
	release()
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("flock file must NEVER be unlinked on unlock: %v", err)
	}

	// 真实取消轮次路径：通过 context.WithoutCancel 保证 checkpoint.json 写入 cancelled。
	cancelNext.Store(true)
	cancelledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _ = svc.SendTributaryMessage(cancelledCtx, SendTributaryMessageRequest{
		SessionID: sessionID, TributaryID: tribID, Message: "cancel me", SkipAutoVerify: true,
	})
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.finishTributaryAttempt(cancelledCtx, tribDir, &cp, "", "", workflow.AttemptStatusCancelled)
	after, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil || after.Status != workflow.AttemptStatusCancelled {
		t.Fatalf("expected cancelled checkpoint written with detached ctx, got %+v err=%v", after, err)
	}
}

func TestSplitBrainCrashReconcilesWhenCheckpointCompletedButTributaryRunning(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	var builderCalls atomic.Int32
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		builderCalls.Add(1)
		if err := os.WriteFile(filepath.Join(req.WorkDir, "split.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc := newReviewAcceptanceService(t, rt, nil)
	sessionID, tribID, tribDir, rec := startReviewTributary(t, svc, repo, "split-brain")
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sessionID, TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-split", "split.txt")},
	}); err != nil {
		t.Fatal(err)
	}

	// 模拟分裂状态崩溃：checkpoint.json 已标 completed，但 tributary.json 仍停留在 running 且缺失候选。
	crashedSHA := rec.LatestCommitSHA
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil || cp.Status != workflow.AttemptStatusCompleted || cp.CandidateSHA != crashedSHA {
		t.Fatalf("expected completed checkpoint with %s, got %+v err=%v", crashedSHA, cp, err)
	}
	freshRec, err := loadTributaryRecord(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	freshRec.Status = "running"
	freshRec.LatestCommitSHA = ""
	clearTributaryVerification(&freshRec)
	if err := saveTributaryRecord(tribDir, freshRec); err != nil {
		t.Fatal(err)
	}

	restarted := newIsolatedTestService(t, Dependencies{Sessions: rt, SessionsDir: svc.sessionsDir})
	res, err := restarted.ReconcileTributaryAttempt(t.Context(), sessionID, tribID)
	if err != nil {
		t.Fatalf("ReconcileTributaryAttempt failed: %v", err)
	}
	if builderCalls.Load() != 1 {
		t.Fatalf("reconcile must not re-run Builder, calls=%d", builderCalls.Load())
	}
	if res.View.Tributary.LatestCommitSHA != crashedSHA || res.View.Tributary.Status == "running" {
		t.Fatalf("split-brain reconcile failed to recover tributary.json: %+v", res.View.Tributary)
	}
	if res.View.Tributary.Acceptance == nil || !res.View.Tributary.Acceptance.AllRequiredPassed {
		t.Fatalf("split-brain recovered candidate must pass A1 verification: %+v", res.View.Tributary.Acceptance)
	}
}

func TestAbsorbBlockedByCheckpointRecoveryOrSchemaError(t *testing.T) {
	runParallel(t)
	t.Run("needs-confirmation-blocks-fast-path-absorb", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
			if err := os.WriteFile(filepath.Join(req.WorkDir, "fast.txt"), []byte("ok\n"), 0o600); err != nil {
				return executor.InvokeResult{}, err
			}
			return executor.InvokeResult{Text: "done"}, nil
		})
		svc := newReviewAcceptanceService(t, rt, nil)
		sessionID, tribID, tribDir, _ := startReviewTributary(t, svc, repo, "fast-needs-confirm")
		cp, err := evidence.LoadAttemptCheckpoint(tribDir)
		if err != nil {
			t.Fatal(err)
		}
		cp.Status = workflow.AttemptStatusNeedsConfirmation
		if err := evidence.SaveAttemptCheckpoint(tribDir, cp); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err == nil {
			t.Fatal("AbsorbTributaryToMain must reject needs_confirmation checkpoint even without AcceptanceSpec")
		}
		rec, err := loadTributaryRecord(tribDir)
		if err != nil || rec.Absorbed {
			t.Fatalf("blocked absorb must not persist Absorbed=true: %+v err=%v", rec, err)
		}
	})

	t.Run("incompatible-schema-blocks-fast-path-absorb", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
			if err := os.WriteFile(filepath.Join(req.WorkDir, "fast.txt"), []byte("ok\n"), 0o600); err != nil {
				return executor.InvokeResult{}, err
			}
			return executor.InvokeResult{Text: "done"}, nil
		})
		svc := newReviewAcceptanceService(t, rt, nil)
		sessionID, tribID, tribDir, _ := startReviewTributary(t, svc, repo, "fast-future-cp")
		raw := []byte("{\n  \"schema_version\": 99,\n  \"future_field\": true\n}\n")
		cpPath := filepath.Join(tribDir, evidence.CheckpointFileName)
		if err := os.WriteFile(cpPath, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		before := evidence.Sum(raw)
		if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err == nil {
			t.Fatal("AbsorbTributaryToMain must reject incompatible_schema checkpoint")
		}
		after, _ := os.ReadFile(cpPath)
		if evidence.Sum(after) != before {
			t.Fatal("blocked absorb mutated incompatible checkpoint.json")
		}
		rec, err := loadTributaryRecord(tribDir)
		if err != nil || rec.Absorbed {
			t.Fatalf("blocked absorb must not persist Absorbed=true: %+v err=%v", rec, err)
		}
	})
}

func TestUnknownSchemaHeaderFirstAndPreservesDiskVersion(t *testing.T) {
	runParallel(t)
	t.Run("future-tributary-with-incompatible-field-type", func(t *testing.T) {
		svc, _, _ := newIsolatedCatalogService(t)
		repo, _ := makeGitRepoFixture(t)
		sess, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
		if err != nil {
			t.Fatal(err)
		}
		tribID := "trib-v99-shape"
		tribDir, err := svc.tributaryDirPath(sess.Session.ID, tribID)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(tribDir, 0o700); err != nil {
			t.Fatal(err)
		}
		raw := []byte("{\n  \"schema_version\": 99,\n  \"id\": \"trib-v99-shape\",\n  \"status\": {\"phase\": \"running\"}\n}\n")
		path := filepath.Join(tribDir, tributaryFileName)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		before := evidence.Sum(raw)

		_, loadErr := loadTributaryRecord(tribDir)
		var ae *AppError
		if !errors.As(loadErr, &ae) || ae.Code != "incompatible_schema" || ae.Retryable {
			t.Fatalf("expected permanent incompatible_schema (not corrupt_record), got %v", loadErr)
		}
		insp, err := svc.InspectTributaryCheckpoint(t.Context(), sess.Session.ID, tribID)
		if err != nil {
			t.Fatal(err)
		}
		if insp.Observation.Disposition != workflow.RecoveryIncompatibleSchema || insp.Observation.DiskSchemaVersion != 99 {
			t.Fatalf("expected DiskSchemaVersion=99 in observation, got %+v", insp.Observation)
		}
		snap, err := svc.GetSessionSnapshot(t.Context(), sess.Session.ID)
		if err != nil || len(snap.Tributaries) != 1 || snap.Tributaries[0].Recovery == nil || snap.Tributaries[0].Recovery.DiskSchemaVersion != 99 {
			t.Fatalf("expected DiskSchemaVersion=99 in snapshot, got %+v err=%v", snap, err)
		}
		after, _ := os.ReadFile(path)
		if evidence.Sum(after) != before {
			t.Fatal("future tributary.json was mutated")
		}
	})

	t.Run("future-session-with-incompatible-field-type", func(t *testing.T) {
		dir := t.TempDir()
		raw := []byte("{\n  \"schema_version\": 99,\n  \"id\": \"sess-v99\",\n  \"title\": [\"array-title\"]\n}\n")
		path := filepath.Join(dir, sessionFileName)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		before := evidence.Sum(raw)
		_, loadErr := loadSessionRecord(dir)
		var ae *AppError
		if !errors.As(loadErr, &ae) || ae.Code != "incompatible_schema" || ae.Retryable {
			t.Fatalf("expected permanent incompatible_schema (not corrupt_record), got %v", loadErr)
		}
		after, _ := os.ReadFile(path)
		if evidence.Sum(after) != before {
			t.Fatal("future session.json was mutated")
		}
	})
}
