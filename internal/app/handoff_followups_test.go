package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

func TestPrepareAndReserveRoleHandoffReplayGuards(t *testing.T) {
	runParallel(t)
	var revCalls atomic.Int32
	inv := &fakeReviewInvoker{
		fn: func(_ context.Context, _ executor.InvokeRequest) (executor.InvokeResult, error) {
			revCalls.Add(1)
			return executor.InvokeResult{Text: `{"verdict":"approve","summary":"ok"}`}, nil
		},
	}
	svc, sid, tid, headSHA := setupReviewFixture(t, inv)
	if _, err := svc.RunTributaryReview(context.Background(), RunTributaryReviewRequest{
		SessionID: sid, TributaryID: tid, ReviewerProfile: "opencode-acp", CandidateSHA: headSHA, Platform: "windows",
	}); err != nil {
		t.Fatalf("initial review failed: %v", err)
	}
	listed, err := svc.ListHandoffEnvelopes(sid, tid)
	if err != nil || len(listed.Envelopes) != 1 {
		t.Fatalf("expected 1 role handoff envelope, err=%v got=%d", err, len(listed.Envelopes))
	}
	origEnv := listed.Envelopes[0]
	sessionDir, err := svc.sessionDirPath(sid)
	if err != nil {
		t.Fatal(err)
	}
	mainRec, err := loadSessionRecord(sessionDir)
	if err != nil {
		t.Fatal(err)
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, tid)
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	staleGuard, err := svc.loadOrInitGuardState(tribDir, sid, tid)
	if err != nil {
		t.Fatal(err)
	}
	prof, err := svc.resolveReviewerProfile("opencode-acp")
	if err != nil {
		t.Fatal(err)
	}

	// 1. 篡改 payload 但保留旧摘要 -> untrusted_handoff。
	tampered := origEnv
	tampered.Goal = "tampered role goal"
	var ae *AppError
	if _, _, _, _, rep, _, rErr := svc.prepareAndReserveRoleHandoff(
		context.Background(), mainRec, tribDir, trib, staleGuard, prof, "rev-tampered", "", &tampered, false, "",
	); !errors.As(rErr, &ae) || ae.Code != "untrusted_handoff" || rep != nil {
		t.Fatalf("expected untrusted_handoff with nil replay, got err=%v rep=%v", rErr, rep)
	}

	// 2. 重算合法摘要但同 handoff_id 内容冲突 -> handoff_content_mismatch。
	conflicting := origEnv
	conflicting.Goal = "conflicting valid role goal"
	conflicting.ContentSHA256 = ""
	sum, err := evidence.ComputeHandoffContentSHA256(conflicting)
	if err != nil {
		t.Fatal(err)
	}
	conflicting.ContentSHA256 = sum
	if _, _, _, _, rep, _, rErr := svc.prepareAndReserveRoleHandoff(
		context.Background(), mainRec, tribDir, trib, staleGuard, prof, "rev-conflict", "", &conflicting, false, "",
	); !errors.As(rErr, &ae) || ae.Code != "handoff_content_mismatch" || rep != nil {
		t.Fatalf("expected handoff_content_mismatch with nil replay, got err=%v rep=%v", rErr, rep)
	}

	// 3. guard/state.json 写入未同步到 accepted.json 的 read_file 撤权，调用方传入旧 staleGuard -> 仍须重读并阻断。
	liveGuard, err := svc.loadOrInitGuardState(tribDir, sid, tid)
	if err != nil {
		t.Fatal(err)
	}
	liveGuard.Revocations = append(liveGuard.Revocations, workflow.CapabilityRevocation{
		RevocationID: "rev-role-unsynced", TributaryID: tid, Capability: "read_file",
		TargetPrefix: "", PolicyVersion: liveGuard.PolicyVersion, Active: true, RevokedAt: time.Now().UTC(),
	})
	if err := saveGuardState(tribDir, liveGuard); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, rep, _, rErr := svc.prepareAndReserveRoleHandoff(
		context.Background(), mainRec, tribDir, trib, staleGuard, prof, "rev-revoked", "", &origEnv, false, "",
	); !errors.As(rErr, &ae) || ae.Code != "capability_revoked" || rep != nil {
		t.Fatalf("expected capability_revoked with nil replay, got err=%v rep=%v", rErr, rep)
	}

	// 4. paused_guard_failure 下传入旧 staleGuard -> 仍须重读并阻断。
	if err := svc.RecordGuardPause(context.Background(), sid, tid, "pause role handoff"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, rep, _, rErr := svc.prepareAndReserveRoleHandoff(
		context.Background(), mainRec, tribDir, trib, staleGuard, prof, "rev-paused", "", &origEnv, false, "",
	); !errors.As(rErr, &ae) || ae.Code != "guard_paused" || rep != nil {
		t.Fatalf("expected guard_paused with nil replay, got err=%v rep=%v", rErr, rep)
	}
	if revCalls.Load() != 1 {
		t.Fatalf("expected reviewer invoked once across replay guards, got %d", revCalls.Load())
	}
}

func TestAcceptHandoffReadOnlyRoleChecksDriftWithoutCommit(t *testing.T) {
	t.Parallel()
	t.Run("clean-planner", func(t *testing.T) {
		runParallel(t)
		rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
			if req.Profile.ID == "fake-a" {
				if err := os.WriteFile(filepath.Join(req.WorkDir, "base.txt"), []byte("a\n"), 0o600); err != nil {
					return executor.InvokeResult{}, err
				}
				return executor.InvokeResult{Text: "init"}, nil
			}
			return executor.InvokeResult{Text: "planner readonly summary"}, nil
		})
		svc, _, sid, tid, tribDir, candA := setupHandoffTestTributary(t, rt, nil)
		exp, err := svc.ExportHandoffEnvelope(context.Background(), ExportHandoffRequest{
			SessionID: sid, TributaryID: tid, Kind: workflow.HandoffKindExecutor,
			TargetRole: workflow.RolePlanner, TargetProfile: "fake-b", Goal: "readonly planning",
		})
		if err != nil {
			t.Fatal(err)
		}
		res, err := svc.AcceptHandoffEnvelope(context.Background(), AcceptHandoffRequest{
			SessionID: sid, TributaryID: tid, HandoffID: exp.Envelope.HandoffID,
			TargetProfile: "fake-b", ConfirmedByUser: true, ExpectedContentSHA256: exp.Envelope.ContentSHA256,
			SkipAutoVerify: true,
		})
		if err != nil {
			t.Fatalf("clean planner handoff failed: %v", err)
		}
		if res.View == nil || !res.View.Tributary.NoEdit || res.View.Tributary.Status != "completed" || res.View.Tributary.LatestCommitSHA != candA {
			t.Fatalf("unexpected clean planner state: view=%+v candA=%s", res.View, candA)
		}
		cp, err := evidence.LoadAttemptCheckpoint(tribDir)
		if err != nil || cp.Status != workflow.AttemptStatusCompleted {
			t.Fatalf("expected completed checkpoint, err=%v cp=%+v", err, cp)
		}
	})

	for _, role := range []workflow.Role{workflow.RolePlanner, workflow.RoleReviewer} {
		t.Run("dirty-"+string(role), func(t *testing.T) {
			runParallel(t)
			rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
				if req.Profile.ID == "fake-a" {
					if err := os.WriteFile(filepath.Join(req.WorkDir, "base.txt"), []byte("a\n"), 0o600); err != nil {
						return executor.InvokeResult{}, err
					}
					return executor.InvokeResult{Text: "init"}, nil
				}
				if err := os.WriteFile(filepath.Join(req.WorkDir, "rogue.txt"), []byte("dirty\n"), 0o600); err != nil {
					return executor.InvokeResult{}, err
				}
				return executor.InvokeResult{Text: "mutated"}, nil
			})
			svc, repo, sid, tid, tribDir, candA := setupHandoffTestTributary(t, rt, nil)
			exp, err := svc.ExportHandoffEnvelope(context.Background(), ExportHandoffRequest{
				SessionID: sid, TributaryID: tid, Kind: workflow.HandoffKindExecutor,
				TargetRole: role, TargetProfile: "fake-b", Goal: "readonly drift check",
			})
			if err != nil {
				t.Fatal(err)
			}
			res, err := svc.AcceptHandoffEnvelope(context.Background(), AcceptHandoffRequest{
				SessionID: sid, TributaryID: tid, HandoffID: exp.Envelope.HandoffID,
				TargetProfile: "fake-b", ConfirmedByUser: true, ExpectedContentSHA256: exp.Envelope.ContentSHA256,
				SkipAutoVerify: true,
			})
			var ae *AppError
			if !errors.As(err, &ae) || ae.Code != "drift" {
				t.Fatalf("expected drift error for dirty %s, got %v", role, err)
			}
			if res.View == nil || res.View.Tributary.LatestCommitSHA != candA || res.View.Tributary.Status != "error" {
				t.Fatalf("expected LatestCommitSHA unchanged and status error, got view=%+v candA=%s", res.View, candA)
			}
			cp, cpErr := evidence.LoadAttemptCheckpoint(tribDir)
			if cpErr != nil || cp.Status != workflow.AttemptStatusFailed || cp.CandidateSHA != "" {
				t.Fatalf("expected failed checkpoint with empty candidate, err=%v cp=%+v", cpErr, cp)
			}
			own, oErr := svc.workspaces.InspectWorktreeOwnership(context.Background(), workspace.OwnershipCheckRequest{
				Repo: repo, WorktreePath: res.View.Tributary.WorktreePath, BranchRef: res.View.Tributary.WorktreeBranch,
				StartSHA: res.View.Tributary.BaseSHA, TributaryID: tid, AttemptID: cp.AttemptID,
			})
			if oErr != nil || own.Clean || own.HeadSHA != candA || !slices.Contains(own.DirtyPaths, "rogue.txt") {
				t.Fatalf("expected rogue.txt left uncommitted on candA, err=%v own=%+v", oErr, own)
			}
		})
	}
}

