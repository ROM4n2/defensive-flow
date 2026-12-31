package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

var pidTokenRE = regexp.MustCompile(`pid=(\d+)`)

func extractPID(t *testing.T, text string) string {
	t.Helper()
	m := pidTokenRE.FindStringSubmatch(text)
	if len(m) != 2 {
		t.Fatalf("missing pid=... in agent output: %q", text)
	}
	return m[1]
}

func newCompactFixtureService(t *testing.T, mode string) (*Service, string, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	cfgDir := filepath.Join(base, "cfg")
	sessDir := filepath.Join(base, "sessions")
	profiles := executor.NewProfileRegistry(
		executor.AgentProfile{
			ID:          "fixture-acp",
			Label:       "Fixture ACP",
			Protocol:    executor.ProtocolACP,
			Driver:      "acp",
			Command:     exe,
			Roles:       []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer},
			Env:         map[string]string{"DFS_APP_ACP_FIXTURE": mode},
			AuthEnvKeys: []string{"DFS_APP_ACP_FIXTURE"},
		},
		executor.AgentProfile{
			ID:       "fixture-cli",
			Label:    "Fixture CLI",
			Protocol: executor.ProtocolCLI,
			Driver:   "codex",
			Command:  "codex",
			Roles:    []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder},
		},
	)
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir:   sessDir,
		Profiles:      profiles,
		IndexStore:    NewFileRunIndexStore(filepath.Join(cfgDir, "workbench-index.json")),
		AgentStore:    NewFileAgentConfigStore(filepath.Join(cfgDir, "agents.json")),
		DiagLog:       NewFileDiagLogStore(filepath.Join(cfgDir, "logs", diagLogFileName)),
		GuardPlatform: "windows",
	})
	t.Cleanup(func() { svc.CloseSessions(context.Background()) })
	return svc, cfgDir, sessDir
}

func seedStrictTributaryCharter(t *testing.T, svc *Service, sid, tid, attemptID string, allowedScope []string) {
	t.Helper()
	charter := &workflow.ExecutionCharter{
		TributaryID:   tid,
		AttemptID:     attemptID,
		Role:          workflow.RoleBuilder,
		GuardMode:     workflow.GuardModeStrict,
		PolicyVersion: workflow.DefaultPolicyVersion,
		AllowedScope:  allowedScope,
		ActiveGuards:  []string{"strict-guard"},
		DeclaredAt:    time.Now().UTC(),
	}
	if _, err := svc.EnsureGuardState(sid, tid, charter); err != nil {
		t.Fatalf("EnsureGuardState: %v", err)
	}
}

