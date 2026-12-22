package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func acceptanceCommandCriterion(id string, argv ...string) workflow.CriterionSpec {
	return workflow.CriterionSpec{
		ID:       id,
		Title:    "Command " + id,
		Required: true,
		Kind:     workflow.CriterionKindCommand,
		Command:  argv,
	}
}

func acceptanceArtifactCriterion(id, path string) workflow.CriterionSpec {
	return workflow.CriterionSpec{
		ID:           id,
		Title:        "Artifact " + id,
		Required:     true,
		Kind:         workflow.CriterionKindArtifact,
		ArtifactPath: path,
	}
}

func acceptanceManualCriterion(id string) workflow.CriterionSpec {
	return workflow.CriterionSpec{
		ID:       id,
		Title:    "Manual " + id,
		Required: true,
		Kind:     workflow.CriterionKindManual,
	}
}

func newAcceptanceService(t *testing.T, rt executor.SessionRuntime, eval *verifier.SuiteEvaluator) *Service {
	t.Helper()
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	return NewServiceWithDeps(Dependencies{
		Sessions:            rt,
		SessionsDir:         filepath.Join(base, "sessions"),
		AcceptanceEvaluator: eval,
	})
}

func createAcceptanceSession(t *testing.T, svc *Service, repo string) string {
	t.Helper()
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	return created.Session.ID
}

func requireAppErrorCode(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected AppError code %q, got nil", want)
	}
	var ae *AppError
	if !errors.As(err, &ae) {
		t.Fatalf("expected *AppError, got %T: %v", err, err)
	}
	if ae.Code != want {
		t.Fatalf("expected code %q, got %q (%v)", want, ae.Code, err)
	}
}

func findAcceptanceItem(t *testing.T, table *workflow.AcceptanceEvidenceTable, id string) workflow.CriterionEvidence {
	t.Helper()
	if table == nil {
		t.Fatal("nil acceptance table")
	}
	for _, item := range table.Items {
		if item.CriterionID == id {
			return item
		}
	}
	t.Fatalf("criterion %q missing from acceptance table", id)
	return workflow.CriterionEvidence{}
}

func runGitOutput(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestAcceptanceEvidenceNotCarriedAcrossCandidateSHA(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		content := "first\n"
		if strings.Contains(req.Prompt, "second-turn") {
			content = "second\n"
		}
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte(content), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	sessionID := createAcceptanceSession(t, svc, repo)
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      sessionID,
		Title:          "acc-candidate",
		Brief:          "first-turn",
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
	tribID := started.View.Tributary.ID
	candA := started.View.Tributary.LatestCommitSHA
	if candA == "" {
		t.Fatal("expected candidate commit A")
	}
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID:   sessionID,
		TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			acceptanceCommandCriterion("ac-head", "git", "rev-parse", "HEAD"),
			acceptanceArtifactCriterion("ac-out", "out.txt"),
		},
	}); err != nil {
		t.Fatalf("ConfirmAcceptanceSpec failed: %v", err)
	}
	viewA, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil {
		t.Fatalf("VerifyTributaryAcceptance A failed: %v", err)
	}
	if !viewA.HasEvidence || !viewA.AllRequiredPassed || !viewA.GateEligible {
		t.Fatalf("expected candidate A accepted, got %+v", viewA)
	}
	logView, err := svc.ReadAcceptanceCriterionLog(ReadAcceptanceCriterionLogRequest{
		SessionID:    sessionID,
		TributaryID:  tribID,
		CriterionID:  "ac-head",
		SpecVersion:  1,
		CandidateSHA: candA,
	})
	if err != nil {
		t.Fatalf("ReadAcceptanceCriterionLog failed: %v", err)
	}
	if logView.Status != workflow.CriterionStatusPassed || len(logView.Argv) == 0 || logView.Argv[0] != "git" || !strings.Contains(logView.Stdout, candA) {
		t.Fatalf("unexpected log view: %+v", logView)
	}

	second, err := svc.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{
		SessionID:      sessionID,
		TributaryID:    tribID,
		Message:        "second-turn",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("SendTributaryMessage failed: %v", err)
	}
	candB := second.View.Tributary.LatestCommitSHA
	if candB == "" || candB == candA {
		t.Fatalf("expected new candidate B, got A=%s B=%s", candA, candB)
	}
	viewB, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil {
		t.Fatalf("InspectAcceptance B failed: %v", err)
	}
	if viewB.CandidateSHA != candB {
		t.Fatalf("expected view candidate B %s, got %s", candB, viewB.CandidateSHA)
	}
	if viewB.HasEvidence || viewB.AllRequiredPassed || viewB.GateEligible {
		t.Fatalf("old evidence must not carry over to candidate B: %+v", viewB)
	}
	if !strings.Contains(viewB.Summary, "未验证") {
		t.Fatalf("expected unverified summary for B, got %q", viewB.Summary)
	}
	tribDir, err := svc.tributaryDirPath(sessionID, tribID)
	if err != nil {
		t.Fatal(err)
	}
	oldTable, err := evidence.LoadAcceptanceTable(acceptanceRoot(tribDir), viewB.SpecSHA256, candA)
	if err != nil || !oldTable.AllRequiredPassed {
		t.Fatalf("old evidence for A should remain readable: table=%+v err=%v", oldTable, err)
	}
}