func TestRunTributaryReviewRefreshesCharterAfterPolicyBump(t *testing.T) {
	runParallel(t)
	var (
		capturedPolicy  string
		capturedCharter string
	)
	inv := &fakeReviewInvoker{
		fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
			if req.Guard != nil {
				capturedPolicy = req.Guard.PolicyVersion
				if req.Guard.Charter != nil {
					capturedCharter = req.Guard.Charter.PolicyVersion
				}
			}
			return executor.InvokeResult{Text: `{"verdict":"approve","summary":"ok"}`}, nil
		},
	}
	svc, sid, tid, headSHA := setupReviewFixture(t, inv)
	var bumped string
	var once sync.Once
	svc.beforeRoleHandoffLock = func() {
		once.Do(func() {
			reauth, err := svc.ReauthorizePolicy(context.Background(), ReauthorizePolicyRequest{
				SessionID: sid, TributaryID: tid, Evidence: "concurrent policy bump",
			})
			if err != nil {
				t.Errorf("concurrent ReauthorizePolicy failed: %v", err)
				return
			}
			bumped = reauth.PolicyVersion
		})
	}
	if _, err := svc.RunTributaryReview(context.Background(), RunTributaryReviewRequest{
		SessionID: sid, TributaryID: tid, ReviewerProfile: "opencode-acp", CandidateSHA: headSHA, Platform: "windows",
	}); err != nil {
		t.Fatalf("RunTributaryReview failed after concurrent policy bump: %v", err)
	}
	if bumped == "" || bumped == workflow.DefaultPolicyVersion {
		t.Fatalf("expected bumped policy version, got %q", bumped)
	}
	if capturedPolicy != bumped || capturedCharter != bumped {
		t.Fatalf("expected refreshed guard/charter policy %q, got guard=%q charter=%q", bumped, capturedPolicy, capturedCharter)
	}
	gv, err := svc.InspectGuardState(sid, tid)
	if err != nil || gv.Charter == nil || gv.Charter.PolicyVersion != bumped {
		t.Fatalf("expected persisted charter policy %q, err=%v charter=%+v", bumped, err, gv.Charter)
	}
}

