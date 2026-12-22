package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func waitReviewSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func newReviewAcceptanceService(t *testing.T, rt executor.SessionRuntime, runner proc.Runner) *Service {
	t.Helper()
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	deps := Dependencies{
		Sessions:    rt,
		SessionsDir: filepath.Join(base, "sessions"),
	}
	if runner != nil {
		deps.Proc = runner
	}
	return NewServiceWithDeps(deps)
}

func startReviewTributary(t *testing.T, svc *Service, repo, title string) (string, string, string, TributaryRecord) {
	t.Helper()
	sessionID := createAcceptanceSession(t, svc, repo)
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      sessionID,
		Title:          title,
		Brief:          "review-fixture",
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
	tribID := started.View.Tributary.ID
	tribDir, err := svc.tributaryDirPath(sessionID, tribID)
	if err != nil {
		t.Fatal(err)
	}
	return sessionID, tribID, tribDir, started.View.Tributary
}

func requireReviewAppError(t *testing.T, err error) *AppError {
	t.Helper()
	if err == nil {
		t.Fatal("expected AppError, got nil")
	}
	var ae *AppError
	if !errors.As(err, &ae) {
		t.Fatalf("expected *AppError, got %T: %v", err, err)
	}
	return ae
}

func TestAbsorbGateFailClosedWhenEvidenceDamaged(t *testing.T) {
	writeRuntime := func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	}
	cases := []struct {
		name   string
		mutate func(t *testing.T, tribDir, cand string)
	}{
		{
			name: "corrupt-spec-json",
			mutate: func(t *testing.T, tribDir, _ string) {
				path := filepath.Join(acceptanceRoot(tribDir), "specs", "v1.json")
				if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "unknown-spec-schema",
			mutate: func(t *testing.T, tribDir, _ string) {
				path := filepath.Join(acceptanceRoot(tribDir), "specs", "v1.json")
				raw := `{"schema_version":999,"spec_version":1,"created_at":"2026-12-22T00:00:00Z","criteria":[]}`
				if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "confirmed-spec-deleted",
			mutate: func(t *testing.T, tribDir, _ string) {
				path := filepath.Join(acceptanceRoot(tribDir), "specs", "v1.json")
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "corrupt-table-json",
			mutate: func(t *testing.T, tribDir, _ string) {
				matches, err := filepath.Glob(filepath.Join(acceptanceRoot(tribDir), "runs", "*", "table.json"))
				if err != nil || len(matches) != 1 {
					t.Fatalf("expected one table, got %v err=%v", matches, err)
				}
				if err := os.WriteFile(matches[0], []byte("{broken"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "valid-spec-missing-required-item",
			mutate: func(t *testing.T, tribDir, cand string) {
				root := acceptanceRoot(tribDir)
				spec, err := evidence.LoadAcceptanceSpec(root, 1)
				if err != nil {
					t.Fatal(err)
				}
				table, err := evidence.LoadAcceptanceTable(root, spec.SpecSHA256, cand)
				if err != nil {
					t.Fatal(err)
				}
				kept := make([]workflow.CriterionEvidence, 0, len(table.Items))
				for _, item := range table.Items {
					if item.CriterionID != "ac-art" {
						kept = append(kept, item)
					}
				}
				table.Items = kept
				agg := workflow.AggregateAcceptanceStatus(spec, kept)
				table.AllRequiredPassed = agg.AllRequiredPassed
				table.Counts = agg.Counts
				if err := evidence.SaveAcceptanceTable(root, table); err != nil {
					t.Fatalf("save mutated table: %v", err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, _ := makeGitRepoFixture(t)
			rt := newFakeSessionRuntime(writeRuntime)
			svc := newReviewAcceptanceService(t, rt, nil)
			sessionID, tribID, tribDir, trib := startReviewTributary(t, svc, repo, "review-"+tc.name)
			cand := trib.LatestCommitSHA
			if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
				SessionID:   sessionID,
				TributaryID: tribID,
				Criteria:    []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-art", "out.txt")},
			}); err != nil {
				t.Fatalf("ConfirmAcceptanceSpec failed: %v", err)
			}
			view, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
			if err != nil {
				t.Fatalf("baseline verify failed: %v", err)
			}
			if !view.AllRequiredPassed || !view.GateEligible {
				t.Fatalf("baseline must pass before mutation: %+v", view)
			}

			tc.mutate(t, tribDir, cand)

			if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err == nil {
				t.Fatal("absorb must fail closed after evidence damage")
			} else {
				requireReviewAppError(t, err)
			}
			rec, err := loadTributaryRecord(tribDir)
			if err != nil {
				t.Fatalf("load record failed: %v", err)
			}
			if rec.Absorbed {
				t.Fatal("damaged evidence must not write Absorbed=true")
			}

			inspect, inspectErr := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
			if inspectErr == nil && (inspect.AllRequiredPassed || inspect.GateEligible) {
				t.Fatalf("inspect must not show current all-passed after damage: %+v", inspect)
			}
		})
	}
}

type gatedArtifactChecker struct {
	started chan struct{}
	release chan struct{}
}

func (g *gatedArtifactChecker) Kind() workflow.CriterionKind {
	return workflow.CriterionKindArtifact
}

func (g *gatedArtifactChecker) Check(ctx context.Context, criterion workflow.CriterionSpec, eval verifier.CriterionContext) (workflow.CriterionEvidence, error) {
	select {
	case g.started <- struct{}{}:
	default:
	}
	select {
	case <-g.release:
	case <-ctx.Done():
		return workflow.CriterionEvidence{
			CriterionID:  criterion.ID,
			Kind:         criterion.Kind,
			Status:       workflow.CriterionStatusBlocked,
			Summary:      "cancelled",
			CandidateSHA: eval.CandidateSHA,
			SpecVersion:  eval.SpecVersion,
			SpecSHA256:   eval.SpecSHA256,
			CheckedAt:    time.Now().UTC(),
		}, nil
	}
	return verifier.NewArtifactChecker().Check(ctx, criterion, eval)
}

func newGatedAcceptanceService(t *testing.T, rt executor.SessionRuntime) (*Service, *gatedArtifactChecker) {
	t.Helper()
	gated := &gatedArtifactChecker{started: make(chan struct{}, 2), release: make(chan struct{})}
	registry := verifier.NewCheckerRegistry()
	if err := registry.Register(gated); err != nil {
		t.Fatal(err)
	}
	svc := newAcceptanceService(t, rt, verifier.NewSuiteEvaluatorWithRegistry(registry, nil))
	return svc, gated
}

func TestVerifyAcceptanceDoesNotOverwriteNewTurn(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	bStarted := make(chan struct{})
	releaseB := make(chan struct{})
	rt := newFakeSessionRuntime(func(ctx context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if strings.Contains(req.Prompt, "second-turn") {
			close(bStarted)
			select {
			case <-releaseB:
			case <-ctx.Done():
				return executor.InvokeResult{}, ctx.Err()
			}
			if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("second\n"), 0o600); err != nil {
				return executor.InvokeResult{}, err
			}
			return executor.InvokeResult{Text: "second done"}, nil
		}
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("first\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "first done"}, nil
	})
	svc, gated := newGatedAcceptanceService(t, rt)
	sessionID, tribID, _, trib := startReviewTributary(t, svc, repo, "review-new-turn")
	candA := trib.LatestCommitSHA
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID:   sessionID,
		TributaryID: tribID,
		Criteria:    []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-art", "out.txt")},
	}); err != nil {
		t.Fatalf("ConfirmAcceptanceSpec failed: %v", err)
	}

	verifyDone := make(chan error, 1)
	go func() {
		_, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
		verifyDone <- err
	}()
	waitReviewSignal(t, gated.started, "verification A to start")

	sendDone := make(chan error, 1)
	go func() {
		_, err := svc.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{
			SessionID:      sessionID,
			TributaryID:    tribID,
			Message:        "second-turn",
			SkipAutoVerify: true,
		})
		sendDone <- err
	}()
	waitReviewSignal(t, bStarted, "second turn B to start")

	close(gated.release)
	if err := <-verifyDone; err == nil {
		t.Fatal("stale verification must return an error")
	} else {
		requireReviewAppError(t, err)
	}

	inspect, err := svc.InspectTributary(sessionID, tribID)
	if err != nil {
		t.Fatalf("InspectTributary failed: %v", err)
	}
	if inspect.Tributary.Status != "running" {
		t.Fatalf("stale verify overwrote running status: %+v", inspect.Tributary)
	}
	if inspect.Tributary.VerifyRan || inspect.Tributary.VerifyPassed {
		t.Fatalf("stale verify wrote Verify* projection: %+v", inspect.Tributary)
	}
	if inspect.Tributary.Acceptance != nil && inspect.Tributary.Acceptance.AllRequiredPassed {
		t.Fatalf("stale verify projected acceptance passed: %+v", inspect.Tributary.Acceptance)
	}
	if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err == nil {
		t.Fatal("running tributary must not be absorbable")
	}

	close(releaseB)
	if err := <-sendDone; err != nil {
		t.Fatalf("second turn failed: %v", err)
	}
	final, err := svc.InspectTributary(sessionID, tribID)
	if err != nil {
		t.Fatalf("InspectTributary final failed: %v", err)
	}
	if final.Tributary.LatestCommitSHA == "" || final.Tributary.LatestCommitSHA == candA {
		t.Fatalf("expected new candidate after B, A=%s final=%s", candA, final.Tributary.LatestCommitSHA)
	}
}

func TestVerifyAcceptanceStaleWhenSpecUpgraded(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, gated := newGatedAcceptanceService(t, rt)
	sessionID, tribID, _, _ := startReviewTributary(t, svc, repo, "review-spec-upgrade")
	criteria := []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-art", "out.txt")}
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{SessionID: sessionID, TributaryID: tribID, Criteria: criteria}); err != nil {
		t.Fatalf("confirm v1 failed: %v", err)
	}
	verifyDone := make(chan error, 1)
	go func() {
		_, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
		verifyDone <- err
	}()
	waitReviewSignal(t, gated.started, "verification v1 to start")
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{SessionID: sessionID, TributaryID: tribID, Criteria: criteria}); err != nil {
		t.Fatalf("confirm v2 failed: %v", err)
	}
	close(gated.release)
	if err := <-verifyDone; err == nil {
		t.Fatal("stale v1 verification must return an error after v2 confirm")
	} else {
		requireReviewAppError(t, err)
	}

	current, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil {
		t.Fatalf("InspectAcceptance current failed: %v", err)
	}
	if current.SpecVersion != 2 || current.AllRequiredPassed || current.GateEligible {
		t.Fatalf("current projection must be v2 unverified, got %+v", current)
	}
	inspect, err := svc.InspectTributary(sessionID, tribID)
	if err != nil {
		t.Fatalf("InspectTributary failed: %v", err)
	}
	if inspect.Tributary.Acceptance == nil || inspect.Tributary.Acceptance.SpecVersion != 2 || inspect.Tributary.Acceptance.AllRequiredPassed {
		t.Fatalf("record projection must not be overwritten by stale v1: %+v", inspect.Tributary.Acceptance)
	}
	if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err == nil {
		t.Fatal("spec v2 without evidence must block absorb")
	}
	history, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID, SpecVersion: 1})
	if err != nil {
		t.Fatalf("InspectAcceptance history v1 failed: %v", err)
	}
	if history.IsCurrent || !history.HasEvidence {
		t.Fatalf("v1 evidence should remain historical, got %+v", history)
	}
}

