package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// 人工项只能确认完成独立核验后待人工确认的证据，不能解除取消或清理失败的阻断。
func TestManualConfirmRejectsBlockedAcceptance(t *testing.T) {
	runParallel(t)
	for _, scenario := range []string{"cancelled", "cleanup-failed"} {
		t.Run(scenario, func(t *testing.T) {
			repo, _ := makeGitRepoFixture(t)
			rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
				if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
					return executor.InvokeResult{}, err
				}
				return executor.InvokeResult{Text: "done"}, nil
			})
			svc := newReviewAcceptanceService(t, rt, nil)
			sessionID, tribID, tribDir, trib := startReviewTributary(t, svc, repo, "manual-blocked")
			if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
				SessionID: sessionID, TributaryID: tribID,
				Criteria: []workflow.CriterionSpec{acceptanceManualCriterion("ac-manual")},
			}); err != nil {
				t.Fatal(err)
			}
			verifyReq := VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID}
			if scenario == "cancelled" {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				if _, err := svc.VerifyTributaryAcceptance(ctx, verifyReq); err != nil {
					t.Fatalf("cancelled verification should record blocked evidence: %v", err)
				}
			} else {
				broken := newIsolatedTestService(t, Dependencies{
					Sessions: rt, SessionsDir: svc.sessionsDir,
					Proc: &failWorktreeRemoveRunner{base: proc.NewOSRunner()},
				})
				if _, err := broken.VerifyTributaryAcceptance(t.Context(), verifyReq); err == nil {
					t.Fatal("cleanup failure did not surface")
				}
			}
			inspectReq := InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID}
			blocked, err := svc.InspectAcceptance(inspectReq)
			if err != nil || blocked.GateEligible || blocked.AllRequiredPassed || blocked.Counts.Blocked != 1 {
				t.Fatalf("expected blocked acceptance: %+v %v", blocked, err)
			}
			manualReq := ConfirmManualCriterionRequest{
				SessionID: sessionID, TributaryID: tribID,
				CriterionID: "ac-manual", CandidateSHA: trib.LatestCommitSHA, SpecVersion: 1,
			}
			_, err = svc.ConfirmManualCriterion(manualReq)
			if err == nil {
				t.Error("manual confirmation converted blocked acceptance into a pass")
			} else {
				requireAppErrorCode(t, err, "stale_gate")
			}
			stillBlocked, err := svc.InspectAcceptance(inspectReq)
			if err != nil || stillBlocked.GateEligible || stillBlocked.AllRequiredPassed || stillBlocked.Counts.Blocked != 1 {
				t.Errorf("blocked evidence changed after rejected confirmation: %+v %v", stillBlocked, err)
			}
			if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err == nil {
				t.Error("absorb succeeded without successful independent verification")
			}
			fresh, err := loadTributaryRecord(tribDir)
			if err != nil || fresh.Absorbed {
				t.Errorf("blocked acceptance changed durable absorb state: %+v %v", fresh, err)
			}

			// 先完成重新核验，再由人确认，正常路径仍可汇入。
			if scenario == "cleanup-failed" {
				entries, err := os.ReadDir(filepath.Join(acceptanceRoot(tribDir), "wt"))
				if err != nil || len(entries) != 1 {
					t.Fatalf("expected one retained checkout: %v %v", entries, err)
				}
				runGitOutput(t, repo, "worktree", "remove", "--force", filepath.Join(acceptanceRoot(tribDir), "wt", entries[0].Name()))
			}
			pending, err := svc.VerifyTributaryAcceptance(t.Context(), verifyReq)
			if err != nil || pending.GateEligible || pending.Counts.PendingManual != 1 {
				t.Fatalf("retry should await manual confirmation: %+v %v", pending, err)
			}
			passed, err := svc.ConfirmManualCriterion(manualReq)
			if err != nil || !passed.GateEligible || !passed.AllRequiredPassed {
				t.Fatalf("valid manual confirmation should pass: %+v %v", passed, err)
			}
			if _, err := svc.AbsorbTributaryToMain(sessionID, tribID); err != nil {
				t.Fatalf("valid candidate should absorb: %v", err)
			}
		})
	}
}
