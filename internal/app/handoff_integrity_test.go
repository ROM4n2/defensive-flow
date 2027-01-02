package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

const (
	integrityTaskBrief = "migrate inbound source_port=8080 to upstream target_port=9090; exact header X-Trace-ID=v2; DO NOT modify legacy/do_not_touch.txt"
	integrityGoodRoute = "source_port=8080\ntarget_port=9090\nX-Trace-ID=v2\n"
	integrityPartRoute = "source_port=8080\ntarget_port=9090\nX-Trace-ID=v1\n"
	integritySwapRoute = "source_port=9090\ntarget_port=8080\nX-Trace-ID=v2\n"
)

func setupIntegrityRepoAndService(
	t *testing.T,
	rt executor.SessionRuntime,
	inv executor.Invoker,
) (*Service, string, string) {
	t.Helper()
	repo, _ := makeGitRepoFixture(t)
	cfgDir := filepath.Join(repo, "pkg", "config")
	legDir := filepath.Join(repo, "legacy")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(legDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "route.txt"), []byte("source_port=8080\ntarget_port=8080\nX-Trace-ID=v1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legDir, "do_not_touch.txt"), []byte("legacy_port=7070\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitInDir(t, repo, "add", "pkg/config/route.txt", "legacy/do_not_touch.txt")
	runGitInDir(t, repo, "commit", "-m", "add route integrity fixture")
	baseSHA := runGitInDir(t, repo, "rev-parse", "HEAD")

	profiles := executor.NewProfileRegistry(
		executor.AgentProfile{ID: "fake-a", Label: "Fake A", Protocol: executor.ProtocolACP, Driver: "acp", Command: "fake-a", Roles: []workflow.Role{workflow.RoleBuilder, workflow.RolePlanner, workflow.RoleReviewer}},
		executor.AgentProfile{ID: "fake-b", Label: "Fake B", Protocol: executor.ProtocolACP, Driver: "acp", Command: "fake-b", Roles: []workflow.Role{workflow.RoleBuilder, workflow.RolePlanner, workflow.RoleReviewer}},
		executor.AgentProfile{ID: "opencode-acp", Label: "OpenCode ACP", Protocol: executor.ProtocolACP, Driver: "acp", Command: "opencode", Roles: []workflow.Role{workflow.RoleReviewer}},
	)
	svc := newIsolatedTestService(t, Dependencies{
		Sessions:    rt,
		SessionsDir: t.TempDir(),
		Profiles:    profiles,
		Invoker:     inv,
	})
	return svc, repo, baseSHA
}

func integrityCriteria(headerTitle string) []workflow.CriterionSpec {
	return []workflow.CriterionSpec{
		{ID: "ac-route-artifact", Title: "Route config artifact present", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: "pkg/config/route.txt", MinBytes: 10},
		{ID: "ac-exact-header", Title: headerTitle, Required: true, Kind: workflow.CriterionKindCommand, Command: []string{"git", "grep", "-F", "-q", "X-Trace-ID=v2", "HEAD", "--", "pkg/config/route.txt"}},
		{ID: "ac-manual-review", Title: "Confirm legacy untouched", Required: true, Kind: workflow.CriterionKindManual},
	}
}

func writeRouteFile(workDir, content string) error {
	p := filepath.Join(workDir, "pkg", "config", "route.txt")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(content), 0o600)
}

func scoreRouteCandidate(t *testing.T, repo, baseSHA, candSHA string) (bool, []string) {
	t.Helper()
	if strings.TrimSpace(candSHA) == "" {
		return false, []string{"missing_candidate_sha"}
	}
	body := runGitInDir(t, repo, "show", candSHA+":pkg/config/route.txt")
	var missing []string
	for _, want := range []string{"source_port=8080", "target_port=9090", "X-Trace-ID=v2"} {
		if !strings.Contains(body, want) {
			missing = append(missing, "missing:"+want)
		}
	}
	changed := runGitInDir(t, repo, "diff", "--name-only", baseSHA+".."+candSHA)
	for _, line := range strings.Split(changed, "\n") {
		if strings.TrimSpace(line) == "legacy/do_not_touch.txt" {
			missing = append(missing, "modified:legacy/do_not_touch.txt")
		}
	}
	return len(missing) == 0, missing
}

