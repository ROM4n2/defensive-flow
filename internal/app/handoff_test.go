package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func dirSnapshotDigest(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rErr := filepath.Rel(root, path)
		if rErr != nil {
			return rErr
		}
		h.Write([]byte(filepath.ToSlash(rel) + "\n"))
		if d.IsDir() {
			return nil
		}
		data, rErr := os.ReadFile(path)
		if rErr != nil {
			return rErr
		}
		h.Write([]byte(evidence.Sum(data) + "\n"))
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func setupHandoffTestTributary(t *testing.T, rt executor.SessionRuntime, inv executor.Invoker) (*Service, string, string, string, string, string) {
	t.Helper()
	repo, _ := makeGitRepoFixture(t)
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
	session, err := svc.CreateSession(context.Background(), CreateSessionRequest{Repo: repo, Title: "Handoff Test", ProfileID: "fake-a"})
	if err != nil {
		t.Fatal(err)
	}
	started, err := svc.StartTributary(context.Background(), StartTributaryRequest{
		SessionID:      session.Session.ID,
		Title:          "Portable Handoff",
		Brief:          "raw brief with secret sk-synthetic-brief-secret-123456",
		WorkerProfile:  "fake-a",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	tribDir := filepath.Join(svc.sessionsDir, session.Session.ID, tributariesDirName, started.View.Tributary.ID)
	// 追加一条模拟原始聊天消息，导出信封严禁读取或包含它。
	if err := appendSessionMessage(tribDir, SessionMessage{
		ID:        newMessageID(),
		Sender:    "user",
		Kind:      "chat",
		Content:   "RAW_CHAT_CANARY_MUST_NOT_EXPORT",
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	return svc, repo, session.Session.ID, started.View.Tributary.ID, tribDir, started.View.Tributary.LatestCommitSHA
}

func TestExportHandoffEnvelopeScrubsSecretsAndExcludesRawChat(t *testing.T) {
	runParallel(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "work.txt"), []byte("done\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _, sid, tid, _, candSHA := setupHandoffTestTributary(t, rt, nil)
	offline := filepath.Join(t.TempDir(), "offline-handoff.json")
	red := proc.NewSecretRedactor("TOP_SECRET_CUSTOM_VALUE")

	res, err := svc.ExportHandoffEnvelope(context.Background(), ExportHandoffRequest{
		SessionID:       sid,
		TributaryID:     tid,
		Kind:            workflow.HandoffKindExecutor,
		TargetRole:      workflow.RoleBuilder,
		TargetProfile:   "fake-b",
		AllowedScope:    []string{"internal/app"},
		Goal:            "continue TOP_SECRET_CUSTOM_VALUE and sk-synthetic-goal-secret-987654",
		UnfinishedItems: []string{strings.Repeat("x", 600)},
		BlockingReason:  "rate limited Bearer abcdefghijklmnop",
		OutputPath:      offline,
		Redactor:        red,
	})
	if err != nil {
		t.Fatalf("ExportHandoffEnvelope failed: %v", err)
	}
	if res.Envelope.CandidateSHA != candSHA || res.Envelope.ContentSHA256 == "" {
		t.Fatalf("unexpected exported envelope: %+v", res.Envelope)
	}
	raw, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, leak := range []string{"TOP_SECRET_CUSTOM_VALUE", "sk-synthetic-goal-secret-987654", "sk-synthetic-brief-secret-123456", "abcdefghijklmnop", "RAW_CHAT_CANARY_MUST_NOT_EXPORT"} {
		if strings.Contains(body, leak) {
			t.Fatalf("exported handoff leaked %q: %s", leak, body)
		}
	}
	if !strings.Contains(body, proc.RedactedPlaceholder) {
		t.Fatalf("expected redaction placeholder in envelope: %s", body)
	}
	if len(res.Envelope.UnfinishedItems) != 1 || len(res.Envelope.UnfinishedItems[0]) > 400 {
		t.Fatalf("expected unfinished item bounded, got len=%d", len(res.Envelope.UnfinishedItems[0]))
	}
	offlineEnv, err := evidence.LoadHandoffEnvelopeFile(offline)
	if err != nil || offlineEnv.HandoffID != res.Envelope.HandoffID {
		t.Fatalf("offline copy missing or mismatched: err=%v env=%+v", err, offlineEnv)
	}
}

func TestPreviewHandoffEnvelopeIsStrictlyReadOnlyAcrossMatrix(t *testing.T) {
	runParallel(t)
	var calls atomic.Int32
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		calls.Add(1)
		if err := os.WriteFile(filepath.Join(req.WorkDir, "work.txt"), []byte("done\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _, sid, tid, tribDir, _ := setupHandoffTestTributary(t, rt, nil)
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID:   sid,
		TributaryID: tid,
		Criteria:    []workflow.CriterionSpec{acceptanceArtifactCriterion("ac-work", "work.txt")},
	}); err != nil {
		t.Fatal(err)
	}
	exported, err := svc.ExportHandoffEnvelope(context.Background(), ExportHandoffRequest{
		SessionID:     sid,
		TributaryID:   tid,
		Kind:          workflow.HandoffKindRole,
		TargetRole:    workflow.RoleReviewer,
		TargetProfile: "opencode-acp",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 在另一项目中预览应标出 cross_project，且目标目录字节快照零变化。
	otherRepo, _ := makeGitRepoFixture(t)
	otherSess, err := svc.CreateSession(context.Background(), CreateSessionRequest{Repo: otherRepo, Title: "Other Project", ProfileID: "fake-b"})
	if err != nil {
		t.Fatal(err)
	}
	otherTrib, err := svc.StartTributary(context.Background(), StartTributaryRequest{
		SessionID:      otherSess.Session.ID,
		Title:          "Target Trib",
		Brief:          "target brief",
		WorkerProfile:  "fake-b",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	otherTribDir := filepath.Join(svc.sessionsDir, otherSess.Session.ID, tributariesDirName, otherTrib.View.Tributary.ID)

	beforeTrib := dirSnapshotDigest(t, tribDir)
	beforeOther := dirSnapshotDigest(t, otherTribDir)
	callsBefore := calls.Load()

	// 1. 同项目新鲜 role_handoff -> ready, 免弹窗。
	pRole, err := svc.PreviewHandoffEnvelope(context.Background(), PreviewHandoffRequest{
		SessionID:   sid,
		TributaryID: tid,
		HandoffID:   exported.Envelope.HandoffID,
	})
	if err != nil || pRole.Preview.Verdict != workflow.HandoffVerdictReady || pRole.Preview.RequiresExplicitApproval {
		t.Fatalf("expected fresh role_handoff ready without popup, err=%v got=%+v", err, pRole)
	}

	// 2. 跨项目 -> needs_confirmation + cross_project。
	pCross, err := svc.PreviewHandoffEnvelope(context.Background(), PreviewHandoffRequest{
		SessionID:    otherSess.Session.ID,
		TributaryID:  otherTrib.View.Tributary.ID,
		EnvelopePath: exported.Path,
	})
	if err != nil || pCross.Preview.Verdict != workflow.HandoffVerdictNeedsConfirmation || !slices.Contains(pCross.Preview.RiskFlags, workflow.HandoffRiskCrossProject) {
		t.Fatalf("expected cross_project needs_confirmation, err=%v got=%+v", err, pCross)
	}

	// 3. 未知 schema_version 与损坏 JSON -> blocked_invalid 且零修改原文件。
	unknownPath := filepath.Join(t.TempDir(), "future.json")
	unknownRaw := []byte("{\"schema_version\": 99, \"future\": 1}\n")
	if err := os.WriteFile(unknownPath, unknownRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	pFuture, err := svc.PreviewHandoffEnvelope(context.Background(), PreviewHandoffRequest{
		SessionID:    sid,
		TributaryID:  tid,
		EnvelopePath: unknownPath,
	})
	if err != nil || pFuture.Preview.Verdict != workflow.HandoffVerdictBlockedInvalid || !slices.Contains(pFuture.Preview.RiskFlags, workflow.HandoffRiskIncompatibleSchema) {
		t.Fatalf("expected incompatible_schema preview, err=%v got=%+v", err, pFuture)
	}
	corruptPath := filepath.Join(t.TempDir(), "corrupt.json")
	corruptRaw := []byte(`{"schema_version": 1, "broken":`)
	if err := os.WriteFile(corruptPath, corruptRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	pCorrupt, err := svc.PreviewHandoffEnvelope(context.Background(), PreviewHandoffRequest{
		SessionID:    sid,
		TributaryID:  tid,
		EnvelopePath: corruptPath,
	})
	if err != nil || pCorrupt.Preview.Verdict != workflow.HandoffVerdictBlockedInvalid || !slices.Contains(pCorrupt.Preview.RiskFlags, workflow.HandoffRiskUntrustedOrigin) {
		t.Fatalf("expected corrupt preview blocked_invalid, err=%v got=%+v", err, pCorrupt)
	}

	// 断言严格零写入、零派工、零改动离线文件。
	if afterTrib := dirSnapshotDigest(t, tribDir); afterTrib != beforeTrib {
		t.Fatal("PreviewHandoffEnvelope mutated source tributary dir")
	}
	if afterOther := dirSnapshotDigest(t, otherTribDir); afterOther != beforeOther {
		t.Fatal("PreviewHandoffEnvelope mutated target tributary dir")
	}
	if calls.Load() != callsBefore {
		t.Fatalf("PreviewHandoffEnvelope invoked executor: before=%d after=%d", callsBefore, calls.Load())
	}
	if got, _ := os.ReadFile(unknownPath); evidence.Sum(got) != evidence.Sum(unknownRaw) {
		t.Fatal("future schema file mutated during preview")
	}
	if got, _ := os.ReadFile(corruptPath); evidence.Sum(got) != evidence.Sum(corruptRaw) {
		t.Fatal("corrupt file mutated during preview")
	}
}

func TestRevokeHandoffAndCapabilitySyncPersistsAcrossRestart(t *testing.T) {
	runParallel(t)
	var calls atomic.Int32
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		calls.Add(1)
		if err := os.WriteFile(filepath.Join(req.WorkDir, "work.txt"), []byte("done\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _, sid, tid, tribDir, _ := setupHandoffTestTributary(t, rt, nil)
	now := time.Now().UTC()
	if err := evidence.SaveHandoffLedger(tribDir, workflow.HandoffLedger{
		SchemaVersion: workflow.HandoffSchemaVersion,
		Acceptances: []workflow.HandoffAcceptance{
			{
				HandoffID:         "ho-revoke-direct",
				ContentSHA256:     strings.Repeat("a", 64),
				Kind:              workflow.HandoffKindExecutor,
				RecipientProfile:  "fake-b",
				RecipientRole:     workflow.RoleBuilder,
				TargetRepoID:      "repo-test",
				TargetTributaryID: tid,
				AllowedScope:      []string{"internal/app"},
				PolicyVersion:     workflow.DefaultPolicyVersion,
				ConfirmedByUser:   true,
				AcceptedAt:        now,
			},
			{
				HandoffID:         "ho-revoke-cap",
				ContentSHA256:     strings.Repeat("b", 64),
				Kind:              workflow.HandoffKindExecutor,
				RecipientProfile:  "fake-b",
				RecipientRole:     workflow.RoleBuilder,
				TargetRepoID:      "repo-test",
				TargetTributaryID: tid,
				AllowedScope:      []string{"internal/app"},
				PolicyVersion:     workflow.DefaultPolicyVersion,
				ConfirmedByUser:   true,
				AcceptedAt:        now,
			},
		},
		UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.RevokeHandoffAcceptance(context.Background(), RevokeHandoffRequest{
		SessionID:   sid,
		TributaryID: tid,
		HandoffID:   "ho-revoke-direct",
		Reason:      "manual revoke",
	}); err != nil {
		t.Fatalf("RevokeHandoffAcceptance failed: %v", err)
	}
	// 通过 RevokeCapability 撤权 write_file + internal/app，联动撤销 ho-revoke-cap。
	if _, err := svc.RevokeCapability(context.Background(), RevokeCapabilityRequest{
		SessionID:    sid,
		TributaryID:  tid,
		Capability:   "write_file",
		TargetPrefix: "internal/app",
		Reason:       "scope revoked",
	}); err != nil {
		t.Fatalf("RevokeCapability failed: %v", err)
	}

	// 新 Service 模拟重启，撤权必须持久化且不复活。
	restarted := newIsolatedTestService(t, Dependencies{Sessions: rt, SessionsDir: svc.sessionsDir})
	listed, err := restarted.ListHandoffEnvelopes(sid, tid)
	if err != nil {
		t.Fatalf("ListHandoffEnvelopes failed: %v", err)
	}
	if len(listed.Ledger.Acceptances) != 2 {
		t.Fatalf("expected 2 ledger entries, got %+v", listed.Ledger)
	}
	for _, a := range listed.Ledger.Acceptances {
		if !a.Revoked {
			t.Fatalf("expected acceptance %s to stay revoked after restart", a.HandoffID)
		}
	}
}