func TestAcceptanceSpecBumpKeepsHistoryButCurrentNotPassed(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	sessionID := createAcceptanceSession(t, svc, repo)
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      sessionID,
		Title:          "acc-bump",
		Brief:          "bump-turn",
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
	tribID := started.View.Tributary.ID
	criteria := []workflow.CriterionSpec{
		acceptanceCommandCriterion("ac-head", "git", "rev-parse", "HEAD"),
		acceptanceArtifactCriterion("ac-out", "out.txt"),
	}
	v1, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{SessionID: sessionID, TributaryID: tribID, Criteria: criteria})
	if err != nil || v1.SpecVersion != 1 {
		t.Fatalf("confirm v1 failed: view=%+v err=%v", v1, err)
	}
	if _, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID}); err != nil {
		t.Fatalf("verify v1 failed: %v", err)
	}
	v2, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{SessionID: sessionID, TributaryID: tribID, Criteria: criteria})
	if err != nil || v2.SpecVersion != 2 || v2.SpecSHA256 == v1.SpecSHA256 {
		t.Fatalf("confirm v2 failed: v1=%+v v2=%+v err=%v", v1, v2, err)
	}
	current, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil {
		t.Fatalf("inspect current failed: %v", err)
	}
	if current.SpecVersion != 2 || current.HasEvidence || current.AllRequiredPassed || current.GateEligible {
		t.Fatalf("current v2 must not be passed before verification: %+v", current)
	}
	if len(current.History) != 2 {
		t.Fatalf("expected two history entries, got %+v", current.History)
	}
	if current.History[0].SpecVersion != 1 || !current.History[0].HasTable || !current.History[0].AllRequiredPassed {
		t.Fatalf("expected v1 history table passed: %+v", current.History[0])
	}
	if current.History[1].SpecVersion != 2 || current.History[1].HasTable || current.History[1].AllRequiredPassed {
		t.Fatalf("expected v2 history not verified: %+v", current.History[1])
	}
	historyV1, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: tribID, SpecVersion: 1})
	if err != nil {
		t.Fatalf("inspect v1 history failed: %v", err)
	}
	if historyV1.IsCurrent || !historyV1.HasEvidence || !historyV1.AllRequiredPassed || historyV1.GateEligible {
		t.Fatalf("unexpected v1 history view: %+v", historyV1)
	}
	if historyV1.Table == nil || historyV1.Table.SpecVersion != 1 {
		t.Fatalf("expected v1 table in history view: %+v", historyV1.Table)
	}
	tribDir, err := svc.tributaryDirPath(sessionID, tribID)
	if err != nil {
		t.Fatal(err)
	}
	loadedV1, err := evidence.LoadAcceptanceSpec(acceptanceRoot(tribDir), 1)
	if err != nil || loadedV1.SpecSHA256 != v1.SpecSHA256 {
		t.Fatalf("v1 spec must remain readable: loaded=%+v err=%v", loadedV1, err)
	}
}