func TestVerifyAcceptanceSerializesWithManualConfirmAndSecondVerify(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, gated := newGatedAcceptanceService(t, rt)
	sessionID, tribID, _, trib := startReviewTributary(t, svc, repo, "review-serial")
	cand := trib.LatestCommitSHA
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID:   sessionID,
		TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			acceptanceArtifactCriterion("ac-art", "out.txt"),
			acceptanceManualCriterion("ac-manual"),
		},
	}); err != nil {
		t.Fatalf("ConfirmAcceptanceSpec failed: %v", err)
	}
	verifyDone := make(chan error, 1)
	go func() {
		_, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
		verifyDone <- err
	}()
	waitReviewSignal(t, gated.started, "verification to start")

	ctx2, cancel2 := context.WithTimeout(t.Context(), 300*time.Millisecond)
	_, secondErr := svc.VerifyTributaryAcceptance(ctx2, VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	cancel2()
	requireAppErrorCode(t, secondErr, "input")

	manualDone := make(chan error, 1)
	go func() {
		_, err := svc.ConfirmManualCriterion(ConfirmManualCriterionRequest{
			SessionID:    sessionID,
			TributaryID:  tribID,
			CriterionID:  "ac-manual",
			CandidateSHA: cand,
			SpecVersion:  1,
			Note:         "serialized manual approval",
		})
		manualDone <- err
	}()
	select {
	case err := <-manualDone:
		t.Fatalf("manual confirm must wait for in-flight verification, returned early: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	close(gated.release)
	if err := <-verifyDone; err != nil {
		t.Fatalf("verification failed: %v", err)
	}
	if err := <-manualDone; err != nil {
		t.Fatalf("manual confirm failed after serialization: %v", err)
	}
	view, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil {
		t.Fatalf("InspectAcceptance failed: %v", err)
	}
	if !view.AllRequiredPassed || !view.GateEligible {
		t.Fatalf("manual confirmation lost or not serialized: %+v", view)
	}
}

type failWorktreeRemoveRunner struct {
	base proc.Runner
}

func (r *failWorktreeRemoveRunner) Run(ctx context.Context, spec proc.Spec) (proc.Result, error) {
	hasWorktree, hasRemove := false, false
	for _, arg := range spec.Args {
		if arg == "worktree" {
			hasWorktree = true
		}
		if arg == "remove" {
			hasRemove = true
		}
	}
	if hasWorktree && hasRemove {
		return proc.Result{}, errors.New("injected worktree remove failure")
	}
	return r.base.Run(ctx, spec)
}

func TestAcceptanceCleanupFailureInvalidatesAndCanRecover(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	runner := &failWorktreeRemoveRunner{base: proc.NewOSRunner()}
	svc := newReviewAcceptanceService(t, rt, runner)
	sessionID, tribID, tribDir, _ := startReviewTributary(t, svc, repo, "review-cleanup")
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID:   sessionID,
		TributaryID: tribID,
		Criteria:    []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-art", "out.txt")},
	}); err != nil {
		t.Fatalf("ConfirmAcceptanceSpec failed: %v", err)
	}
	if _, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID}); err == nil {
		t.Fatal("cleanup failure must surface as error")
	} else {
		requireReviewAppError(t, err)
	}

	inspect, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil {
		t.Fatalf("InspectAcceptance failed: %v", err)
	}
	if inspect.AllRequiredPassed || inspect.GateEligible || inspect.Counts.Blocked == 0 {
		t.Fatalf("cleanup failure must leave blocked non-passing table: %+v", inspect)
	}
	if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err == nil {
		t.Fatal("cleanup failure must block absorb")
	}
	rec, err := loadTributaryRecord(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Absorbed {
		t.Fatal("cleanup failure must not absorb")
	}

	wtRoot := filepath.Join(acceptanceRoot(tribDir), "wt")
	entries, err := os.ReadDir(wtRoot)
	if err != nil || len(entries) == 0 {
		t.Fatalf("failed cleanup must leave recoverable checkout on disk: entries=%v err=%v", entries, err)
	}
	checkoutDir := filepath.Join(wtRoot, entries[0].Name())
	if st, err := os.Stat(checkoutDir); err != nil || !st.IsDir() {
		t.Fatalf("checkout dir missing after failed cleanup: %v", err)
	}
	runGitOutput(t, repo, "worktree", "remove", "--force", checkoutDir)
	runGitOutput(t, repo, "worktree", "prune")
	if _, err := os.Stat(checkoutDir); !os.IsNotExist(err) {
		t.Fatalf("manual recovery should remove checkout dir, stat err=%v", err)
	}
}