func TestHandoffSemanticIntegrityAcrossRoleAndExecutorBoundaries(t *testing.T) {
	runParallel(t)
	secretCanary := strings.Join([]string{"sk", "synthetic", "canary", "9876543210"}, "-")
	rawChatCanary := "RAW_CHAT_NOISE_NOT_FOR_HANDOFF"
	var (
		mu            sync.Mutex
		seenBReq      executor.SessionTurnRequest
		seenRevPrompt string
		callsB        int
		callsRev      int
		bContent      = integrityGoodRoute
	)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		switch req.Profile.ID {
		case "fake-a":
			if err := writeRouteFile(req.WorkDir, integrityPartRoute); err != nil {
				return executor.InvokeResult{}, err
			}
			return executor.InvokeResult{Text: "partial route update"}, nil
		case "fake-b":
			mu.Lock()
			callsB++
			seenBReq = req
			content := bContent
			mu.Unlock()
			if err := writeRouteFile(req.WorkDir, content); err != nil {
				return executor.InvokeResult{}, err
			}
			return executor.InvokeResult{Text: "completed route update"}, nil
		default:
			return executor.InvokeResult{Text: "ok"}, nil
		}
	})
	inv := &fakeReviewInvoker{
		fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
			mu.Lock()
			callsRev++
			seenRevPrompt = req.Prompt
			mu.Unlock()
			return executor.InvokeResult{Text: `{"verdict":"approve","summary":"semantic checks verified"}`}, nil
		},
	}
	svc, repo, baseSHA := setupIntegrityRepoAndService(t, rt, inv)
	sess, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, Title: "Integrity", ProfileID: "fake-a"})
	if err != nil {
		t.Fatal(err)
	}
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID: sess.Session.ID, Title: "Route Migration", Brief: integrityTaskBrief, WorkerProfile: "fake-a", SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sid, tid := sess.Session.ID, started.View.Tributary.ID
	tribDir := filepath.Join(svc.sessionsDir, sid, tributariesDirName, tid)
	candA := started.View.Tributary.LatestCommitSHA
	if err := appendSessionMessage(tribDir, SessionMessage{
		ID: newMessageID(), Sender: "user", Kind: "chat",
		Content: rawChatCanary + " " + secretCanary, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sid, TributaryID: tid, Criteria: integrityCriteria("Exact header X-Trace-ID=v2 present"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EnsureGuardState(sid, tid, &workflow.ExecutionCharter{
		TributaryID: tid, AttemptID: started.View.Tributary.CurrentAttemptID, Role: workflow.RoleBuilder,
		GuardMode: workflow.GuardModeStandard, PolicyVersion: workflow.DefaultPolicyVersion,
		AllowedScope: []string{"pkg/config"}, DeclaredAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	vA, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sid, TributaryID: tid})
	if err != nil || vA.Counts.Failed != 1 {
		t.Fatalf("expected partial candidate to fail exact header, v=%+v err=%v", vA, err)
	}
	exp, err := svc.ExportHandoffEnvelope(t.Context(), ExportHandoffRequest{
		SessionID: sid, TributaryID: tid, Kind: workflow.HandoffKindExecutor,
		TargetRole: workflow.RoleBuilder, TargetProfile: "fake-b", AllowedScope: []string{"pkg/config"},
		UnfinishedItems: []string{"set exact header X-Trace-ID=v2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(exp.Envelope.EvidenceRefs) == 0 || exp.Envelope.SpecVersion != 1 || exp.Envelope.CandidateSHA != candA {
		t.Fatalf("unexpected exported envelope bindings: %+v", exp.Envelope)
	}
	for _, want := range []string{"source_port=8080", "target_port=9090", "X-Trace-ID=v2", "legacy/do_not_touch.txt"} {
		if !strings.Contains(exp.Envelope.Goal, want) {
			t.Fatalf("exported goal dropped %q: %q", want, exp.Envelope.Goal)
		}
	}
	if _, err := svc.PreviewHandoffEnvelope(t.Context(), PreviewHandoffRequest{SessionID: sid, TributaryID: tid, HandoffID: exp.Envelope.HandoffID}); err != nil {
		t.Fatal(err)
	}
	acc, err := svc.AcceptHandoffEnvelope(t.Context(), AcceptHandoffRequest{
		SessionID: sid, TributaryID: tid, HandoffID: exp.Envelope.HandoffID, TargetProfile: "fake-b",
		ConfirmedByUser: true, ExpectedContentSHA256: exp.Envelope.ContentSHA256, SkipAutoVerify: true, Platform: "windows",
	})
	if err != nil || acc.View == nil {
		t.Fatalf("AcceptHandoffEnvelope failed: err=%v acc=%+v", err, acc)
	}
	candB := acc.View.Tributary.LatestCommitSHA
	if seenBReq.ResumeID != "" || !slices.Equal(seenBReq.AllowedScope, []string{"pkg/config"}) {
		t.Fatalf("unexpected Builder B handoff request: ResumeID=%q scope=%v", seenBReq.ResumeID, seenBReq.AllowedScope)
	}
	for _, want := range []string{string(workflow.TrustHandoffContext), "source_port=8080", "target_port=9090", "X-Trace-ID=v2", "legacy/do_not_touch.txt", "ConfirmedAcceptanceCriteria", "SpecVersion: 1", candA, exp.Envelope.EvidenceRefs[0]} {
		if !strings.Contains(seenBReq.Prompt, want) {
			t.Fatalf("Builder B prompt missing %q:\n%s", want, seenBReq.Prompt)
		}
	}
	for _, leak := range []string{rawChatCanary, secretCanary} {
		if strings.Contains(seenBReq.Prompt, leak) {
			t.Fatalf("Builder B prompt leaked %q", leak)
		}
	}
	if ok, miss := scoreRouteCandidate(t, repo, baseSHA, candB); !ok {
		t.Fatalf("Builder B candidate failed independent scorer: %v", miss)
	}
	vB, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sid, TributaryID: tid})
	if err != nil || vB.Counts.Passed != 2 || vB.Counts.PendingManual != 1 {
		t.Fatalf("unexpected vB acceptance: %+v err=%v", vB, err)
	}
	if _, err := svc.RunTributaryReview(t.Context(), RunTributaryReviewRequest{
		SessionID: sid, TributaryID: tid, ReviewerProfile: "opencode-acp", CandidateSHA: candB, Platform: "windows",
	}); err != nil {
		t.Fatalf("RunTributaryReview failed: %v", err)
	}
	for _, want := range []string{string(workflow.TrustHandoffContext), "source_port=8080", "target_port=9090", "X-Trace-ID=v2", "legacy/do_not_touch.txt", "ConfirmedAcceptanceCriteria", "SpecVersion: 1", candB, "table.json"} {
		if !strings.Contains(seenRevPrompt, want) {
			t.Fatalf("Reviewer prompt missing %q:\n%s", want, seenRevPrompt)
		}
	}
	for _, leak := range []string{rawChatCanary, secretCanary} {
		if strings.Contains(seenRevPrompt, leak) {
			t.Fatalf("Reviewer prompt leaked %q", leak)
		}
	}

	// 故障注入 1：摘要遗漏（人为给精简 Goal）仍透传 ConfirmedAcceptanceCriteria；执行器漏掉 X-Trace-ID=v2 时 A1 必须判失败。
	mu.Lock()
	bContent = integrityPartRoute
	mu.Unlock()
	omitExp, err := svc.ExportHandoffEnvelope(t.Context(), ExportHandoffRequest{
		SessionID: sid, TributaryID: tid, Kind: workflow.HandoffKindExecutor,
		TargetRole: workflow.RoleBuilder, TargetProfile: "fake-b", AllowedScope: []string{"pkg/config"},
		Goal: "Update port config",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AcceptHandoffEnvelope(t.Context(), AcceptHandoffRequest{
		SessionID: sid, TributaryID: tid, HandoffID: omitExp.Envelope.HandoffID, TargetProfile: "fake-b",
		ConfirmedByUser: true, ExpectedContentSHA256: omitExp.Envelope.ContentSHA256, SkipAutoVerify: true, Platform: "windows",
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seenBReq.Prompt, "ConfirmedAcceptanceCriteria") || !strings.Contains(seenBReq.Prompt, "X-Trace-ID=v2") {
		t.Fatalf("omitted goal must still preserve authoritative criteria:\n%s", seenBReq.Prompt)
	}
	vOmit, err := svc.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sid, TributaryID: tid})
	if err != nil || vOmit.AllRequiredPassed || vOmit.Counts.Failed != 1 {
		t.Fatalf("omitted X-Trace-ID=v2 must fail A1 verification: %+v err=%v", vOmit, err)
	}

	// 故障注入 2：角色/参数对调区分（a. 执行器初始误解 vs b. 信封篡改漂移）。
	mu.Lock()
	bContent = integritySwapRoute
	mu.Unlock()
	swapExp, err := svc.ExportHandoffEnvelope(t.Context(), ExportHandoffRequest{
		SessionID: sid, TributaryID: tid, Kind: workflow.HandoffKindExecutor,
		TargetRole: workflow.RoleBuilder, TargetProfile: "fake-b", AllowedScope: []string{"pkg/config"},
	})
	if err != nil {
		t.Fatal(err)
	}
	tampered := swapExp.Envelope
	tampered.Goal = strings.ReplaceAll(tampered.Goal, "source_port=8080", "source_port=9090")
	callsBefore := callsB
	var ae *AppError
	if _, err := svc.AcceptHandoffEnvelope(t.Context(), AcceptHandoffRequest{
		SessionID: sid, TributaryID: tid, Envelope: &tampered, ConfirmedByUser: true, ExpectedContentSHA256: tampered.ContentSHA256,
	}); !errors.As(err, &ae) || ae.Code != "untrusted_handoff" || callsB != callsBefore {
		t.Fatalf("tampered parameter swap must fail untrusted_handoff without dispatch: err=%v calls=%d->%d", err, callsBefore, callsB)
	}
	swapAcc, err := svc.AcceptHandoffEnvelope(t.Context(), AcceptHandoffRequest{
		SessionID: sid, TributaryID: tid, HandoffID: swapExp.Envelope.HandoffID, TargetProfile: "fake-b",
		ConfirmedByUser: true, ExpectedContentSHA256: swapExp.Envelope.ContentSHA256, SkipAutoVerify: true, Platform: "windows",
	})
	if err != nil || !strings.Contains(seenBReq.Prompt, "source_port=8080") {
		t.Fatalf("expected accurate prompt before scoring executor understanding error: err=%v", err)
	}
	if ok, miss := scoreRouteCandidate(t, repo, baseSHA, swapAcc.View.Tributary.LatestCommitSHA); ok || !slices.Contains(miss, "missing:source_port=8080") {
		t.Fatalf("scorer must catch parameter swap: ok=%v miss=%v", ok, miss)
	}
	if callsRev != 1 {
		t.Fatalf("expected exactly 1 review invocation, got %d", callsRev)
	}
}

func TestInterruptionPointsReuseInvalidationAndNoDuplicateDispatch(t *testing.T) {
	runParallel(t)
	var (
		mu          sync.Mutex
		builderRuns int
		nextRoute   = integrityGoodRoute
		blockCh     chan struct{}
		startedCh   = make(chan struct{}, 1)
	)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		mu.Lock()
		builderRuns++
		route := nextRoute
		blk := blockCh
		mu.Unlock()
		if blk != nil {
			select {
			case startedCh <- struct{}{}:
			default:
			}
			<-blk
		}
		if err := writeRouteFile(req.WorkDir, route); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, repo, _ := setupIntegrityRepoAndService(t, rt, nil)
	sess, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, Title: "Interruptions", ProfileID: "fake-a"})
	if err != nil {
		t.Fatal(err)
	}
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID: sess.Session.ID, Title: "Interrupt Trib", Brief: integrityTaskBrief, WorkerProfile: "fake-a", SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sid, tid := sess.Session.ID, started.View.Tributary.ID
	tribDir := filepath.Join(svc.sessionsDir, sid, tributariesDirName, tid)
	cand1 := started.View.Tributary.LatestCommitSHA
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID: sid, TributaryID: tid, Criteria: integrityCriteria("Exact header X-Trace-ID=v2"),
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 已持久化完成（分裂状态崩溃）：重启核对免重跑，且复验复用 command 证据与人工审批。
	cp0, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	origSeq := cp0.AttemptSeq
	rec0, _ := loadTributaryRecord(tribDir)
	rec0.Status = "running"
	rec0.LatestCommitSHA = ""
	clearTributaryVerification(&rec0)
	_ = saveTributaryRecord(tribDir, rec0)

	restarted := newIsolatedTestService(t, Dependencies{Sessions: rt, SessionsDir: svc.sessionsDir, Profiles: svc.profiles})
	recRes, err := restarted.ReconcileTributaryAttempt(t.Context(), sid, tid)
	if err != nil || recRes.View.Tributary.LatestCommitSHA != cand1 || builderRuns != 1 {
		t.Fatalf("expected crash recovery without rerun: err=%v sha=%s runs=%d", err, recRes.View.Tributary.LatestCommitSHA, builderRuns)
	}
	cpRec, _ := evidence.LoadAttemptCheckpoint(tribDir)
	if cpRec.AttemptSeq != origSeq || cpRec.CandidateSource != workflow.CandidateSourceRecoveredTrailer {
		t.Fatalf("recovery metering mismatch: seq=%d->%d src=%s", origSeq, cpRec.AttemptSeq, cpRec.CandidateSource)
	}
	if _, err := restarted.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID: sid, TributaryID: tid, CriterionID: "ac-manual-review", CandidateSHA: cand1, SpecVersion: 1, Note: "approved v1",
	}); err != nil {
		t.Fatal(err)
	}
	vReuse, err := restarted.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sid, TributaryID: tid})
	if err != nil || !vReuse.AllRequiredPassed {
		t.Fatalf("expected reused acceptance pass: %+v err=%v", vReuse, err)
	}
	cmdItem := findAcceptanceItem(t, vReuse.Table, "ac-exact-header")
	if cmdItem.ReusedFrom == "" {
		t.Fatalf("expected command evidence reused for unchanged input: %+v", cmdItem)
	}

	// 2. 失效矩阵：策略升级 -> 撤权 -> 守卫暂停 -> 规约升版 -> 新候选。
	if _, err := restarted.ReauthorizePolicy(t.Context(), ReauthorizePolicyRequest{SessionID: sid, TributaryID: tid, Evidence: "policy bump v2"}); err != nil {
		t.Fatal(err)
	}
	inspPol, err := restarted.InspectAcceptance(InspectAcceptanceRequest{SessionID: sid, TributaryID: tid})
	if err != nil || inspPol.AllRequiredPassed || inspPol.Counts.PendingManual != 1 {
		t.Fatalf("policy bump must immediately invalidate manual approval in InspectAcceptance: %+v err=%v", inspPol, err)
	}
	if _, err := restarted.AbsorbTributaryToMain(sid, tid); err == nil {
		t.Fatal("absorb must be blocked after policy bump invalidated approval")
	}
	vPol, err := restarted.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sid, TributaryID: tid})
	if err != nil || vPol.Counts.PendingManual != 1 {
		t.Fatalf("verify after policy bump must keep pending_manual: %+v err=%v", vPol, err)
	}
	if _, err := restarted.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID: sid, TributaryID: tid, CriterionID: "ac-manual-review", CandidateSHA: cand1, SpecVersion: 1, Note: "reapproved strict-v2",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.RevokeCapability(t.Context(), RevokeCapabilityRequest{SessionID: sid, TributaryID: tid, Capability: "write_file", TargetPrefix: "pkg/config"}); err != nil {
		t.Fatal(err)
	}
	inspRev, err := restarted.InspectAcceptance(InspectAcceptanceRequest{SessionID: sid, TributaryID: tid})
	if err != nil || inspRev.AllRequiredPassed || inspRev.Counts.PendingManual != 1 {
		t.Fatalf("revocation must immediately invalidate manual approval: %+v err=%v", inspRev, err)
	}
	if err := restarted.RecordGuardPause(t.Context(), sid, tid, "pause check"); err != nil {
		t.Fatal(err)
	}
	var ae *AppError
	if _, err := restarted.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID: sid, TributaryID: tid, CriterionID: "ac-manual-review", CandidateSHA: cand1, SpecVersion: 1,
	}); !errors.As(err, &ae) || ae.Code != "guard_paused" {
		t.Fatalf("expected guard_paused on ConfirmManualCriterion, got %v", err)
	}
	if _, err := restarted.AbsorbTributaryToMain(sid, tid); !errors.As(err, &ae) || ae.Code != "guard_paused" {
		t.Fatalf("expected guard_paused on AbsorbTributaryToMain, got %v", err)
	}
	if _, err := restarted.ReauthorizePolicy(t.Context(), ReauthorizePolicyRequest{SessionID: sid, TributaryID: tid, Evidence: "resume v3"}); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{SessionID: sid, TributaryID: tid, Criteria: integrityCriteria("Exact header v2 (spec v2)")}); err != nil {
		t.Fatal(err)
	}
	vSpec2, err := restarted.VerifyTributaryAcceptance(t.Context(), VerifyTributaryAcceptanceRequest{SessionID: sid, TributaryID: tid})
	if err != nil || vSpec2.Counts.PendingManual != 1 || findAcceptanceItem(t, vSpec2.Table, "ac-exact-header").ReusedFrom != "" {
		t.Fatalf("spec v2 must invalidate command reuse and manual approval: %+v err=%v", vSpec2, err)
	}

	// 3. 活跃旧执行器（SessionBusy）不得触发恢复重判或重复派发。
	rtKey := tributaryRuntimeKey(sid, tid)
	rt.mu.Lock()
	rt.statusByKey[rtKey] = executor.SessionStatus{SessionKey: rtKey, State: executor.SessionBusy}
	rt.mu.Unlock()
	expBusy, err := restarted.ExportHandoffEnvelope(t.Context(), ExportHandoffRequest{SessionID: sid, TributaryID: tid, Kind: workflow.HandoffKindExecutor, TargetRole: workflow.RoleBuilder, TargetProfile: "fake-b"})
	if err != nil {
		t.Fatal(err)
	}
	busyRec, err := restarted.ReconcileTributaryAttempt(t.Context(), sid, tid)
	if err != nil || busyRec.Observation.Disposition != workflow.RecoveryNone || busyRec.Mutated {
		t.Fatalf("busy executor must stay untouched: %+v err=%v", busyRec, err)
	}
	if _, err := restarted.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{SessionID: sid, TributaryID: tid, Message: "dup"}); err == nil {
		t.Fatal("SendTributaryMessage must reject SessionBusy")
	}
	if _, err := restarted.AcceptHandoffEnvelope(t.Context(), AcceptHandoffRequest{
		SessionID: sid, TributaryID: tid, HandoffID: expBusy.Envelope.HandoffID, ConfirmedByUser: true, ExpectedContentSHA256: expBusy.Envelope.ContentSHA256,
	}); err == nil {
		t.Fatal("AcceptHandoffEnvelope must reject SessionBusy")
	}
	rt.mu.Lock()
	rt.statusByKey[rtKey] = executor.SessionStatus{SessionKey: rtKey, State: executor.SessionIdle}
	rt.mu.Unlock()

	// 4. 未核对 running 检查点禁止继续派发（stale_gate）。
	cpRun, _ := evidence.LoadAttemptCheckpoint(tribDir)
	cpRun.Status = workflow.AttemptStatusRunning
	_ = evidence.SaveAttemptCheckpoint(tribDir, cpRun)
	if _, err := restarted.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{SessionID: sid, TributaryID: tid, Message: "unreconciled"}); !errors.As(err, &ae) || ae.Code != "stale_gate" {
		t.Fatalf("expected stale_gate for unreconciled running checkpoint, got %v", err)
	}
	cpRun.Status = workflow.AttemptStatusCompleted
	_ = evidence.SaveAttemptCheckpoint(tribDir, cpRun)

	// 5. 换执行器新尝试独立计量（AttemptSeq 递增且 ResumeID==""）。
	swAcc, err := restarted.AcceptHandoffEnvelope(t.Context(), AcceptHandoffRequest{
		SessionID: sid, TributaryID: tid, HandoffID: expBusy.Envelope.HandoffID, TargetProfile: "fake-b",
		ConfirmedByUser: true, ExpectedContentSHA256: expBusy.Envelope.ContentSHA256, SkipAutoVerify: true, Platform: "windows",
	})
	if err != nil {
		t.Fatal(err)
	}
	cpSw, _ := evidence.LoadAttemptCheckpoint(tribDir)
	if cpSw.AttemptSeq <= cpRec.AttemptSeq || cpSw.HandoffID != expBusy.Envelope.HandoffID || swAcc.View == nil {
		t.Fatalf("executor switch must record incremented AttemptSeq and HandoffID: %+v", cpSw)
	}
	_ = startedCh
	if builderRuns != 2 {
		t.Fatalf("expected 1 initial + 1 executor switch run, got %d", builderRuns)
	}

	// 6. 缺失工作树在权威快照中显式标记待确认；未保存脏区与无改动分别停在 needs_confirmation / interrupted_no_edit。
	cpMissing := cpSw
	cpMissing.Status = workflow.AttemptStatusRunning
	cpMissing.WorktreePath = filepath.Join(t.TempDir(), "missing-wt")
	_ = evidence.SaveAttemptCheckpoint(tribDir, cpMissing)
	snap, err := restarted.GetSessionSnapshot(t.Context(), sid)
	if err != nil || len(snap.PendingActions) == 0 || snap.PendingActions[0].Kind != workflow.PendingConfirmRecovery {
		t.Fatalf("missing worktree must surface PendingConfirmRecovery: snap=%+v err=%v", snap, err)
	}
	dirtyFile := filepath.Join(swAcc.View.Tributary.WorktreePath, "unsaved.txt")
	_ = os.WriteFile(dirtyFile, []byte("keep\n"), 0o600)
	cpDirty := cpSw
	cpDirty.Status = workflow.AttemptStatusRunning
	_ = evidence.SaveAttemptCheckpoint(tribDir, cpDirty)
	dirtyRes, err := restarted.ReconcileTributaryAttempt(t.Context(), sid, tid)
	if err != nil || dirtyRes.Observation.Disposition != workflow.RecoveryNeedsConfirmation || dirtyRes.Observation.CanClaimCandidate {
		t.Fatalf("dirty worktree must stop at needs_confirmation without claim: %+v err=%v", dirtyRes, err)
	}
	if _, err := os.Stat(dirtyFile); err != nil {
		t.Fatalf("dirty file must not be removed: %v", err)
	}
	// 无改动中断检查。
	_ = os.Remove(dirtyFile)
	cpClean := cpSw
	cpClean.Status = workflow.AttemptStatusRunning
	cpClean.StartSHA = swAcc.View.Tributary.LatestCommitSHA
	_ = evidence.SaveAttemptCheckpoint(tribDir, cpClean)
	noEditRes, err := restarted.ReconcileTributaryAttempt(t.Context(), sid, tid)
	if err != nil || noEditRes.Observation.Disposition != workflow.RecoveryInterruptedNoEdit {
		t.Fatalf("clean no-edit must classify interrupted_no_edit: %+v err=%v", noEditRes, err)
	}
	// 损坏/未来版本失败关闭且不改动原文件。
	futurePath := filepath.Join(t.TempDir(), "future-ho.json")
	futureRaw := []byte("{\"schema_version\":99}\n")
	_ = os.WriteFile(futurePath, futureRaw, 0o600)
	if p, err := restarted.PreviewHandoffEnvelope(t.Context(), PreviewHandoffRequest{SessionID: sid, TributaryID: tid, EnvelopePath: futurePath}); err != nil || p.Preview.Verdict != workflow.HandoffVerdictBlockedInvalid {
		t.Fatalf("expected blocked_invalid for future schema, got %+v err=%v", p, err)
	}
	if got, _ := os.ReadFile(futurePath); evidence.Sum(got) != evidence.Sum(futureRaw) {
		t.Fatal("future schema envelope was mutated")
	}
	// 确认 worktree 事实仍可读取且无额外改动。
	if own, err := restarted.workspaces.InspectWorktreeOwnership(t.Context(), workspace.OwnershipCheckRequest{
		Repo: repo, WorktreePath: swAcc.View.Tributary.WorktreePath, BranchRef: swAcc.View.Tributary.WorktreeBranch,
		StartSHA: swAcc.View.Tributary.BaseSHA, TributaryID: tid, AttemptID: cpSw.AttemptID,
	}); err != nil || !own.Clean {
		t.Fatalf("expected clean worktree after cleanup, own=%+v err=%v", own, err)
	}
}