func TestAcceptHandoffRollbackOnPersistFailure(t *testing.T) {
	runParallel(t)
	var callsB atomic.Int32
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if req.Profile.ID == "fake-b" {
			callsB.Add(1)
		}
		name := "init.txt"
		if req.Profile.ID == "fake-b" {
			name = "after-retry.txt"
		}
		if err := os.WriteFile(filepath.Join(req.WorkDir, name), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "ok"}, nil
	})
	svc, _, sid, tid, tribDir, _ := setupHandoffTestTributary(t, rt, nil)
	exp, err := svc.ExportHandoffEnvelope(context.Background(), ExportHandoffRequest{
		SessionID: sid, TributaryID: tid, Kind: workflow.HandoffKindExecutor,
		TargetRole: workflow.RoleBuilder, TargetProfile: "fake-b", AllowedScope: []string{"internal/app"}, Goal: "rollback test",
	})
	if err != nil {
		t.Fatal(err)
	}
	prevCP, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	assertRolledBack := func(step string) {
		t.Helper()
		cp, cErr := evidence.LoadAttemptCheckpoint(tribDir)
		if cErr != nil || cp.AttemptID != prevCP.AttemptID || cp.Status != prevCP.Status || cp.HandoffID != prevCP.HandoffID {
			t.Fatalf("%s: checkpoint not rolled back: err=%v got=%+v want=%+v", step, cErr, cp, prevCP)
		}
		ledger, lErr := evidence.LoadHandoffLedger(tribDir)
		if lErr != nil {
			t.Fatalf("%s: load ledger failed: %v", step, lErr)
		}
		if _, found := findAcceptanceByID(ledger, exp.Envelope.HandoffID); found {
			t.Fatalf("%s: orphan handoff acceptance left in ledger", step)
		}
		trib, tErr := loadTributaryRecord(tribDir)
		if tErr != nil || trib.Status == "running" {
			t.Fatalf("%s: tributary left running: err=%v status=%s", step, tErr, trib.Status)
		}
	}
	req := AcceptHandoffRequest{
		SessionID: sid, TributaryID: tid, HandoffID: exp.Envelope.HandoffID,
		TargetProfile: "fake-b", ConfirmedByUser: true, ExpectedContentSHA256: exp.Envelope.ContentSHA256,
		SkipAutoVerify: true,
	}

	// 1. SaveAttemptCheckpoint 失败。
	svc.handoffSaveCheckpoint = func(string, workflow.AttemptCheckpoint) error { return errors.New("boom-cp") }
	if _, err := svc.AcceptHandoffEnvelope(context.Background(), req); err == nil {
		t.Fatal("expected checkpoint write failure")
	}
	svc.handoffSaveCheckpoint = nil
	assertRolledBack("checkpoint")

	// 2. SaveHandoffLedger 失败。
	svc.handoffSaveLedger = func(string, workflow.HandoffLedger) error { return errors.New("boom-ledger") }
	if _, err := svc.AcceptHandoffEnvelope(context.Background(), req); err == nil {
		t.Fatal("expected ledger write failure")
	}
	svc.handoffSaveLedger = nil
	assertRolledBack("ledger")

	// 3. saveTributaryRecord 失败。
	svc.handoffSaveTributary = func(string, TributaryRecord) error { return errors.New("boom-trib") }
	if _, err := svc.AcceptHandoffEnvelope(context.Background(), req); err == nil {
		t.Fatal("expected tributary write failure")
	}
	svc.handoffSaveTributary = nil
	assertRolledBack("tributary")

	if callsB.Load() != 0 {
		t.Fatalf("expected 0 fake-b invocations during rollback failures, got %d", callsB.Load())
	}
	// 清除故障注入后使用同一 handoff_id 重试应顺利成功（非 AlreadyAccepted）。
	res, err := svc.AcceptHandoffEnvelope(context.Background(), req)
	if err != nil || res.AlreadyAccepted || callsB.Load() != 1 {
		t.Fatalf("expected clean retry with same handoff_id, err=%v already=%v callsB=%d", err, res.AlreadyAccepted, callsB.Load())
	}
}