func TestAcceptanceManualConfirmRejectsStaleCandidateAndSpecVersion(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	sessionID := createAcceptanceSession(t, svc, repo)
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      sessionID,
		Title:          "acc-manual",
		Brief:          "manual-turn",
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
	tribID := started.View.Tributary.ID
	cand := started.View.Tributary.LatestCommitSHA
	criteria := []workflow.CriterionSpec{
		acceptanceCommandCriterion("ac-head", "git", "rev-parse", "HEAD"),
		acceptanceManualCriterion("ac-manual"),
	}
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{SessionID: sessionID, TributaryID: tribID, Criteria: criteria}); err != nil {
		t.Fatalf("confirm v1 failed: %v", err)
	}
	view, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil {
		t.Fatalf("verify v1 failed: %v", err)
	}
	if view.AllRequiredPassed || findAcceptanceItem(t, view.Table, "ac-manual").Status != workflow.CriterionStatusPendingManual {
		t.Fatalf("manual criterion should be pending_manual: %+v", view)
	}

	oldSHA := strings.Repeat("a", 40)
	if oldSHA == cand {
		oldSHA = strings.Repeat("b", 40)
	}
	_, err = svc.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID: sessionID, TributaryID: tribID, CriterionID: "ac-manual", CandidateSHA: oldSHA, SpecVersion: 1,
	})
	requireAppErrorCode(t, err, "stale_candidate")

	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{SessionID: sessionID, TributaryID: tribID, Criteria: criteria}); err != nil {
		t.Fatalf("confirm v2 failed: %v", err)
	}
	_, err = svc.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID: sessionID, TributaryID: tribID, CriterionID: "ac-manual", CandidateSHA: cand, SpecVersion: 1,
	})
	requireAppErrorCode(t, err, "stale_gate")
	_, err = svc.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID: sessionID, TributaryID: tribID, CriterionID: "ac-manual", CandidateSHA: cand, SpecVersion: 2,
	})
	requireAppErrorCode(t, err, "stale_gate")

	view2, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
	if err != nil {
		t.Fatalf("verify v2 failed: %v", err)
	}
	if view2.AllRequiredPassed {
		t.Fatalf("manual pending must block v2: %+v", view2)
	}
	confirmed, err := svc.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID:    sessionID,
		TributaryID:  tribID,
		CriterionID:  "ac-manual",
		CandidateSHA: cand,
		SpecVersion:  2,
		Note:         "checked UI",
	})
	if err != nil {
		t.Fatalf("ConfirmManualCriterion failed: %v", err)
	}
	if !confirmed.AllRequiredPassed || !confirmed.GateEligible {
		t.Fatalf("expected gate eligible after manual confirm: %+v", confirmed)
	}
	manualItem := findAcceptanceItem(t, confirmed.Table, "ac-manual")
	if manualItem.Status != workflow.CriterionStatusPassed || manualItem.Summary != "checked UI" {
		t.Fatalf("unexpected confirmed item: %+v", manualItem)
	}
	tribView, err := svc.InspectTributary(sessionID, tribID)
	if err != nil {
		t.Fatalf("InspectTributary failed: %v", err)
	}
	if tribView.Tributary.Acceptance == nil || !tribView.Tributary.Acceptance.AllRequiredPassed {
		t.Fatalf("tributary summary acceptance not updated: %+v", tribView.Tributary.Acceptance)
	}
	mainView, err := svc.InspectSession(sessionID)
	if err != nil {
		t.Fatalf("InspectSession failed: %v", err)
	}
	foundConfluence := false
	for _, msg := range mainView.Messages {
		if msg.Confluence != nil && msg.Confluence.TributaryID == tribID {
			foundConfluence = true
			if msg.Confluence.Acceptance == nil || !msg.Confluence.Acceptance.AllRequiredPassed {
				t.Fatalf("confluence card acceptance not synced: %+v", msg.Confluence)
			}
		}
	}
	if !foundConfluence {
		t.Fatal("expected confluence message in main session")
	}
}

