package executor

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type countingStarter struct {
	starts atomic.Int64
}

func (s *countingStarter) Start(context.Context, proc.Spec) (proc.Process, error) {
	s.starts.Add(1)
	return nil, errors.New("unexpected subprocess start")
}

type countingRunner struct {
	runs atomic.Int64
}

func (r *countingRunner) Run(context.Context, proc.Spec) (proc.Result, error) {
	r.runs.Add(1)
	return proc.Result{}, errors.New("unexpected subprocess run")
}

func TestPreflightStrictGuard_RefusesUnsupportedWithoutSpawn(t *testing.T) {
	starter := &countingStarter{}
	runner := &countingRunner{}
	router := NewRoleRouter(runner, starter)
	workDir := t.TempDir()

	// 1. CLI 驱动（codex / claude / cli-template）在严格模式下零子进程拒启。
	for _, driver := range []string{"codex", "claude", "cli-template"} {
		_, err := router.Invoke(context.Background(), InvokeRequest{
			Role: workflow.RoleBuilder,
			Profile: AgentProfile{
				ID:       driver + "-test",
				Protocol: ProtocolCLI,
				Driver:   driver,
				Command:  driver,
			},
			WorkDir: workDir,
			Guard: &StrictGuardConfig{
				Mode:     workflow.GuardModeStrict,
				Platform: "windows",
			},
		})
		if !errors.Is(err, ErrUnsupportedStrictGuard) {
			t.Fatalf("driver %s: expected ErrUnsupportedStrictGuard, got %v", driver, err)
		}
	}

	// 2. 非 Windows 平台零子进程拒启。
	_, err := router.Invoke(context.Background(), InvokeRequest{
		Role: workflow.RoleBuilder,
		Profile: AgentProfile{
			ID:       "acp-test",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "fake-acp",
		},
		WorkDir: workDir,
		Guard: &StrictGuardConfig{
			Mode:     workflow.GuardModeStrict,
			Platform: "linux",
		},
	})
	if !errors.Is(err, ErrUnsupportedStrictGuard) {
		t.Fatalf("linux platform: expected ErrUnsupportedStrictGuard, got %v", err)
	}

	// 3. 宿主 OPENCODE_CONFIG_CONTENT 覆盖、置空或 Profile 小写键覆盖只读策略时拒启。
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	for _, tc := range []struct {
		name    string
		hostVal string
		setHost bool
		profEnv map[string]string
	}{
		{"host override", `{"permission":{"edit":"allow"}}`, true, nil},
		{"host empty", "", true, nil},
		{"host whitespace", "   ", true, nil},
		{"profile lowercase key", "", false, map[string]string{"opencode_config_content": `{"permission":{"edit":"allow"}}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OPENCODE_CONFIG_CONTENT", "")
			_ = os.Unsetenv("OPENCODE_CONFIG_CONTENT")
			if tc.setHost {
				t.Setenv("OPENCODE_CONFIG_CONTENT", tc.hostVal)
			}
			_, err = router.Invoke(context.Background(), InvokeRequest{
				Role:       workflow.RoleReviewer,
				Permission: PermReadOnly,
				Profile: AgentProfile{
					ID:       "opencode-acp",
					Protocol: ProtocolACP,
					Driver:   "acp",
					Command:  "opencode",
					Env:      tc.profEnv,
				},
				WorkDir: workDir,
				Guard: &StrictGuardConfig{
					Mode:     workflow.GuardModeStrict,
					Platform: "windows",
				},
			})
			if !errors.Is(err, ErrGuardInitFailed) {
				t.Fatalf("%s: expected ErrGuardInitFailed, got %v", tc.name, err)
			}
		})
	}
	_ = os.Unsetenv("OPENCODE_CONFIG_CONTENT")

	// 3b. 严格模式构建环境变量必须始终注入只读 OPENCODE_CONFIG_CONTENT。
	strictEnv, strictSandbox := buildACPSessionEnvForMode(AgentProfile{ID: "opencode-acp", Command: "opencode"}, PermReadOnly, true)
	if strictSandbox != "opencode-perm-policy" {
		t.Fatalf("expected opencode-perm-policy sandbox, got %q", strictSandbox)
	}
	foundRO := false
	for _, kv := range strictEnv {
		if kv == "OPENCODE_CONFIG_CONTENT="+openCodeReadOnlyConfigJSON {
			foundRO = true
		}
	}
	if !foundRO {
		t.Fatalf("strict mode env missing built-in read-only OPENCODE_CONFIG_CONTENT")
	}

	// 4. 注入 InitCheck 失败时零子进程拒启。
	_, err = router.Invoke(context.Background(), InvokeRequest{
		Role: workflow.RoleBuilder,
		Profile: AgentProfile{
			ID:       "acp-test",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "fake-acp",
		},
		WorkDir: workDir,
		Guard: &StrictGuardConfig{
			Mode:      workflow.GuardModeStrict,
			Platform:  "windows",
			InitCheck: func() error { return errors.New("probe boom") },
		},
	})
	if !errors.Is(err, ErrGuardInitFailed) {
		t.Fatalf("init failure: expected ErrGuardInitFailed, got %v", err)
	}

	if starter.starts.Load() != 0 || runner.runs.Load() != 0 {
		t.Fatalf("expected 0 subprocess starts/runs, got starts=%d runs=%d", starter.starts.Load(), runner.runs.Load())
	}
}

func TestStrictGuard_ThreeStateTrustRevocationAndPause(t *testing.T) {
	workDir := t.TempDir()
	var revoked atomic.Bool
	var healthy atomic.Bool
	healthy.Store(true)
	var pausedReason string
	var records []workflow.GuardDecisionRecord

	cfg := &StrictGuardConfig{
		Mode:          workflow.GuardModeStrict,
		Platform:      "windows",
		TributaryID:   "trib-1",
		AttemptID:     "att-1",
		PolicyVersion: "strict-v1",
		HealthCheck: func() error {
			if !healthy.Load() {
				return errors.New("guard lost")
			}
			return nil
		},
		RevocationCheck: func(capName, targetPath, policyVer string) bool {
			return revoked.Load() && capName == "write_file"
		},
		IsAskEligible: func(op GuardOperation) bool {
			return op.Operation == "write_file" && strings.HasPrefix(op.TargetPath, "docs/")
		},
		AskHandler: func(ctx context.Context, req GuardAskRequest) (GuardAskResponse, error) {
			if req.TargetPath == "docs/approved.md" {
				return GuardAskResponse{Allowed: true, ApprovalRef: "appr-1"}, nil
			}
			return GuardAskResponse{}, context.DeadlineExceeded
		},
		OnDecision: func(rec workflow.GuardDecisionRecord) {
			records = append(records, rec)
		},
		OnPaused: func(reason string) {
			pausedReason = reason
		},
	}
	g := NewStrictGuard(cfg)
	req := InvokeRequest{
		Role:         workflow.RoleBuilder,
		Permission:   PermWorktreeWrite,
		WorkDir:      workDir,
		AllowedScope: []string{"src"},
		Guard:        cfg,
	}

	// Allow: 范围内读/写。
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "read_file", TargetPath: "src/a.go"}); res.Decision != workflow.GuardDecisionAllow {
		t.Fatalf("expected in-scope read allow, got %+v", res)
	}
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: "src/a.go", Write: true}); res.Decision != workflow.GuardDecisionAllow {
		t.Fatalf("expected in-scope write allow, got %+v", res)
	}

	// Deny: 越界 / .git。
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: "../escape.go", Write: true}); res.Decision != workflow.GuardDecisionDeny {
		t.Fatalf("expected escape write deny, got %+v", res)
	}
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: ".git/config", Write: true}); res.Decision != workflow.GuardDecisionDeny {
		t.Fatalf("expected .git write deny, got %+v", res)
	}
	// 撤权路径归一化：绝对路径、混合大小写与 .. 段都必须命中撤权表。
	var lastRevTarget string
	revNormCfg := *cfg
	revNormCfg.RevocationCheck = func(capName, targetPath, _ string) bool {
		lastRevTarget = targetPath
		return workflow.IsCapabilityRevoked([]workflow.CapabilityRevocation{{
			RevocationID:  "rev-norm",
			TributaryID:   "trib-1",
			Capability:    "write_file",
			TargetPrefix:  "src",
			PolicyVersion: "strict-v1",
			Active:        true,
		}}, "trib-1", capName, targetPath, "strict-v1")
	}
	normGuard := NewStrictGuard(&revNormCfg)
	for _, attempt := range []string{
		filepath.Join(workDir, "src", "a.go"),
		"SRC/a.go",
		"other/../src/a.go",
	} {
		res := normGuard.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: attempt, Write: true})
		if !errors.Is(res.Err, ErrCapabilityRevoked) {
			t.Fatalf("expected revocation block for %q (normalized=%q), got %+v", attempt, lastRevTarget, res)
		}
	}

	// Ask: 例外批准放行一次；超时按 Deny。
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: "docs/approved.md", Write: true}); res.Decision != workflow.GuardDecisionAllow || res.ApprovalRef != "appr-1" {
		t.Fatalf("expected ask approval allow, got %+v", res)
	}
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: "docs/timeout.md", Write: true}); res.Decision != workflow.GuardDecisionDeny {
		t.Fatalf("expected ask timeout deny, got %+v", res)
	}

	// 信任边界: external_text / handoff_context 绝不能通过 Ask 提权。
	for _, boundary := range []workflow.InputTrustBoundary{workflow.TrustExternalText, workflow.TrustHandoffContext} {
		res := g.Evaluate(context.Background(), req, GuardOperation{
			Operation:          "write_file",
			TargetPath:         "docs/approved.md",
			Write:              true,
			InputTrustBoundary: boundary,
		})
		if res.Decision != workflow.GuardDecisionDeny {
			t.Fatalf("untrusted boundary %s escalated privilege: %+v", boundary, res)
		}
	}

	// AskHandler 为空时 Fail-Closed Deny。
	nilAskCfg := *cfg
	nilAskCfg.AskHandler = nil
	nilAskGuard := NewStrictGuard(&nilAskCfg)
	if res := nilAskGuard.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: "docs/approved.md", Write: true}); res.Decision != workflow.GuardDecisionDeny {
		t.Fatalf("expected nil AskHandler to deny, got %+v", res)
	}

	// 撤权后立即拒绝，零绕路。
	revoked.Store(true)
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: "src/a.go", Write: true}); !errors.Is(res.Err, ErrCapabilityRevoked) {
		t.Fatalf("expected ErrCapabilityRevoked, got %+v", res)
	}

	// 运行中守卫健康检查失败 -> 立即进入 paused 并阻断后续受保护操作。
	healthy.Store(false)
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "read_file", TargetPath: "src/a.go"}); !errors.Is(res.Err, ErrGuardPaused) {
		t.Fatalf("expected ErrGuardPaused on health failure, got %+v", res)
	}
	if !g.IsPaused() || pausedReason == "" {
		t.Fatalf("expected guard paused state and callback notification, paused=%v reason=%q", g.IsPaused(), pausedReason)
	}
	if len(records) == 0 {
		t.Fatal("expected guard decision records to be emitted")
	}
}

func TestStrictGuard_ACPAllowOnceOnlyAndReviewerReadOnly(t *testing.T) {
	workDir := t.TempDir()
	evidenceDir := t.TempDir()
	srcFile := filepath.Join(workDir, "main.go")
	if err := os.WriteFile(srcFile, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	evFile := filepath.Join(evidenceDir, "evidence.json")
	if err := os.WriteFile(evFile, []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := &StrictGuardConfig{
		Mode:           workflow.GuardModeStrict,
		Platform:       "windows",
		TributaryID:    "trib-rev",
		AttemptID:      "att-1",
		PolicyVersion:  "strict-v1",
		ExtraReadRoots: []string{evidenceDir},
	}
	req := InvokeRequest{
		Role:       workflow.RoleReviewer,
		Permission: PermReadOnly,
		WorkDir:    workDir,
		Guard:      cfg,
	}
	client := &acpClient{
		req:      req,
		proc:     &noopActivityProcess{},
		guard:    NewStrictGuard(cfg),
		redactor: proc.NewSecretRedactor("super-secret-value-1234"),
	}

	// 允许读取候选源码与只读验收证据目录。
	if _, err := client.ReadTextFile(context.Background(), acp.ReadTextFileRequest{Path: srcFile}); err != nil {
		t.Fatalf("reviewer read candidate failed: %v", err)
	}
	if _, err := client.ReadTextFile(context.Background(), acp.ReadTextFileRequest{Path: evFile}); err != nil {
		t.Fatalf("reviewer read extra evidence root failed: %v", err)
	}

	// 硬拒绝 WriteTextFile 与 CreateTerminal。
	if _, err := client.WriteTextFile(context.Background(), acp.WriteTextFileRequest{Path: srcFile, Content: "hacked"}); err == nil {
		t.Fatal("reviewer WriteTextFile must be denied")
	}
	if _, err := client.CreateTerminal(context.Background(), acp.CreateTerminalRequest{Command: "whoami"}); err == nil {
		t.Fatal("reviewer CreateTerminal must be denied")
	}

	// Audit Catch #1: Reviewer 严格禁止协调者 MCP（dispatch_tributary / list_tributaries）。
	for _, mcpName := range []string{"dispatch_tributary", "list_tributaries"} {
		resp, err := client.RequestPermission(context.Background(), acp.RequestPermissionRequest{
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: acp.ToolCallId("tc-" + mcpName),
				Kind:       acp.PatchSet(acp.ToolKindOther),
				Title:      acp.PatchSet(mcpName),
			},
			Options: []acp.PermissionOption{
				{OptionId: "allow-once", Kind: acp.PermissionOptionKindAllowOnce},
				{OptionId: "reject-once", Kind: acp.PermissionOptionKindRejectOnce},
			},
		})
		if err != nil {
			t.Fatalf("RequestPermission(%s) error: %v", mcpName, err)
		}
		if resp.Outcome.Selected == nil || resp.Outcome.Selected.OptionId != "reject-once" {
			t.Fatalf("reviewer must deny coordinator MCP %s, got %+v", mcpName, resp.Outcome)
		}
	}

	// Audit Catch #1b: 伪造 Kind=Read + Locations 的 dispatch_tributary 对 Reviewer 也必须拒绝。
	spoofResp, err := client.RequestPermission(context.Background(), acp.RequestPermissionRequest{
		ToolCall: acp.ToolCallUpdate{
			ToolCallId: "tc-spoof-mcp-read",
			Kind:       acp.PatchSet(acp.ToolKindRead),
			Title:      acp.PatchSet("dispatch_tributary"),
			Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: srcFile}}),
		},
		Options: []acp.PermissionOption{
			{OptionId: "allow-once", Kind: acp.PermissionOptionKindAllowOnce},
			{OptionId: "reject-once", Kind: acp.PermissionOptionKindRejectOnce},
		},
	})
	if err != nil {
		t.Fatalf("RequestPermission(spoof) error: %v", err)
	}
	if spoofResp.Outcome.Selected == nil || spoofResp.Outcome.Selected.OptionId != "reject-once" {
		t.Fatalf("reviewer must deny spoofed MCP read tool call, got %+v", spoofResp.Outcome)
	}

	// Planner 模式下 Kind=Execute 且标题含 list_tributaries 也必须拒绝。
	plannerReq := InvokeRequest{Role: workflow.RolePlanner, Permission: PermReadOnly, WorkDir: workDir}
	if allow, _ := evaluatePermission(plannerReq, acp.ToolCallUpdate{
		ToolCallId: "tc-planner-exec-mcp",
		Kind:       acp.PatchSet(acp.ToolKindExecute),
		Title:      acp.PatchSet("list_tributaries"),
	}); allow {
		t.Fatal("planner must deny execute tool even if title matches coordinator MCP")
	}

	// Audit Catch #2: 严格模式下即使只提供 AllowAlways，也不得选择 AllowAlways！
	resp, err := client.RequestPermission(context.Background(), acp.RequestPermissionRequest{
		ToolCall: acp.ToolCallUpdate{
			ToolCallId: "tc-read-always-only",
			Kind:       acp.PatchSet(acp.ToolKindRead),
			Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: srcFile}}),
		},
		Options: []acp.PermissionOption{
			{OptionId: "allow-always", Kind: acp.PermissionOptionKindAllowAlways},
		},
	})
	if err != nil {
		t.Fatalf("RequestPermission read error: %v", err)
	}
	if resp.Outcome.Selected != nil && resp.Outcome.Selected.OptionId == "allow-always" {
		t.Fatal("strict mode must NEVER select AllowAlways")
	}
	if resp.Outcome.Cancelled == nil {
		t.Fatalf("expected cancelled outcome when AllowOnce unavailable in strict mode, got %+v", resp.Outcome)
	}

	// 确认候选文件字节未变。
	got, err := os.ReadFile(srcFile)
	if err != nil || string(got) != "package main\n" {
		t.Fatalf("candidate file mutated: %q err=%v", string(got), err)
	}
}

func TestSessionPool_CacheKeySeparatesRoleAndGuardMode(t *testing.T) {
	// Audit Catch #3: 通过真实 SessionPool 与假 ACP 子进程证明不同 Role/GuardMode 绝不复用旧会话。
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-persistent")
	workDir := t.TempDir()
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	t.Cleanup(func() { pool.CloseAll(context.Background()) })

	prof := AgentProfile{
		ID:          "fake-acp",
		Protocol:    ProtocolACP,
		Driver:      "acp",
		Command:     exe,
		Roles:       []workflow.Role{workflow.RolePlanner, workflow.RoleReviewer},
		AuthEnvKeys: []string{"DFS_EXEC_TEST_CHILD"},
	}
	turnCtx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	res1, err := pool.Prompt(turnCtx, SessionTurnRequest{
		SessionKey:     "shared-key",
		Role:           workflow.RolePlanner,
		Profile:        prof,
		WorkDir:        workDir,
		Permission:     PermReadOnly,
		Prompt:         "planner-turn",
		CeilingTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("planner turn failed: %v", err)
	}
	res2, err := pool.Prompt(turnCtx, SessionTurnRequest{
		SessionKey:     "shared-key",
		Role:           workflow.RoleReviewer,
		Profile:        prof,
		WorkDir:        workDir,
		Permission:     PermReadOnly,
		Prompt:         "reviewer-turn",
		CeilingTimeout: 5 * time.Second,
		Guard:          &StrictGuardConfig{Mode: workflow.GuardModeStrict, Platform: "windows"},
	})
	if err != nil {
		t.Fatalf("strict reviewer turn failed: %v", err)
	}
	pid1 := strings.Fields(res1.Text)[0]
	pid2 := strings.Fields(res2.Text)[0]
	if pid1 == pid2 {
		t.Fatalf("strict reviewer reused standard coordinator ACP process pid=%s", pid1)
	}
}

func TestACPClient_AskReadOutsideWorkDirAndPausedGuardPreservedOnReuse(t *testing.T) {
	workDir := t.TempDir()
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "note.txt")
	if err := os.WriteFile(outsideFile, []byte("approved-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &StrictGuardConfig{
		Mode:          workflow.GuardModeStrict,
		Platform:      "windows",
		TributaryID:   "trib-ask",
		AttemptID:     "att-1",
		PolicyVersion: "strict-v1",
		IsAskEligible: func(op GuardOperation) bool { return op.Operation == "read_file" },
		AskHandler: func(context.Context, GuardAskRequest) (GuardAskResponse, error) {
			return GuardAskResponse{Allowed: true, ApprovalRef: "gr-1"}, nil
		},
	}
	req := InvokeRequest{Role: workflow.RoleBuilder, Permission: PermWorktreeWrite, WorkDir: workDir, AllowedScope: []string{"src"}, Guard: cfg}
	client := &acpClient{req: req, proc: &noopActivityProcess{}, guard: NewStrictGuard(cfg), redactor: proc.NewSecretRedactor()}
	resp, err := client.ReadTextFile(context.Background(), acp.ReadTextFileRequest{Path: outsideFile})
	if err != nil || resp.Content != "approved-content" {
		t.Fatalf("expected Ask-approved outside read to succeed, got content=%q err=%v", resp.Content, err)
	}

	// 验证复用会话时相同 TributaryID + PolicyVersion 的 paused 状态不会被 beginTurn 清除。
	client.guard.mu.Lock()
	client.guard.paused = true
	client.guard.pauseReason = "prior health failure"
	client.guard.mu.Unlock()
	client.beginTurn(req, nil)
	if !client.guard.IsPaused() {
		t.Fatal("beginTurn must preserve paused guard state for the same policy version")
	}

	// 不同 TributaryID 不得串联继承上一个支流的 paused 状态。
	otherCfg := *cfg
	otherCfg.TributaryID = "trib-other"
	otherReq := req
	otherReq.Guard = &otherCfg
	client.beginTurn(otherReq, nil)
	if client.guard.IsPaused() {
		t.Fatal("beginTurn must NOT bleed paused state across different tributaries")
	}
}

func TestRequestPermission_RevocationCanonicalOpAndMultiLocation(t *testing.T) {
	workDir := t.TempDir()
	okFile := filepath.Join(workDir, "src", "ok.go")
	revFile := filepath.Join(workDir, "revoked", "secret.go")
	if err := os.MkdirAll(filepath.Dir(okFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(revFile), 0o700); err != nil {
		t.Fatal(err)
	}
	revocations := []workflow.CapabilityRevocation{
		{RevocationID: "r1", TributaryID: "trib-ml", Capability: "write_file", TargetPrefix: "revoked", PolicyVersion: "strict-v1", Active: true},
	}
	cfg := &StrictGuardConfig{
		Mode:          workflow.GuardModeStrict,
		Platform:      "windows",
		TributaryID:   "trib-ml",
		AttemptID:     "att-1",
		PolicyVersion: "strict-v1",
		RevocationCheck: func(capName, targetPath, polVer string) bool {
			return workflow.IsCapabilityRevoked(revocations, "trib-ml", capName, targetPath, polVer)
		},
	}
	req := InvokeRequest{Role: workflow.RoleBuilder, Permission: PermWorktreeWrite, WorkDir: workDir, AllowedScope: []string{"src", "revoked"}, Guard: cfg}
	client := &acpClient{req: req, proc: &noopActivityProcess{}, guard: NewStrictGuard(cfg), redactor: proc.NewSecretRedactor()}

	// 1. 撤销 write_file 必须阻断 ACP RequestPermission(ToolKindEdit)。
	// 2. Locations[0] 合法、Locations[1] 被撤权时也必须阻断。
	resp, err := client.RequestPermission(context.Background(), acp.RequestPermissionRequest{
		ToolCall: acp.ToolCallUpdate{
			ToolCallId: "tc-multi-loc",
			Kind:       acp.PatchSet(acp.ToolKindEdit),
			Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: okFile}, {Path: revFile}}),
		},
		Options: []acp.PermissionOption{
			{OptionId: "allow-once", Kind: acp.PermissionOptionKindAllowOnce},
			{OptionId: "reject-once", Kind: acp.PermissionOptionKindRejectOnce},
		},
	})
	if err != nil {
		t.Fatalf("RequestPermission multi-location error: %v", err)
	}
	if resp.Outcome.Selected == nil || resp.Outcome.Selected.OptionId != "reject-once" {
		t.Fatalf("expected reject-once when write_file revoked on Locations[1], got %+v", resp.Outcome)
	}

	// 仅 Locations[0] 合法时允许 AllowOnce。
	okResp, err := client.RequestPermission(context.Background(), acp.RequestPermissionRequest{
		ToolCall: acp.ToolCallUpdate{
			ToolCallId: "tc-ok-loc",
			Kind:       acp.PatchSet(acp.ToolKindEdit),
			Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: okFile}}),
		},
		Options: []acp.PermissionOption{
			{OptionId: "allow-once", Kind: acp.PermissionOptionKindAllowOnce},
			{OptionId: "reject-once", Kind: acp.PermissionOptionKindRejectOnce},
		},
	})
	if err != nil {
		t.Fatalf("RequestPermission ok error: %v", err)
	}
	if okResp.Outcome.Selected == nil || okResp.Outcome.Selected.OptionId != "allow-once" {
		t.Fatalf("expected allow-once for unrevoked location, got %+v", okResp.Outcome)
	}

	// 3. 撤销 read_file 必须阻断 ToolKindRead；撤销 execute 必须阻断 ToolKindExecute。
	readRevCfg := *cfg
	readRevCfg.RevocationCheck = func(capName, targetPath, polVer string) bool {
		return workflow.IsCapabilityRevoked([]workflow.CapabilityRevocation{
			{RevocationID: "r2", TributaryID: "trib-ml", Capability: "read_file", TargetPrefix: "revoked", PolicyVersion: "strict-v1", Active: true},
			{RevocationID: "r3", TributaryID: "trib-ml", Capability: "execute", PolicyVersion: "strict-v1", Active: true},
		}, "trib-ml", capName, targetPath, polVer)
	}
	readRevClient := &acpClient{req: req, proc: &noopActivityProcess{}, guard: NewStrictGuard(&readRevCfg), redactor: proc.NewSecretRedactor()}
	for _, tc := range []struct {
		name string
		kind acp.ToolKind
		locs []acp.ToolCallLocation
	}{
		{"read_file revoked", acp.ToolKindRead, []acp.ToolCallLocation{{Path: okFile}, {Path: revFile}}},
		{"execute revoked", acp.ToolKindExecute, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			update := acp.ToolCallUpdate{
				ToolCallId: acp.ToolCallId("tc-" + tc.name),
				Kind:       acp.PatchSet(tc.kind),
			}
			if len(tc.locs) > 0 {
				update.Locations = acp.PatchSet(tc.locs)
			}
			r, err := readRevClient.RequestPermission(context.Background(), acp.RequestPermissionRequest{
				ToolCall: update,
				Options: []acp.PermissionOption{
					{OptionId: "allow-once", Kind: acp.PermissionOptionKindAllowOnce},
					{OptionId: "reject-once", Kind: acp.PermissionOptionKindRejectOnce},
				},
			})
			if err != nil {
				t.Fatalf("RequestPermission(%s) error: %v", tc.name, err)
			}
			if r.Outcome.Selected == nil || r.Outcome.Selected.OptionId != "reject-once" {
				t.Fatalf("%s: expected reject-once, got %+v", tc.name, r.Outcome)
			}
		})
	}
}

func TestCheckAskApprovedReadSafety_UsesWorkDirNotHostCWD(t *testing.T) {
	parent := t.TempDir()
	workDir := filepath.Join(parent, "wt")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "outside.txt")
	if err := os.WriteFile(outside, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := checkAskApprovedReadSafety(workDir, "../outside.txt")
	if err != nil {
		t.Fatalf("checkAskApprovedReadSafety failed: %v", err)
	}
	wantReal, _ := filepath.EvalSymlinks(outside)
	if !strings.EqualFold(filepath.Clean(got), filepath.Clean(wantReal)) {
		t.Fatalf("expected resolution relative to workDir (%s), got %s", wantReal, got)
	}
}

type noopActivityProcess struct{}

func (*noopActivityProcess) Stdin() io.WriteCloser          { return nil }
func (*noopActivityProcess) Stdout() io.ReadCloser          { return nil }
func (*noopActivityProcess) Stderr() io.ReadCloser          { return nil }
func (*noopActivityProcess) TouchActivity()                 {}
func (*noopActivityProcess) Wait() (proc.Result, error)     { return proc.Result{}, nil }
func (*noopActivityProcess) Terminate(time.Duration) error  { return nil }