func TestAcceptanceTamperedCommandEvidenceBlocksInspectAndAbsorb(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(t *testing.T, root, cand, ref string)
	}{
		{
			name: "tamper-stdout-log",
			mutate: func(t *testing.T, root, _, ref string) {
				logPath := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(ref, ".json")+".stdout.log"))
				if err := os.WriteFile(logPath, []byte("tampered\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "delete-stdout-log",
			mutate: func(t *testing.T, root, _, ref string) {
				logPath := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(ref, ".json")+".stdout.log"))
				if err := os.Remove(logPath); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "wrong-argv-evidence",
			mutate: func(t *testing.T, root, cand, ref string) {
				rec, _, _, err := evidence.LoadCommandEvidence(root, ref)
				if err != nil {
					t.Fatal(err)
				}
				rec.Argv = []string{"git", "status", "--short"}
				rec.ArgvHash = evidence.ArgvHash(rec.Argv)
				if _, err := evidence.SaveCommandEvidence(root, rec, []byte("status ok\n"), []byte("")); err != nil {
					t.Fatal(err)
				}
				_ = cand
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, _ := makeGitRepoFixture(t)
			rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
				if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
					return executor.InvokeResult{}, err
				}
				return executor.InvokeResult{Text: "done"}, nil
			})
			svc := newReviewAcceptanceService(t, rt, nil)
			sessionID, tribID, tribDir, trib := startReviewTributary(t, svc, repo, "review-tamper-"+tc.name)
			cand := trib.LatestCommitSHA
			if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
				SessionID:   sessionID,
				TributaryID: tribID,
				Criteria:    []workflow.CriterionSpec{acceptanceCommandCriterion("ac-head", "git", "rev-parse", "HEAD")},
			}); err != nil {
				t.Fatalf("ConfirmAcceptanceSpec failed: %v", err)
			}
			view, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
			if err != nil {
				t.Fatalf("baseline verify failed: %v", err)
			}
			if !view.AllRequiredPassed {
				t.Fatalf("baseline must pass: %+v", view)
			}
			ref := findAcceptanceItem(t, view.Table, "ac-head").EvidenceRef
			if ref == "" {
				t.Fatal("command evidence ref missing")
			}
			tc.mutate(t, acceptanceRoot(tribDir), cand, ref)

			inspect, inspectErr := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
			if inspectErr == nil && (inspect.AllRequiredPassed || inspect.GateEligible) {
				t.Fatalf("inspect must not show all-passed after evidence tamper: %+v", inspect)
			}
			if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err == nil {
				t.Fatal("absorb must reject tampered command evidence")
			}
			rec, err := loadTributaryRecord(tribDir)
			if err != nil {
				t.Fatal(err)
			}
			if rec.Absorbed {
				t.Fatal("tampered evidence must not absorb")
			}
		})
	}
}