func TestHistoricalTributaryWithoutAcceptanceNeverShowsPassed(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	sessionID := createAcceptanceSession(t, svc, repo)
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:     sessionID,
		Title:         "fast-legacy",
		Brief:         "fast-path",
		WorkerProfile: "codex-cli",
		VerifyCommand: []string{"git", "--version"},
	})
	if err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
	trib := started.View.Tributary
	if !trib.VerifyRan || !trib.VerifyPassed {
		t.Fatalf("expected fast-path verify passed: %+v", trib)
	}
	if trib.Acceptance == nil || trib.Acceptance.HasSpec || trib.Acceptance.AllRequiredPassed || trib.Acceptance.GateEligible {
		t.Fatalf("fast-path tributary without spec must not show acceptance passed: %+v", trib.Acceptance)
	}
	if !strings.Contains(trib.Acceptance.Label, "无验收规约") || !strings.Contains(trib.Acceptance.Label, "未验证") {
		t.Fatalf("unexpected acceptance label: %q", trib.Acceptance.Label)
	}
	if started.ConfluenceMsg == nil || started.ConfluenceMsg.Confluence == nil || started.ConfluenceMsg.Confluence.Acceptance == nil {
		t.Fatal("missing confluence acceptance summary")
	}
	if started.ConfluenceMsg.Confluence.Acceptance.AllRequiredPassed || started.ConfluenceMsg.Confluence.Acceptance.HasSpec {
		t.Fatalf("confluence card must not show acceptance passed: %+v", started.ConfluenceMsg.Confluence.Acceptance)
	}
	inspect, err := svc.InspectAcceptance(InspectAcceptanceRequest{SessionID: sessionID, TributaryID: trib.ID})
	if err != nil {
		t.Fatalf("InspectAcceptance failed: %v", err)
	}
	if inspect.HasSpec || inspect.HasEvidence || inspect.AllRequiredPassed || inspect.GateEligible || !strings.Contains(inspect.Summary, "无验收规约") {
		t.Fatalf("unexpected acceptance view without spec: %+v", inspect)
	}

	tribDir, err := svc.tributaryDirPath(sessionID, trib.ID)
	if err != nil {
		t.Fatal(err)
	}
	recPath := filepath.Join(tribDir, tributaryFileName)
	raw, err := os.ReadFile(recPath)
	if err != nil {
		t.Fatal(err)
	}
	var recMap map[string]any
	if err := json.Unmarshal(raw, &recMap); err != nil {
		t.Fatal(err)
	}
	delete(recMap, "acceptance")
	rewritten, err := json.MarshalIndent(recMap, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recPath, rewritten, 0o600); err != nil {
		t.Fatal(err)
	}
	legacy, err := svc.InspectTributary(sessionID, trib.ID)
	if err != nil {
		t.Fatalf("InspectTributary legacy failed: %v", err)
	}
	if legacy.Tributary.Acceptance == nil || legacy.Tributary.Acceptance.HasSpec || legacy.Tributary.Acceptance.AllRequiredPassed {
		t.Fatalf("legacy record must never show acceptance passed: %+v", legacy.Tributary.Acceptance)
	}
	absorbed, err := svc.AbsorbTributaryToMain(sessionID, trib.ID)
	if err != nil || !absorbed.View.Tributary.Absorbed {
		t.Fatalf("fast-path absorb failed: result=%+v err=%v", absorbed, err)
	}
}

type blockingCriterionChecker struct {
	started chan struct{}
}

func (b *blockingCriterionChecker) Kind() workflow.CriterionKind {
	return workflow.CriterionKindCommand
}

func (b *blockingCriterionChecker) Check(ctx context.Context, criterion workflow.CriterionSpec, _ verifier.CriterionContext) (workflow.CriterionEvidence, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return workflow.CriterionEvidence{
		CriterionID: criterion.ID,
		Kind:        criterion.Kind,
		Status:      workflow.CriterionStatusBlocked,
		Summary:     "cancelled",
	}, nil
}

func TestCancelledAcceptanceVerifyCleansCheckoutAndRecordsBlocked(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	startedCh := make(chan struct{}, 1)
	registry := verifier.NewCheckerRegistry()
	if err := registry.Register(&blockingCriterionChecker{started: startedCh}); err != nil {
		t.Fatal(err)
	}
	eval := verifier.NewSuiteEvaluatorWithRegistry(registry, nil)
	svc := newAcceptanceService(t, rt, eval)
	sessionID := createAcceptanceSession(t, svc, repo)
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      sessionID,
		Title:          "acc-cancel",
		Brief:          "cancel-turn",
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
	tribID := started.View.Tributary.ID
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID:   sessionID,
		TributaryID: tribID,
		Criteria:    []workflow.CriterionSpec{acceptanceCommandCriterion("ac-block", "fake-block", "wait")},
	}); err != nil {
		t.Fatalf("ConfirmAcceptanceSpec failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	type verifyResult struct {
		view AcceptanceView
		err  error
	}
	done := make(chan verifyResult, 1)
	go func() {
		view, verifyErr := svc.VerifyTributaryAcceptance(ctx, VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: tribID})
		done <- verifyResult{view: view, err: verifyErr}
	}()
	select {
	case <-startedCh:
	case <-time.After(30 * time.Second):
		cancel()
		t.Fatal("acceptance checker did not start")
	}
	cancel()
	var res verifyResult
	select {
	case res = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("cancelled verify did not return")
	}
	if res.err != nil {
		t.Fatalf("cancelled verify returned error: %v", res.err)
	}
	if res.view.Table == nil || len(res.view.Table.Items) != 1 {
		t.Fatalf("expected recorded blocked table: %+v", res.view)
	}
	item := res.view.Table.Items[0]
	if item.Status != workflow.CriterionStatusBlocked || !strings.Contains(item.Summary, "cancelled") {
		t.Fatalf("expected blocked cancelled item, got %+v", item)
	}
	if res.view.AllRequiredPassed || res.view.GateEligible || res.view.Counts.Blocked != 1 {
		t.Fatalf("unexpected cancelled view: %+v", res.view)
	}

	tribDir, err := svc.tributaryDirPath(sessionID, tribID)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(acceptanceRoot(tribDir), "wt"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("detached checkout not cleaned after cancel: %v", entries)
	}
	worktreeList := runGitOutput(t, repo, "worktree", "list", "--porcelain")
	if strings.Contains(worktreeList, "acceptance") || strings.Contains(worktreeList, "spec1-") {
		t.Fatalf("detached worktree still registered:\n%s", worktreeList)
	}
	tribView, err := svc.InspectTributary(sessionID, tribID)
	if err != nil {
		t.Fatal(err)
	}
	if tribView.Tributary.Status != "cancelled" || tribView.Tributary.Acceptance == nil || tribView.Tributary.Acceptance.AllRequiredPassed {
		t.Fatalf("unexpected tributary state after cancelled verify: %+v", tribView.Tributary)
	}
}

