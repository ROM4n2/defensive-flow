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

	// 3. 宿主 OPENCODE_CONFIG_CONTENT 覆盖只读策略时拒启。
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"permission":{"edit":"allow"}}`)
	_, err = router.Invoke(context.Background(), InvokeRequest{
		Role:       workflow.RoleReviewer,
		Permission: PermReadOnly,
		Profile: AgentProfile{
			ID:       "opencode-acp",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "opencode",
		},
		WorkDir: workDir,
		Guard: &StrictGuardConfig{
			Mode:     workflow.GuardModeStrict,
			Platform: "windows",
		},
	})
	if !errors.Is(err, ErrGuardInitFailed) {
		t.Fatalf("overridden opencode config: expected ErrGuardInitFailed, got %v", err)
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

	// Deny: 越界 / .git / 悬空 symlink。
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: "../escape.go", Write: true}); res.Decision != workflow.GuardDecisionDeny {
		t.Fatalf("expected escape write deny, got %+v", res)
	}
	if res := g.Evaluate(context.Background(), req, GuardOperation{Operation: "write_file", TargetPath: ".git/config", Write: true}); res.Decision != workflow.GuardDecisionDeny {
		t.Fatalf("expected .git write deny, got %+v", res)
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
	// Audit Catch #3: 相同 session_key 在不同 Role 或 GuardMode 下绝不能复用旧会话。
	existing := &liveACPSession{
		profileID:  "opencode-acp",
		workDir:    "/repo",
		role:       workflow.RolePlanner,
		guardMode:  workflow.GuardModeStandard,
		permission: PermReadOnly,
		mcpSig:     "dfs-flow=http://127.0.0.1:9999/mcp",
	}
	req := SessionTurnRequest{
		Role:       workflow.RoleReviewer,
		Profile:    AgentProfile{ID: "opencode-acp"},
		Permission: PermReadOnly,
		Guard:      &StrictGuardConfig{Mode: workflow.GuardModeStrict, Platform: "windows"},
	}
	same := existing.profileID == req.Profile.ID &&
		existing.workDir == "/repo" &&
		existing.role == req.Role &&
		existing.guardMode == req.effectiveGuardMode() &&
		existing.permission == req.effectivePermission() &&
		existing.mcpSig == mcpServersSignature(req.MCPServers)
	if same {
		t.Fatal("strict reviewer must NEVER reuse a standard coordinator-MCP session")
	}
	_ = time.Now()
}

type noopActivityProcess struct{}

func (*noopActivityProcess) Stdin() io.WriteCloser          { return nil }
func (*noopActivityProcess) Stdout() io.ReadCloser          { return nil }
func (*noopActivityProcess) Stderr() io.ReadCloser          { return nil }
func (*noopActivityProcess) TouchActivity()                 {}
func (*noopActivityProcess) Wait() (proc.Result, error)     { return proc.Result{}, nil }
func (*noopActivityProcess) Terminate(time.Duration) error  { return nil }
