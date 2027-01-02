package executor

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestValidateProfileProtocolDriverConsistency(t *testing.T) {
	allRoles := []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer}

	validCases := []AgentProfile{
		{ID: "my-acp", Label: "My ACP", Protocol: ProtocolACP, Driver: "acp", Command: "my-agent", Args: []string{"--acp"}, Roles: allRoles},
		{ID: "my-codex", Label: "Codex", Protocol: ProtocolCLI, Driver: "codex", Command: "codex", Roles: allRoles},
		{ID: "my-claude", Label: "Claude", Protocol: ProtocolCLI, Driver: "claude", Command: "claude", Roles: allRoles},
		{ID: "my-tmpl", Label: "Template", Protocol: ProtocolCLI, Driver: "cli-template", Command: "custom", Roles: allRoles},
	}
	for _, p := range validCases {
		if err := ValidateProfile(p); err != nil {
			t.Errorf("ValidateProfile(%s) unexpected error: %v", p.ID, err)
		}
	}

	invalidCases := []struct {
		name    string
		profile AgentProfile
		wantSub string
	}{
		{
			name:    "acp_with_codex_driver",
			profile: AgentProfile{ID: "bad-1", Protocol: ProtocolACP, Driver: "codex", Command: "codex", Roles: allRoles},
			wantSub: "驱动必须为 acp",
		},
		{
			name:    "acp_with_claude_driver",
			profile: AgentProfile{ID: "bad-2", Protocol: ProtocolACP, Driver: "claude", Command: "claude", Roles: allRoles},
			wantSub: "驱动必须为 acp",
		},
		{
			name:    "acp_with_cli_template_driver",
			profile: AgentProfile{ID: "bad-3", Protocol: ProtocolACP, Driver: "cli-template", Command: "custom", Roles: allRoles},
			wantSub: "驱动必须为 acp",
		},
		{
			name:    "cli_with_acp_driver",
			profile: AgentProfile{ID: "bad-4", Protocol: ProtocolCLI, Driver: "acp", Command: "custom", Roles: allRoles},
			wantSub: "驱动不能为 acp",
		},
		{
			name:    "invalid_id",
			profile: AgentProfile{ID: "Bad_ID", Protocol: ProtocolACP, Driver: "acp", Command: "custom", Roles: allRoles},
			wantSub: "格式无效",
		},
		{
			name:    "invalid_protocol",
			profile: AgentProfile{ID: "bad-proto", Protocol: Protocol("grpc"), Driver: "acp", Command: "custom", Roles: allRoles},
			wantSub: "协议",
		},
		{
			name:    "empty_command",
			profile: AgentProfile{ID: "bad-cmd", Protocol: ProtocolACP, Driver: "acp", Command: "   ", Roles: allRoles},
			wantSub: "不能为空",
		},
		{
			name:    "unsupported_driver",
			profile: AgentProfile{ID: "bad-drv", Protocol: ProtocolCLI, Driver: "unknown", Command: "custom", Roles: allRoles},
			wantSub: "不受支持",
		},
		{
			name:    "empty_roles",
			profile: AgentProfile{ID: "bad-role-empty", Protocol: ProtocolACP, Driver: "acp", Command: "custom"},
			wantSub: "至少需要选择",
		},
		{
			name:    "invalid_role",
			profile: AgentProfile{ID: "bad-role", Protocol: ProtocolACP, Driver: "acp", Command: "custom", Roles: []workflow.Role{workflow.Role("admin")}},
			wantSub: "无效角色",
		},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateProfile(tc.profile)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestBuiltinCatalogOpenCodeLabelAndInstallHints(t *testing.T) {
	var foundOpenCode bool
	for _, p := range DefaultProfiles() {
		if p.ID == "opencode-acp" {
			foundOpenCode = true
			if p.Label != "OpenCode (ACP)" {
				t.Fatalf("expected opencode-acp label 'OpenCode (ACP)', got %q", p.Label)
			}
			if strings.Contains(p.Label, "--pure") {
				t.Fatalf("opencode-acp label must not contain --pure: %q", p.Label)
			}
		}
	}
	if !foundOpenCode {
		t.Fatal("opencode-acp missing from DefaultProfiles")
	}

	cmd, docs := BuiltinInstallHint("codex-acp")
	if !strings.Contains(cmd, "@agentclientprotocol/codex-acp") || !strings.HasPrefix(docs, "https://") {
		t.Fatalf("unexpected codex-acp install hint: cmd=%q docs=%q", cmd, docs)
	}
	for _, id := range []string{"opencode-acp", "codex-cli", "claude-cli", "claude-agent-acp"} {
		_, url := BuiltinInstallHint(id)
		if !strings.HasPrefix(url, "https://") {
			t.Fatalf("expected docs URL for %s, got %q", id, url)
		}
	}
	if c, u := BuiltinInstallHint("unknown-custom"); c != "" || u != "" {
		t.Fatalf("expected empty hint for unknown id, got cmd=%q docs=%q", c, u)
	}
}

func TestProfileRegistryTestConnectionBoundedAndRedacted(t *testing.T) {
	dir := t.TempDir()
	bin := writeFakeBinary(t, dir, "my-acp", "v1")
	secretVal := strings.Join([]string{"sk", "demo", "token", "9876543210abcdef"}, "-")

	reg := NewProfileRegistry(
		AgentProfile{
			ID:       "my-acp",
			Label:    "My ACP",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  bin,
			Args:     []string{"acp", "--pure"},
			Env:      map[string]string{"API_TOKEN": secretVal},
			Roles:    []workflow.Role{workflow.RolePlanner},
		},
		AgentProfile{
			ID:       "missing-acp",
			Label:    "Missing ACP",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  filepath.Join(dir, "does-not-exist"),
			Roles:    []workflow.Role{workflow.RolePlanner},
		},
	)

	// 缺失二进制不启动子进程，直接返回未安装。
	neverRunner := &fakeProbeRunner{handler: func(_ context.Context, _ proc.Spec) (proc.Result, error) {
		t.Fatal("missing binary must not spawn subprocess")
		return proc.Result{}, nil
	}}
	missingRes, err := reg.TestConnection(t.Context(), "missing-acp", ProbeOptions{Runner: neverRunner})
	if err != nil {
		t.Fatalf("TestConnection missing failed: %v", err)
	}
	if missingRes.Available || missingRes.Diagnostic == nil || missingRes.Diagnostic.State != ReadinessNotInstalled {
		t.Fatalf("unexpected missing result: %+v", missingRes)
	}

	// ACP 仅传递 --version，绝不传递 acp/--pure 启动守护进程。
	var gotArgs []string
	okRunner := &fakeProbeRunner{handler: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
		gotArgs = append([]string(nil), spec.Args...)
		_, _ = fmt.Fprintln(spec.Stdout, "my-acp 1.2.3\nextra line")
		return proc.Result{ExitCode: 0}, nil
	}}
	okRes, err := reg.TestConnection(t.Context(), "my-acp", ProbeOptions{Runner: okRunner, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatalf("TestConnection ok failed: %v", err)
	}
	if len(gotArgs) != 1 || gotArgs[0] != "--version" {
		t.Fatalf("expected only [--version], got %v", gotArgs)
	}
	if !okRes.Available || okRes.Diagnostic.State != ReadinessProbedReady || okRes.Diagnostic.Version != "my-acp 1.2.3" {
		t.Fatalf("unexpected ok result: %+v", okRes)
	}

	// 失败输出必须脱敏且不返回明文密钥。
	failRunner := &fakeProbeRunner{handler: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
		_, _ = fmt.Fprintf(spec.Stderr, "unsupported flag with %s", secretVal)
		return proc.Result{ExitCode: 2}, nil
	}}
	failRes, err := reg.TestConnection(t.Context(), "my-acp", ProbeOptions{Runner: failRunner})
	if err != nil {
		t.Fatalf("TestConnection fail returned unexpected err: %v", err)
	}
	if failRes.Diagnostic.State != ReadinessProbeError || !failRes.Available {
		t.Fatalf("unexpected fail state: %+v", failRes.Diagnostic)
	}
	combined := failRes.Error + " " + failRes.Diagnostic.ActionableReason
	if strings.Contains(combined, secretVal) || !strings.Contains(combined, proc.RedactedPlaceholder) {
		t.Fatalf("secret leak or missing redaction: %q", combined)
	}

	// 超时不毒化结果，且未知 ID 报错。
	timeoutRunner := &fakeProbeRunner{handler: func(_ context.Context, _ proc.Spec) (proc.Result, error) {
		return proc.Result{Fault: proc.FaultCeilingTimeout}, proc.ErrCeiling
	}}
	toRes, err := reg.TestConnection(t.Context(), "my-acp", ProbeOptions{Runner: timeoutRunner})
	if err != nil || toRes.Diagnostic.State != ReadinessProbeError || !strings.Contains(toRes.Diagnostic.ActionableReason, "超时") {
		t.Fatalf("unexpected timeout result: %+v err=%v", toRes, err)
	}
	if _, err := reg.TestConnection(t.Context(), "no-such-profile", ProbeOptions{Runner: okRunner}); err == nil {
		t.Fatal("expected error for unknown profile id")
	}
}
