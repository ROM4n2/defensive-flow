package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func setupGuardTestService(t *testing.T) (*Service, string, string, string) {
	t.Helper()
	sessionsDir := t.TempDir()
	svc := newIsolatedTestService(t, Dependencies{
		SessionsDir: sessionsDir,
		DiagLog:     NewFileDiagLogStore(filepath.Join(t.TempDir(), "workbench-diag.jsonl")),
	})
	sid := "sess-guard"
	tid := "trib-guard"
	sessionDir := filepath.Join(sessionsDir, sid)
	tribDir := filepath.Join(sessionDir, tributariesDirName, tid)
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := saveSessionRecord(sessionDir, SessionRecord{
		ID:        sid,
		Title:     "Guard Session",
		Repo:      t.TempDir(),
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := saveTributaryRecord(tribDir, TributaryRecord{
		ID:                tid,
		SessionID:         sid,
		Title:             "Guard Trib",
		Status:            "idle",
		CurrentAttemptID:  "att-1",
		CurrentAttemptSeq: 1,
		CreatedAt:         now,
		UpdatedAt:         now,
	}); err != nil {
		t.Fatal(err)
	}
	cp := workflow.AttemptCheckpoint{
		SchemaVersion: workflow.CheckpointSchemaVersion,
		TributaryID:   tid,
		SessionID:     sid,
		AttemptID:     "att-1",
		AttemptSeq:    1,
		WorktreePath:  t.TempDir(),
		BranchRef:     "refs/heads/dfs/trib-guard",
		StartSHA:      strings.Repeat("a", 40),
		Status:        workflow.AttemptStatusRunning,
		PolicyVersion: workflow.DefaultPolicyVersion,
		GuardState:    workflow.GuardStateStandard,
		ApprovalBindings: []workflow.ApprovalBinding{{
			TributaryID:   tid,
			AttemptID:     "att-1",
			CandidateSHA:  strings.Repeat("a", 40),
			SpecVersion:   1,
			SpecSHA256:    strings.Repeat("b", 64),
			PolicyVersion: workflow.DefaultPolicyVersion,
			CriterionID:   "c-manual",
			ConfirmedAt:   now,
		}},
		StartedAt: now,
		UpdatedAt: now,
	}
	if err := evidence.SaveAttemptCheckpoint(tribDir, cp); err != nil {
		t.Fatal(err)
	}
	return svc, sid, tid, tribDir
}

func TestGuard_RevocationPersistsAcrossRestartAndReauthorizeBumpsPolicy(t *testing.T) {
	runParallel(t)
	svc, sid, tid, tribDir := setupGuardTestService(t)
	ctx := context.Background()

	// 先写入一条待审批请求。
	if err := svc.RequestGuardApproval(sid, tid, PendingGuardApprovalRecord{
		ActionID:      "ask-1",
		AttemptID:     "att-1",
		Operation:     "write_file",
		TargetPath:    "internal/app/foo.go",
		PolicyVersion: workflow.DefaultPolicyVersion,
		Reason:        "needs operator confirmation",
	}); err != nil {
		t.Fatal(err)
	}
	snap, err := svc.GetSessionSnapshot(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	foundAsk := false
	for _, act := range snap.PendingActions {
		if act.Kind == workflow.PendingGuardApproval && act.ActionID == "ask-1" {
			foundAsk = true
		}
	}
	if !foundAsk {
		t.Fatalf("expected PendingGuardApproval in snapshot, got %+v", snap.PendingActions)
	}

	// 撤销 write_file：同步作废待审批与 checkpoint ApprovalBindings。
	view, err := svc.RevokeCapability(ctx, RevokeCapabilityRequest{
		SessionID:    sid,
		TributaryID:  tid,
		Capability:   "write_file",
		TargetPrefix: "internal/app",
		Reason:       "operator revoked writes",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Revocations) != 1 || len(view.PendingApprovals) != 0 {
		t.Fatalf("expected 1 revocation and cleared pending approvals, got %+v", view)
	}

	// 模拟重启：用全新 Service 实例读取同一磁盘目录。
	restarted := newIsolatedTestService(t, Dependencies{SessionsDir: svc.sessionsDir})
	if restarted.CheckCapabilityAllowed(sid, tid, "write_file", "internal/app/foo.go", workflow.DefaultPolicyVersion) {
		t.Fatal("revoked capability must NOT revive after service restart")
	}
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cp.ApprovalBindings) == 0 || !cp.ApprovalBindings[0].Revoked {
		t.Fatalf("expected checkpoint approval binding to be revoked, got %+v", cp.ApprovalBindings)
	}

	// 重新授权缺少证据必须拒绝。
	if _, err := restarted.ReauthorizePolicy(ctx, ReauthorizePolicyRequest{
		SessionID:   sid,
		TributaryID: tid,
	}); err == nil {
		t.Fatal("expected ReauthorizePolicy without evidence to fail")
	}

	// 带显式新证据重新授权 -> PolicyVersion 递增。
	reauth, err := restarted.ReauthorizePolicy(ctx, ReauthorizePolicyRequest{
		SessionID:   sid,
		TributaryID: tid,
		Evidence:    "ticket-42",
		Reason:      "verified guard intact",
	})
	if err != nil {
		t.Fatal(err)
	}
	if reauth.PolicyVersion == workflow.DefaultPolicyVersion || reauth.PolicySeq != 2 {
		t.Fatalf("expected bumped policy version, got %+v", reauth)
	}
	if !restarted.CheckCapabilityAllowed(sid, tid, "write_file", "internal/app/foo.go", reauth.PolicyVersion) {
		t.Fatal("expected capability allowed under newly reauthorized policy version")
	}
}

func TestGuard_PauseStateAndSecretRedaction(t *testing.T) {
	const synthSecret = "synthetic-app-secret-99887766"
	t.Setenv("SYNTH_APP_TOKEN", synthSecret)
	svc, sid, tid, tribDir := setupGuardTestService(t)

	// 取消的 context 下依然必须持久化 paused_guard_failure。
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := svc.RecordGuardPause(cancelled, sid, tid, "health lost with "+synthSecret); err != nil {
		t.Fatal(err)
	}
	if svc.CheckCapabilityAllowed(sid, tid, "read_file", "a.go", workflow.DefaultPolicyVersion) {
		t.Fatal("paused guard must deny protected operations")
	}
	snap, err := svc.GetSessionSnapshot(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Tributaries) != 1 || snap.Tributaries[0].Phase != workflow.PhasePausedGuard {
		t.Fatalf("expected PhasePausedGuard in snapshot, got %+v", snap.Tributaries)
	}

	// 裁决日志与诊断日志均不得包含合成密钥明文。
	if err := svc.AppendGuardDecision(sid, tid, workflow.GuardDecisionRecord{
		RecordID:           "dec-1",
		TributaryID:        tid,
		AttemptID:          "att-1",
		PolicyVersion:      workflow.DefaultPolicyVersion,
		Operation:          "write_file",
		TargetPath:         "a.go",
		InputTrustBoundary: workflow.TrustSystem,
		Decision:           workflow.GuardDecisionDeny,
		Reason:             "leaked " + synthSecret,
		DecidedAt:          time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	svc.RecordDiagEvent(DiagLogEntry{
		Source:  "guard",
		Level:   "error",
		Op:      "test_leak",
		Message: "token=" + synthSecret,
		Detail:  "detail=" + synthSecret,
	})
	for _, p := range []string{guardStatePath(tribDir), guardDecisionsPath(tribDir), svc.diagLog.Path()} {
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			t.Fatalf("read %s: %v", p, rerr)
		}
		if strings.Contains(string(data), synthSecret) {
			t.Fatalf("synthetic secret leaked into %s: %s", p, string(data))
		}
	}

	// 未知未来 schema_version 必须被拒绝。
	if err := os.WriteFile(guardStatePath(tribDir), []byte(`{"schema_version":99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = svc.InspectGuardState(sid, tid)
	var appE *AppError
	if err == nil || !errorsAsAppErr(err, &appE) || appE.Code != "incompatible_schema" {
		t.Fatalf("expected incompatible_schema error, got %v", err)
	}
	// 快照同样必须暴露不兼容/损坏的守卫状态，禁止静默忽略。
	badSnap, err := svc.GetSessionSnapshot(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	if len(badSnap.Tributaries) != 1 || badSnap.Tributaries[0].Phase != workflow.PhasePausedGuard {
		t.Fatalf("expected PhasePausedGuard on incompatible guard schema, got %+v", badSnap.Tributaries)
	}
	foundGuardErr := false
	for _, a := range badSnap.PendingActions {
		if a.Kind == workflow.PendingConfirmRecovery && strings.HasPrefix(a.ActionID, "guard-err:") {
			foundGuardErr = true
		}
	}
	if !foundGuardErr {
		t.Fatalf("expected guard-err pending action in snapshot, got %+v", badSnap.PendingActions)
	}
}

func errorsAsAppErr(err error, target **AppError) bool {
	if ae, ok := err.(*AppError); ok {
		*target = ae
		return true
	}
	return false
}

func TestGuard_ResolveApprovalStalenessSingleUseAndFailClosedMissingState(t *testing.T) {
	runParallel(t)
	svc, sid, tid, tribDir := setupGuardTestService(t)
	ctx := context.Background()

	// 未初始化 guard/state.json 时 CheckCapabilityAllowed 必须 Fail-Closed 返回 false。
	if svc.CheckCapabilityAllowed(sid, tid, "read_file", "a.go", workflow.DefaultPolicyVersion) {
		t.Fatal("missing guard/state.json must fail-closed")
	}
	if _, err := svc.EnsureGuardState(sid, tid, nil); err != nil {
		t.Fatal(err)
	}
	if !svc.CheckCapabilityAllowed(sid, tid, "read_file", "a.go", workflow.DefaultPolicyVersion) {
		t.Fatal("expected initialized guard state to allow read_file")
	}
	// 空 policyVersion 必须拒绝。
	if svc.CheckCapabilityAllowed(sid, tid, "read_file", "a.go", "") {
		t.Fatal("empty policyVersion must fail-closed")
	}

	if err := svc.RequestGuardApproval(sid, tid, PendingGuardApprovalRecord{
		ActionID:      "ask-2",
		AttemptID:     "att-1",
		Operation:     "write_file",
		TargetPath:    "docs/ok.md",
		PolicyVersion: workflow.DefaultPolicyVersion,
		Reason:        "docs exception",
	}); err != nil {
		t.Fatal(err)
	}

	// 空 attempt/policy、过期 policy、过期 attempt 均必须拒绝。
	for _, tc := range []struct {
		name string
		req  ResolveGuardApprovalRequest
		code string
	}{
		{"empty fields", ResolveGuardApprovalRequest{SessionID: sid, TributaryID: tid, ActionID: "ask-2", Allow: true}, "input"},
		{"stale policy", ResolveGuardApprovalRequest{SessionID: sid, TributaryID: tid, ActionID: "ask-2", AttemptID: "att-1", PolicyVersion: "old-v0", Allow: true}, "stale_gate"},
		{"stale attempt", ResolveGuardApprovalRequest{SessionID: sid, TributaryID: tid, ActionID: "ask-2", AttemptID: "att-old", PolicyVersion: workflow.DefaultPolicyVersion, Allow: true}, "stale_gate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.ResolveGuardApproval(ctx, tc.req)
			var ae *AppError
			if err == nil || !errorsAsAppErr(err, &ae) || ae.Code != tc.code {
				t.Fatalf("%s: expected %s, got %v", tc.name, tc.code, err)
			}
		})
	}

	// 合法批准后 ConsumeGuardGrant 仅成功一次（防重放）。
	if _, err := svc.ResolveGuardApproval(ctx, ResolveGuardApprovalRequest{
		SessionID:     sid,
		TributaryID:   tid,
		ActionID:      "ask-2",
		AttemptID:     "att-1",
		PolicyVersion: workflow.DefaultPolicyVersion,
		Allow:         true,
		Reason:        "once",
	}); err != nil {
		t.Fatal(err)
	}
	grant, ok, err := svc.ConsumeGuardGrant(sid, tid, "att-1", "write_file", "docs/ok.md", workflow.DefaultPolicyVersion)
	if err != nil || !ok || grant.GrantID == "" {
		t.Fatalf("expected single-use grant to succeed once, got ok=%v err=%v", ok, err)
	}
	if _, ok2, err2 := svc.ConsumeGuardGrant(sid, tid, "att-1", "write_file", "docs/ok.md", workflow.DefaultPolicyVersion); err2 != nil || ok2 {
		t.Fatalf("expected reused grant to be rejected, got ok=%v err=%v", ok2, err2)
	}

	// 并发撤权零丢失。
	const n = 8
	done := make(chan error, n)
	for i := 0; i < n; i++ {
		i := i
		go func() {
			_, rErr := svc.RevokeCapability(ctx, RevokeCapabilityRequest{
				SessionID:   sid,
				TributaryID: tid,
				Capability:  "cap-" + string(rune('a'+i)),
				Reason:      "concurrent",
			})
			done <- rErr
		}()
	}
	for i := 0; i < n; i++ {
		if rErr := <-done; rErr != nil {
			t.Fatalf("concurrent revoke failed: %v", rErr)
		}
	}
	rec, err := loadGuardState(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Revocations) != n {
		t.Fatalf("expected %d revocations with zero lost updates, got %d", n, len(rec.Revocations))
	}
}