func TestFastPathTributaryWithoutSpecPreservesRiverFlow(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	sessionID := createAcceptanceSession(t, svc, repo)
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:     sessionID,
		Title:         "fast-flow",
		Brief:         "fast-turn",
		WorkerProfile: "codex-cli",
		VerifyCommand: []string{"git", "--version"},
	})
	if err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
	trib := started.View.Tributary
	if trib.LatestCommitSHA == "" || !trib.VerifyRan || !trib.VerifyPassed || trib.ConfluenceTier != TierL0 {
		t.Fatalf("fast-path behavior changed: %+v", trib)
	}
	if started.ConfluenceMsg == nil || started.ConfluenceMsg.Confluence == nil || !started.ConfluenceMsg.Confluence.VerifyPassed {
		t.Fatalf("expected confluence verify passed: %+v", started.ConfluenceMsg)
	}
	tribDir, err := svc.tributaryDirPath(sessionID, trib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(acceptanceRoot(tribDir), "specs")); !os.IsNotExist(err) {
		t.Fatalf("fast-path must not create acceptance specs: %v", err)
	}
	_, err = svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sessionID, TributaryID: trib.ID})
	requireAppErrorCode(t, err, "input")
}

func TestAcceptanceAutoVerifyDelegatesWhenSpecConfirmed(t *testing.T) {
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		content := "first\n"
		if strings.Contains(req.Prompt, "second-turn") {
			content = "second\n"
		}
		if err := os.WriteFile(filepath.Join(req.WorkDir, "out.txt"), []byte(content), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	sessionID := createAcceptanceSession(t, svc, repo)
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:      sessionID,
		Title:          "acc-auto",
		Brief:          "first-turn",
		WorkerProfile:  "codex-cli",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
	tribID := started.View.Tributary.ID
	candA := started.View.Tributary.LatestCommitSHA
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID:   sessionID,
		TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			acceptanceCommandCriterion("ac-head", "git", "rev-parse", "HEAD"),
			acceptanceArtifactCriterion("ac-out", "out.txt"),
		},
	}); err != nil {
		t.Fatalf("ConfirmAcceptanceSpec failed: %v", err)
	}
	sent, err := svc.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{
		SessionID:   sessionID,
		TributaryID: tribID,
		Message:     "second-turn",
	})
	if err != nil {
		t.Fatalf("SendTributaryMessage failed: %v", err)
	}
	trib := sent.View.Tributary
	if trib.LatestCommitSHA == "" || trib.LatestCommitSHA == candA {
		t.Fatalf("expected new candidate commit, got %q", trib.LatestCommitSHA)
	}
	if !trib.VerifyRan || !trib.VerifyPassed || trib.Acceptance == nil || !trib.Acceptance.AllRequiredPassed {
		t.Fatalf("auto verify should delegate to acceptance suite: %+v", trib)
	}
	if trib.ConfluenceTier != TierL0 {
		t.Fatalf("expected L0 tier after accepted auto verify, got %q (%s)", trib.ConfluenceTier, trib.TierReason)
	}
}