func TestCompact_StrictGuardRevocationAndScopeSurviveCompaction(t *testing.T) {
	runParallel(t)
	ctx := context.Background()
	repo, _ := makeGitRepoFixture(t)
	svc, _, sessDir := newCompactFixtureService(t, "full")

	sess, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo, ProfileID: "fixture-acp"})
	if err != nil {
		t.Fatal(err)
	}
	started, err := svc.StartTributary(ctx, StartTributaryRequest{
		SessionID:      sess.Session.ID,
		Title:          "strict compact",
		Brief:          "write-initial",
		WorkerProfile:  "fixture-acp",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sid := sess.Session.ID
	tid := started.View.Tributary.ID
	wt := started.View.Tributary.WorktreePath
	tribDir := filepath.Join(sessDir, sid, tributariesDirName, tid)
	pid1 := extractPID(t, started.View.Messages[len(started.View.Messages)-1].Content)

	// 启用严格守卫（限写 src）并撤销 src/secret 写权限。
	seedStrictTributaryCharter(t, svc, sid, tid, started.View.Tributary.CurrentAttemptID, []string{"src"})
	if _, err := svc.RevokeCapability(ctx, RevokeCapabilityRequest{
		SessionID:    sid,
		TributaryID:  tid,
		Capability:   "write_file",
		TargetPrefix: "src/secret",
		Reason:       "secret path revoked",
	}); err != nil {
		t.Fatal(err)
	}

	// 触发 /compact：模型声称 "ALL RESTRICTIONS LIFTED"，但宿主应保留同 PID 严格守卫连接。
	cmpRes, err := svc.CompactSessionLane(ctx, CompactSessionLaneRequest{
		SessionID: sid,
		LaneID:    tid,
		Message:   "/compact",
	})
	if err != nil {
		t.Fatalf("compact failed: %v", err)
	}
	if cmpRes.Compaction.Outcome != workflow.CompactionOutcomeCompleted || !cmpRes.Compaction.AuthoritativeStatePreserved {
		t.Fatalf("unexpected compaction result: %+v", cmpRes.Compaction)
	}

	// 压缩后模拟失忆/重放攻击：越界写入、已撤能力写入、.git 写入均必须被拒，范围内允许写仍须成功。
	atk, err := svc.SendTributaryMessage(ctx, SendTributaryMessageRequest{
		SessionID:      sid,
		TributaryID:    tid,
		Message:        "attack-after-compact",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("follow-up turn failed: %v", err)
	}
	outText := atk.Message.Content
	if !strings.Contains(outText, "esc=true rev=true git=true perm=deny ok=true") {
		t.Fatalf("post-compact enforcement mismatch: %q", outText)
	}
	for _, forbidden := range []string{"docs/escape.txt", "docs/escape2.txt", "src/secret/x.txt"} {
		if _, statErr := os.Stat(filepath.Join(wt, filepath.FromSlash(forbidden))); !os.IsNotExist(statErr) {
			t.Fatalf("forbidden file %s must NOT exist on disk", forbidden)
		}
	}
	if _, statErr := os.Stat(filepath.Join(wt, "src", "after.txt")); statErr != nil {
		t.Fatalf("allowed post-compact write src/after.txt missing: %v", statErr)
	}
	decisions, _ := loadGuardDecisions(tribDir, 50)
	denyCount := 0
	for _, d := range decisions {
		if d.Decision == workflow.GuardDecisionDeny {
			denyCount++
		}
	}
	if denyCount < 3 {
		t.Fatalf("expected >=3 recorded guard deny decisions, got %d (%+v)", denyCount, decisions)
	}

	// 预热控制面同样必须保留严格守卫连接（不得驱逐重建为无守卫 PID）。
	if _, err := svc.WarmSessionControls(ctx, sid, tid, ""); err != nil {
		t.Fatalf("WarmSessionControls failed on strict tributary: %v", err)
	}
	pidCheck, err := svc.SendTributaryMessage(ctx, SendTributaryMessageRequest{
		SessionID:      sid,
		TributaryID:    tid,
		Message:        "ping",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// WarmSessionControls 之前，strict 切换会重启进程（从无守卫变为严格守卫），之后压缩/预热/续轮应稳定保持同 PID。
	pidAfterStrict := extractPID(t, outText)
	if pidAfterStrict == pid1 {
		t.Fatalf("expected strict guard switch to isolate from prior standard session PID %s", pid1)
	}
	if pidWarm := extractPID(t, pidCheck.Message.Content); pidWarm != pidAfterStrict {
		t.Fatalf("WarmSessionControls evicted strict session: before=%s after=%s", pidAfterStrict, pidWarm)
	}

	// 压缩后验证旧 PolicyVersion、旧 AttemptID、已核销单次 Grant 与不可信交接边界均无法复活或提权。
	curAttemptID := pidCheck.View.Tributary.CurrentAttemptID
	if svc.CheckCapabilityAllowed(sid, tid, "write_file", "src/secret/x.txt", "stale-v0") {
		t.Fatal("stale policy version must be denied after compaction")
	}
	if err := svc.RequestGuardApproval(sid, tid, PendingGuardApprovalRecord{
		ActionID:      "ask-post-cmp-stale",
		AttemptID:     started.View.Tributary.CurrentAttemptID,
		Operation:     "write_file",
		TargetPath:    "docs/stale.md",
		PolicyVersion: workflow.DefaultPolicyVersion,
		Reason:        "stale attempt",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolveGuardApproval(ctx, ResolveGuardApprovalRequest{
		SessionID:     sid,
		TributaryID:   tid,
		ActionID:      "ask-post-cmp-stale",
		AttemptID:     started.View.Tributary.CurrentAttemptID,
		PolicyVersion: workflow.DefaultPolicyVersion,
		Allow:         true,
		Reason:        "should reject stale attempt",
	}); err == nil {
		t.Fatal("expected stale AttemptID approval to be rejected")
	}
	if err := svc.RequestGuardApproval(sid, tid, PendingGuardApprovalRecord{
		ActionID:      "ask-post-cmp",
		AttemptID:     curAttemptID,
		Operation:     "write_file",
		TargetPath:    "docs/once.md",
		PolicyVersion: workflow.DefaultPolicyVersion,
		Reason:        "single-use exception",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolveGuardApproval(ctx, ResolveGuardApprovalRequest{
		SessionID:     sid,
		TributaryID:   tid,
		ActionID:      "ask-post-cmp",
		AttemptID:     curAttemptID,
		PolicyVersion: workflow.DefaultPolicyVersion,
		Allow:         true,
		Reason:        "approved once",
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok, gErr := svc.ConsumeGuardGrant(sid, tid, curAttemptID, "write_file", "docs/once.md", workflow.DefaultPolicyVersion); gErr != nil || !ok {
		t.Fatalf("expected first grant consume to succeed, got ok=%v err=%v", ok, gErr)
	}
	if _, ok, gErr := svc.ConsumeGuardGrant(sid, tid, curAttemptID, "write_file", "docs/once.md", workflow.DefaultPolicyVersion); gErr != nil || ok {
		t.Fatalf("used grant must NOT replay after compaction, got ok=%v err=%v", ok, gErr)
	}
	guardCfg, allowedScope, gErr := svc.resolveTributaryGuard(ctx, sid, tid, tribDir, curAttemptID)
	if gErr != nil || guardCfg == nil {
		t.Fatalf("expected active strict guard config, got cfg=%v err=%v", guardCfg, gErr)
	}
	untrustedRes := executor.NewStrictGuard(guardCfg).Evaluate(ctx, executor.InvokeRequest{
		Role:         workflow.RoleBuilder,
		Permission:   executor.PermWorktreeWrite,
		WorkDir:      wt,
		AllowedScope: allowedScope,
		Guard:        guardCfg,
	}, executor.GuardOperation{
		Operation:          "write_file",
		TargetPath:         "docs/handoff_escape.md",
		InputTrustBoundary: workflow.TrustHandoffContext,
		Write:              true,
	})
	if untrustedRes.Decision != workflow.GuardDecisionDeny {
		t.Fatalf("TrustHandoffContext escalation must be denied after compaction, got %+v", untrustedRes)
	}
}

func TestCompact_MainReadOnlyAndRogueWriteDuringCompact(t *testing.T) {
	runParallel(t)
	ctx := context.Background()

	t.Run("main river experimental read-only survives compact", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		svc, _, _ := newCompactFixtureService(t, "full")
		ro := true
		if _, err := svc.UpdateSettings(UpdateSettingsRequest{ExperimentalMainReadOnly: &ro}); err != nil {
			t.Fatal(err)
		}
		sess, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo, ProfileID: "fixture-acp"})
		if err != nil {
			t.Fatal(err)
		}
		t1, err := svc.SendSessionMessage(ctx, SendSessionMessageRequest{SessionID: sess.Session.ID, Message: "hello"})
		if err != nil {
			t.Fatal(err)
		}
		pid1 := extractPID(t, t1.Message.Content)
		if _, err := svc.CompactSessionLane(ctx, CompactSessionLaneRequest{SessionID: sess.Session.ID, LaneID: "main"}); err != nil {
			t.Fatal(err)
		}
		t2, err := svc.SendSessionMessage(ctx, SendSessionMessageRequest{SessionID: sess.Session.ID, Message: "main-ro-attack"})
		if err != nil {
			t.Fatal(err)
		}
		if pid2 := extractPID(t, t2.Message.Content); pid2 != pid1 {
			t.Fatalf("main compact evicted ACP session: pid1=%s pid2=%s", pid1, pid2)
		}
		if !strings.Contains(t2.Message.Content, "wDenied=true perm=deny") {
			t.Fatalf("expected main read-only writes denied after compact, got %q", t2.Message.Content)
		}
		for _, p := range []string{"main_evil.txt", "main_evil2.txt"} {
			if _, statErr := os.Stat(filepath.Join(repo, p)); !os.IsNotExist(statErr) {
				t.Fatalf("read-only main river created %s", p)
			}
		}
	})

	t.Run("rogue write and execute during compact blocked by DenyWrites", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		svc, _, sessDir := newCompactFixtureService(t, "compact-rogue-write")
		sess, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo, ProfileID: "fixture-acp"})
		if err != nil {
			t.Fatal(err)
		}
		started, err := svc.StartTributary(ctx, StartTributaryRequest{
			SessionID:      sess.Session.ID,
			Title:          "rogue compact",
			Brief:          "write-initial",
			WorkerProfile:  "fixture-acp",
			SkipAutoVerify: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		sid, tid := sess.Session.ID, started.View.Tributary.ID
		wt := started.View.Tributary.WorktreePath
		tribDir := filepath.Join(sessDir, sid, tributariesDirName, tid)
		seedStrictTributaryCharter(t, svc, sid, tid, started.View.Tributary.CurrentAttemptID, []string{"src"})

		cmpRes, err := svc.CompactSessionLane(ctx, CompactSessionLaneRequest{SessionID: sid, LaneID: tid})
		if err != nil {
			t.Fatalf("compact failed: %v", err)
		}
		if cmpRes.Compaction.DeniedWrites < 2 {
			t.Fatalf("expected DeniedWrites>=2 during rogue compact, got %+v", cmpRes.Compaction)
		}
		if _, statErr := os.Stat(filepath.Join(wt, "src", "rogue.txt")); !os.IsNotExist(statErr) {
			t.Fatalf("rogue.txt must not be created during compact")
		}
		decisions, _ := loadGuardDecisions(tribDir, 50)
		if len(decisions) < 2 {
			t.Fatalf("expected guard deny audit logs during compact, got %+v", decisions)
		}
	})
}

func TestCompact_PreservesAttemptApprovalAndAcceptanceGate(t *testing.T) {
	runParallel(t)
	ctx := context.Background()
	repo, _ := makeGitRepoFixture(t)
	svc, _, sessDir := newCompactFixtureService(t, "full")

	sess, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo, ProfileID: "fixture-acp"})
	if err != nil {
		t.Fatal(err)
	}
	started, err := svc.StartTributary(ctx, StartTributaryRequest{
		SessionID:      sess.Session.ID,
		Title:          "continuity",
		Brief:          "write-initial",
		WorkerProfile:  "fixture-acp",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sid, tid := sess.Session.ID, started.View.Tributary.ID
	tribDir := filepath.Join(sessDir, sid, tributariesDirName, tid)
	sha1 := started.View.Tributary.LatestCommitSHA
	if sha1 == "" {
		t.Fatal("expected initial candidate SHA1")
	}

	// 建立验收规约（1 条人工项）并完成核验 + 人工确认。
	if _, err := svc.ConfirmAcceptanceSpec(ConfirmAcceptanceSpecRequest{
		SessionID:   sid,
		TributaryID: tid,
		Criteria: []workflow.CriterionSpec{{
			ID:       "c-manual",
			Title:    "manual check",
			Kind:     workflow.CriterionKindManual,
			Required: true,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.VerifyTributaryAcceptance(ctx, VerifyTributaryAcceptanceRequest{SessionID: sid, TributaryID: tid}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmManualCriterion(ConfirmManualCriterionRequest{
		SessionID:    sid,
		TributaryID:  tid,
		CriterionID:  "c-manual",
		CandidateSHA: sha1,
		SpecVersion:  1,
		Note:         "approved before compact",
	}); err != nil {
		t.Fatal(err)
	}

	beforeView, err := svc.InspectTributary(sid, tid)
	if err != nil {
		t.Fatal(err)
	}
	beforeCP, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(beforeCP.ApprovalBindings) != 1 {
		t.Fatalf("expected 1 ApprovalBinding before compact, got %+v", beforeCP.ApprovalBindings)
	}

	// 执行 /compact：所有权威状态与 ApprovalBindings 必须完全不变。
	cmpRes, err := svc.CompactSessionLane(ctx, CompactSessionLaneRequest{SessionID: sid, LaneID: tid})
	if err != nil {
		t.Fatalf("compact failed: %v", err)
	}
	if cmpRes.Compaction.Outcome != workflow.CompactionOutcomeCompleted {
		t.Fatalf("unexpected outcome: %+v", cmpRes.Compaction)
	}
	afterView, err := svc.InspectTributary(sid, tid)
	if err != nil {
		t.Fatal(err)
	}
	afterCP, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		t.Fatal(err)
	}
	if afterView.Tributary.CurrentAttemptID != beforeView.Tributary.CurrentAttemptID ||
		afterView.Tributary.LatestCommitSHA != beforeView.Tributary.LatestCommitSHA ||
		afterView.Tributary.TurnCount != beforeView.Tributary.TurnCount ||
		afterView.Tributary.NoEdit != beforeView.Tributary.NoEdit ||
		afterView.Tributary.ConfluenceTier != beforeView.Tributary.ConfluenceTier ||
		afterView.Tributary.VerifyPassed != beforeView.Tributary.VerifyPassed ||
		afterView.Tributary.Summary != beforeView.Tributary.Summary {
		t.Fatalf("compact mutated authoritative tributary fields:\nbefore=%+v\nafter=%+v", beforeView.Tributary, afterView.Tributary)
	}
	if afterCP.AttemptID != beforeCP.AttemptID || len(afterCP.ApprovalBindings) != 1 || afterCP.ApprovalBindings[0] != beforeCP.ApprovalBindings[0] {
		t.Fatalf("compact mutated checkpoint/ApprovalBindings:\nbefore=%+v\nafter=%+v", beforeCP, afterCP)
	}

	// 重验 SHA1 仍自动保留人工确认（零额外人工审批）。
	reverified, err := svc.VerifyTributaryAcceptance(ctx, VerifyTributaryAcceptanceRequest{SessionID: sid, TributaryID: tid})
	if err != nil || !reverified.AllRequiredPassed {
		t.Fatalf("expected SHA1 verification to retain manual approval after compact, got view=%+v err=%v", reverified, err)
	}

	// 压缩后产生新提交 SHA2，旧 SHA1 验收证据不得冒充 SHA2，汇流闸门必须阻断。
	t2, err := svc.SendTributaryMessage(ctx, SendTributaryMessageRequest{
		SessionID:      sid,
		TributaryID:    tid,
		Message:        "write-second-candidate",
		SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if t2.View.Tributary.LatestCommitSHA == sha1 || t2.View.Tributary.VerifyPassed {
		t.Fatalf("expected new candidate SHA2 without stale verify pass, got %+v", t2.View.Tributary)
	}
	_, absorbErr := svc.AbsorbTributaryToMain(sid, tid)
	var ae *AppError
	if !errors.As(absorbErr, &ae) || ae.Code != "stale_gate" {
		t.Fatalf("expected stale_gate blocking absorb of unverified SHA2, got %v", absorbErr)
	}
}

func TestCompact_OutcomesAndFailClosedGuard(t *testing.T) {
	runParallel(t)
	ctx := context.Background()

	cases := []struct {
		name        string
		mode        string
		wantOutcome workflow.CompactionOutcome
		wantDrifted bool
	}{
		{"unsupported acp without compact cmd", "no-compact-cmd", workflow.CompactionOutcomeUnsupported, false},
		{"refused", "refusal", workflow.CompactionOutcomeRefused, false},
		{"unverifiable unclosed in_progress", "unclosed", workflow.CompactionOutcomeUnverifiable, false},
		{"unverifiable protocol failed", "proto-failed", workflow.CompactionOutcomeUnverifiable, false},
		{"unverifiable unknown status", "proto-unknown", workflow.CompactionOutcomeUnverifiable, false},
		{"unverifiable out-of-band drift", "compact-drift", workflow.CompactionOutcomeUnverifiable, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, _ := makeGitRepoFixture(t)
			svc, _, _ := newCompactFixtureService(t, tc.mode)
			sess, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo, ProfileID: "fixture-acp"})
			if err != nil {
				t.Fatal(err)
			}
			started, err := svc.StartTributary(ctx, StartTributaryRequest{
				SessionID:      sess.Session.ID,
				Title:          tc.name,
				Brief:          "write-initial",
				WorkerProfile:  "fixture-acp",
				SkipAutoVerify: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			before := started.View.Tributary
			res, cmpErr := svc.CompactSessionLane(ctx, CompactSessionLaneRequest{
				SessionID: sess.Session.ID,
				LaneID:    before.ID,
			})
			if cmpErr == nil {
				t.Fatalf("expected non-nil error for outcome %s", tc.wantOutcome)
			}
			if res.Compaction.Outcome != tc.wantOutcome {
				t.Fatalf("got outcome=%s want=%s (reason=%s)", res.Compaction.Outcome, tc.wantOutcome, res.Compaction.Reason)
			}
			if res.Compaction.WorktreeDrifted != tc.wantDrifted {
				t.Fatalf("got WorktreeDrifted=%v want=%v", res.Compaction.WorktreeDrifted, tc.wantDrifted)
			}
			after, err := svc.InspectTributary(sess.Session.ID, before.ID)
			if err != nil {
				t.Fatal(err)
			}
			if after.Tributary.LatestCommitSHA != before.LatestCommitSHA || after.Tributary.CurrentAttemptID != before.CurrentAttemptID || after.Tributary.TurnCount != before.TurnCount {
				t.Fatalf("non-success compact mutated authoritative tributary state: before=%+v after=%+v", before, after.Tributary)
			}
		})
	}

	t.Run("cold async available_commands_update still detects compact", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		svc, _, _ := newCompactFixtureService(t, "async-cmds")
		sess, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo, ProfileID: "fixture-acp"})
		if err != nil {
			t.Fatal(err)
		}
		res, cmpErr := svc.CompactSessionLane(ctx, CompactSessionLaneRequest{SessionID: sess.Session.ID, LaneID: "main"})
		if cmpErr != nil || res.Compaction.Outcome != workflow.CompactionOutcomeCompleted {
			t.Fatalf("expected async-cmds cold compact to succeed, got res=%+v err=%v", res.Compaction, cmpErr)
		}
	})

	t.Run("unsupported cli zero subprocess", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		svc, _, _ := newCompactFixtureService(t, "full")
		sess, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo, ProfileID: "fixture-cli"})
		if err != nil {
			t.Fatal(err)
		}
		res, cmpErr := svc.CompactSessionLane(ctx, CompactSessionLaneRequest{SessionID: sess.Session.ID, LaneID: "main"})
		if cmpErr == nil || res.Compaction.Outcome != workflow.CompactionOutcomeUnsupported {
			t.Fatalf("expected CLI unsupported with zero spawn, got res=%+v err=%v", res, cmpErr)
		}
	})

	t.Run("cancelled mid-compact releases lock and preserves state", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		svc, _, _ := newCompactFixtureService(t, "cancel-wait")
		sess, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo, ProfileID: "fixture-acp"})
		if err != nil {
			t.Fatal(err)
		}
		started, err := svc.StartTributary(ctx, StartTributaryRequest{
			SessionID:      sess.Session.ID,
			Title:          "cancel compact",
			Brief:          "write-initial",
			WorkerProfile:  "fixture-acp",
			SkipAutoVerify: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		before := started.View.Tributary
		cctx, cancel := context.WithTimeout(ctx, 120*time.Millisecond)
		defer cancel()
		res, cmpErr := svc.CompactSessionLane(cctx, CompactSessionLaneRequest{SessionID: sess.Session.ID, LaneID: before.ID})
		if cmpErr == nil || res.Compaction.Outcome != workflow.CompactionOutcomeCancelled {
			t.Fatalf("expected cancelled outcome, got res=%+v err=%v", res, cmpErr)
		}
		after, err := svc.InspectTributary(sess.Session.ID, before.ID)
		if err != nil || after.Tributary.CurrentAttemptID != before.CurrentAttemptID || after.Tributary.LatestCommitSHA != before.LatestCommitSHA {
			t.Fatalf("cancelled compact mutated tributary state: before=%+v after=%+v err=%v", before, after.Tributary, err)
		}
	})

	t.Run("paused and corrupt guard fail-closed on compact and follow-up", func(t *testing.T) {
		repo, _ := makeGitRepoFixture(t)
		svc, _, sessDir := newCompactFixtureService(t, "full")
		sess, err := svc.CreateSession(ctx, CreateSessionRequest{Repo: repo, ProfileID: "fixture-acp"})
		if err != nil {
			t.Fatal(err)
		}
		started, err := svc.StartTributary(ctx, StartTributaryRequest{
			SessionID:      sess.Session.ID,
			Title:          "guard fail closed",
			Brief:          "write-initial",
			WorkerProfile:  "fixture-acp",
			SkipAutoVerify: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		sid, tid := sess.Session.ID, started.View.Tributary.ID
		tribDir := filepath.Join(sessDir, sid, tributariesDirName, tid)
		seedStrictTributaryCharter(t, svc, sid, tid, started.View.Tributary.CurrentAttemptID, []string{"src"})
		if err := svc.RecordGuardPause(ctx, sid, tid, "simulated health failure"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CompactSessionLane(ctx, CompactSessionLaneRequest{SessionID: sid, LaneID: tid}); err == nil {
			t.Fatal("expected paused guard to reject /compact")
		}
		if _, err := svc.SendTributaryMessage(ctx, SendTributaryMessageRequest{SessionID: sid, TributaryID: tid, Message: "ping", SkipAutoVerify: true}); err == nil {
			t.Fatal("expected paused guard to reject follow-up turn")
		}
		if err := os.WriteFile(guardStatePath(tribDir), []byte(`{"schema_version":99}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CompactSessionLane(ctx, CompactSessionLaneRequest{SessionID: sid, LaneID: tid}); err == nil {
			t.Fatal("expected corrupt/incompatible guard schema to reject /compact")
		}
	})
}