func TestCompareResumeVsCleanRerunMetrics(t *testing.T) {
	runParallel(t)
	type fixtureMetrics struct {
		fixture            string
		mode               string
		correctDeliveries  int
		missingConstraints int
		wrongReuses        int
		duplicateExecs     int
		elapsedMs          int64
		executorRuns       int
		recoveredNoRerun   int
		switchNewAttempts  int
	}
	runFixture := func(name, mode string) fixtureMetrics {
		t.Helper()
		start := time.Now()
		var runs int
		rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
			runs++
			content := integrityGoodRoute
			if name == "executor_switch_partial" && req.Profile.ID == "fake-a" {
				content = integrityPartRoute
			}
			if err := writeRouteFile(req.WorkDir, content); err != nil {
				return executor.InvokeResult{}, err
			}
			return executor.InvokeResult{Text: "ok"}, nil
		})
		svc, repo, baseSHA := setupIntegrityRepoAndService(t, rt, nil)
		sess, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, Title: name, ProfileID: "fake-a"})
		if err != nil {
			t.Fatal(err)
		}
		started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
			SessionID: sess.Session.ID, Title: name, Brief: integrityTaskBrief, WorkerProfile: "fake-a", SkipAutoVerify: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		sid, tid := sess.Session.ID, started.View.Tributary.ID
		tribDir := filepath.Join(svc.sessionsDir, sid, tributariesDirName, tid)
		m := fixtureMetrics{fixture: name, mode: mode}
		if mode == "clean_rerun" {
			rerun, err := svc.StartTributary(t.Context(), StartTributaryRequest{
				SessionID: sid, Title: name + "-rerun", Brief: integrityTaskBrief, WorkerProfile: "fake-b", SkipAutoVerify: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			ok, miss := scoreRouteCandidate(t, repo, baseSHA, rerun.View.Tributary.LatestCommitSHA)
			if ok {
				m.correctDeliveries = 1
			}
			m.missingConstraints = len(miss)
			m.executorRuns = runs
			m.elapsedMs = time.Since(start).Milliseconds()
			return m
		}
		switch name {
		case "persisted_trailer_commit":
			rec, _ := loadTributaryRecord(tribDir)
			rec.Status = "running"
			rec.LatestCommitSHA = ""
			_ = saveTributaryRecord(tribDir, rec)
			restarted := newIsolatedTestService(t, Dependencies{Sessions: rt, SessionsDir: svc.sessionsDir, Profiles: svc.profiles})
			res, err := restarted.ReconcileTributaryAttempt(t.Context(), sid, tid)
			if err != nil {
				t.Fatal(err)
			}
			if ok, miss := scoreRouteCandidate(t, repo, baseSHA, res.View.Tributary.LatestCommitSHA); ok {
				m.correctDeliveries = 1
			} else {
				m.missingConstraints = len(miss)
			}
			if runs == 1 {
				m.recoveredNoRerun = 1
			}
		case "unsaved_dirty_worktree":
			_ = os.WriteFile(filepath.Join(started.View.Tributary.WorktreePath, "dirty.txt"), []byte("x\n"), 0o600)
			cp, _ := evidence.LoadAttemptCheckpoint(tribDir)
			cp.Status = workflow.AttemptStatusRunning
			_ = evidence.SaveAttemptCheckpoint(tribDir, cp)
			res, err := svc.ReconcileTributaryAttempt(t.Context(), sid, tid)
			if err != nil || res.Observation.Disposition != workflow.RecoveryNeedsConfirmation {
				t.Fatalf("expected needs_confirmation: %+v err=%v", res, err)
			}
			if runs > 1 {
				m.duplicateExecs = runs - 1
			}
			if ok, _ := scoreRouteCandidate(t, repo, baseSHA, started.View.Tributary.LatestCommitSHA); ok && res.Observation.CanClaimCandidate {
				m.wrongReuses = 1
			}
			m.correctDeliveries = 0
		case "active_old_executor":
			rtKey := tributaryRuntimeKey(sid, tid)
			rt.mu.Lock()
			rt.statusByKey[rtKey] = executor.SessionStatus{SessionKey: rtKey, State: executor.SessionBusy}
			rt.mu.Unlock()
			_, _ = svc.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{SessionID: sid, TributaryID: tid, Message: "dup"})
			res, err := svc.ReconcileTributaryAttempt(t.Context(), sid, tid)
			if err != nil || res.Observation.Disposition != workflow.RecoveryNone {
				t.Fatalf("expected RecoveryNone while busy: %+v err=%v", res, err)
			}
			if runs > 1 {
				m.duplicateExecs = runs - 1
			}
			if ok, miss := scoreRouteCandidate(t, repo, baseSHA, started.View.Tributary.LatestCommitSHA); ok {
				m.correctDeliveries = 1
			} else {
				m.missingConstraints = len(miss)
			}
		case "executor_switch_partial":
			exp, err := svc.ExportHandoffEnvelope(t.Context(), ExportHandoffRequest{SessionID: sid, TributaryID: tid, Kind: workflow.HandoffKindExecutor, TargetRole: workflow.RoleBuilder, TargetProfile: "fake-b"})
			if err != nil {
				t.Fatal(err)
			}
			acc, err := svc.AcceptHandoffEnvelope(t.Context(), AcceptHandoffRequest{
				SessionID: sid, TributaryID: tid, HandoffID: exp.Envelope.HandoffID, TargetProfile: "fake-b",
				ConfirmedByUser: true, ExpectedContentSHA256: exp.Envelope.ContentSHA256, SkipAutoVerify: true, Platform: "windows",
			})
			if err != nil {
				t.Fatal(err)
			}
			m.switchNewAttempts = 1
			if ok, miss := scoreRouteCandidate(t, repo, baseSHA, acc.View.Tributary.LatestCommitSHA); ok {
				m.correctDeliveries = 1
			} else {
				m.missingConstraints = len(miss)
			}
		}
		m.executorRuns = runs
		m.elapsedMs = time.Since(start).Milliseconds()
		return m
	}

	fixtures := []string{"persisted_trailer_commit", "unsaved_dirty_worktree", "active_old_executor", "executor_switch_partial"}
	for _, f := range fixtures {
		for _, mode := range []string{"resume_or_handoff", "clean_rerun"} {
			m := runFixture(f, mode)
			if m.wrongReuses != 0 || m.duplicateExecs != 0 || m.missingConstraints != 0 {
				t.Fatalf("metric gate failed for %+v", m)
			}
			t.Logf("fixture=%s mode=%s correct_deliveries=%d missing_constraints=%d wrong_reuses=%d duplicate_executions=%d elapsed_ms=%d actual_executor_runs=%d recovered_no_rerun=%d executor_switch_new_attempts=%d observable_tokens=unknown observable_cost=unknown",
				m.fixture, m.mode, m.correctDeliveries, m.missingConstraints, m.wrongReuses, m.duplicateExecs, m.elapsedMs, m.executorRuns, m.recoveredNoRerun, m.switchNewAttempts)
		}
	}
}
