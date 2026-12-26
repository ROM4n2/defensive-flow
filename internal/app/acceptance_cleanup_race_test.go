package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// 仅在独立检出已完成检查、Git 即将注销 worktree 时暂停，消除时间猜测。
type gatedAcceptanceCleanupRunner struct {
	base    proc.Runner
	started chan struct{}
	release chan struct{}
	fail    bool
}

func (r *gatedAcceptanceCleanupRunner) Run(ctx context.Context, spec proc.Spec) (proc.Result, error) {
	if slices.Contains(spec.Args, "worktree") && slices.Contains(spec.Args, "remove") {
		close(r.started)
		select {
		case <-r.release:
		case <-ctx.Done():
			return proc.Result{}, ctx.Err()
		}
		if r.fail {
			return proc.Result{}, errors.New("injected cleanup failure after pause")
		}
	}
	return r.base.Run(ctx, spec)
}

func TestAbsorbRejectsWhileAcceptanceCleanupIsPending(t *testing.T) {
	runParallel(t)
	for _, tc := range []struct {
		name         string
		previousPass bool
		cleanupFails bool
	}{
		{name: "first-pass-success"},
		{name: "first-pass-failure", cleanupFails: true},
		{name: "repeat-with-existing-pass", previousPass: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, _ := makeGitRepoFixture(t)
			rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
				if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
					return executor.InvokeResult{}, err
				}
				return executor.InvokeResult{Text: "done"}, nil
			})
			svc := newReviewAcceptanceService(t, rt, nil)
			sessionID, tribID, tribDir, _ := startReviewTributary(t, svc, repo, "cleanup-pending")
			if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
				SessionID: sessionID, TributaryID: tribID,
				Criteria: []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-art", "out.txt")},
			}); err != nil {
				t.Fatal(err)
			}
			req := VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID}
			if tc.previousPass {
				view, err := svc.VerifyTributaryAcceptance(t.Context(), req)
				if err != nil || !view.GateEligible {
					t.Fatalf("pre-existing verification failed: %+v %v", view, err)
				}
			}
			// 独立 Service 模拟 CLI/桌面分属不同进程，不共享内存互斥锁。
			runner := &gatedAcceptanceCleanupRunner{
				base: proc.NewOSRunner(), started: make(chan struct{}),
				release: make(chan struct{}), fail: tc.cleanupFails,
			}
			verifySvc := newIsolatedTestService(t, Dependencies{Sessions: rt, SessionsDir: svc.sessionsDir, Proc: runner})
			result, done := make(chan error, 1), make(chan struct{})
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { close(runner.release) }) }
			t.Cleanup(func() {
				release()
				select {
				case <-done:
				case <-time.After(30 * time.Second):
					t.Error("verification did not finish after cleanup released")
				}
			})
			go func() {
				defer close(done)
				_, err := verifySvc.VerifyTributaryAcceptance(t.Context(), req)
				result <- err
			}()
			waitReviewSignal(t, runner.started, "detached checkout cleanup")
			if !tc.previousPass {
				view, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
				if err != nil || view.AllRequiredPassed || view.GateEligible {
					t.Errorf("unfinished cleanup published passing evidence: %+v %v", view, err)
				}
			}
			if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err == nil {
				t.Error("absorb succeeded before detached checkout cleanup completed")
			}
			rec, err := loadTributaryRecord(tribDir)
			if err != nil || rec.Absorbed {
				t.Errorf("premature absorb changed durable state: %+v %v", rec, err)
			}
			release()
			select {
			case err := <-result:
				if (err != nil) != tc.cleanupFails {
					t.Fatalf("verification cleanup outcome: %v; want failure=%v", err, tc.cleanupFails)
				}
			case <-time.After(30 * time.Second):
				t.Fatal("verification did not finish after cleanup released")
			}
			_, err = svc.AbsorbTributaryToMain(sessionID, tribID)
			if (err != nil) != tc.cleanupFails {
				t.Fatalf("absorb after cleanup outcome: %v; want failure=%v", err, tc.cleanupFails)
			}
			rec, err = loadTributaryRecord(tribDir)
			if err != nil || rec.Absorbed == tc.cleanupFails {
				t.Fatalf("wrong durable absorb result after cleanup: %+v %v", rec, err)
			}
			view, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
			if err != nil || view.GateEligible == tc.cleanupFails || view.AllRequiredPassed == tc.cleanupFails {
				t.Fatalf("wrong published evidence after cleanup: %+v %v", view, err)
			}
		})
	}
}
