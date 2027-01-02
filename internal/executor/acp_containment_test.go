package executor

import (
	"context"
	"os"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestACPSessionSwitchesToPlanModeForReadOnlyAndAttachesHTTPMCP(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-mode-config")

	workDir := t.TempDir()
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	t.Cleanup(func() { pool.CloseAll(context.Background()) })

	prof := AgentProfile{
		ID:       "fake-acp",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  exe,
		Roles:    []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder},
	}

	roRes, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-ro",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "hello",
		MCPServers: []MCPServerEndpoint{
			{Name: "dfs-flow", URL: "http://127.0.0.1:12345/mcp", Headers: map[string]string{"Authorization": "Bearer secret"}},
		},
	})
	if err != nil {
		t.Fatalf("read-only turn failed: %v", err)
	}
	if !strings.Contains(roRes.Text, "mode=build mcp=1") {
		t.Fatalf("expected build mode (no rigid plan lock) and 1 HTTP MCP server, got %q", roRes.Text)
	}
	if roRes.Containment == nil || roRes.Containment.Mode != "acp-policy" || !roRes.Containment.MCPAttached {
		t.Fatalf("unexpected containment info: %+v", roRes.Containment)
	}

	// 未挂载 MCP 时仍应自动回退切换至 plan 只读模式。
	noMCPRes, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-ro-nomcp",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "hello",
	})
	if err != nil {
		t.Fatalf("read-only no-mcp turn failed: %v", err)
	}
	if !strings.Contains(noMCPRes.Text, "mode=plan mcp=0") {
		t.Fatalf("expected plan fallback without MCP, got %q", noMCPRes.Text)
	}

	// Builder 模式不应被切换为 plan。
	rwRes, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-rw",
		Role:       workflow.RoleBuilder,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermWorktreeWrite,
		Prompt:     "edit",
	})
	if err != nil {
		t.Fatalf("write turn failed: %v", err)
	}
	if !strings.Contains(rwRes.Text, "mode=build mcp=0") {
		t.Fatalf("expected build mode for builder, got %q", rwRes.Text)
	}
}

func TestACPSessionLegacySetSessionModeForReadOnly(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-mode-legacy")

	workDir := t.TempDir()
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	t.Cleanup(func() { pool.CloseAll(context.Background()) })

	prof := AgentProfile{
		ID:       "fake-acp",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  exe,
		Roles:    []workflow.Role{workflow.RolePlanner},
	}

	var lifecycleEvents []StreamEvent
	res, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-legacy",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "hello",
		// fake agent 未声明 mcpCapabilities.http，必须忽略并安全传空切片。
		MCPServers: []MCPServerEndpoint{{Name: "dfs-flow", URL: "http://127.0.0.1:9999/mcp", Headers: map[string]string{"Authorization": "Bearer super-secret-token"}}},
		OnEvent: func(ev StreamEvent) {
			if ev.Kind == StreamLifecycle {
				lifecycleEvents = append(lifecycleEvents, ev)
			}
		},
	})
	if err != nil {
		t.Fatalf("legacy mode turn failed: %v", err)
	}
	if !strings.Contains(res.Text, "mode=plan mcp=0") {
		t.Fatalf("expected legacy plan mode and mcp=0, got %q", res.Text)
	}
	if res.Containment == nil || res.Containment.Mode != "plan" || res.Containment.MCPAttached {
		t.Fatalf("unexpected containment info: %+v", res.Containment)
	}
	if len(res.Containment.Warnings) != 1 || !strings.Contains(res.Containment.Warnings[0], "dfs-flow") || !strings.Contains(res.Containment.Warnings[0], "mcpCapabilities.http") {
		t.Fatalf("expected skipped MCP warning on containment, got %+v", res.Containment.Warnings)
	}
	if strings.Contains(res.Containment.Warnings[0], "super-secret-token") || strings.Contains(res.Containment.Warnings[0], "9999") {
		t.Fatalf("MCP warning leaked sensitive endpoint details: %q", res.Containment.Warnings[0])
	}
	foundEvent := false
	for _, ev := range lifecycleEvents {
		if ev.Title == "MCP 挂载跳过" && ev.Status == "warning" && strings.Contains(ev.Summary, "dfs-flow") {
			foundEvent = true
			if strings.Contains(ev.Summary, "super-secret-token") || strings.Contains(ev.Summary, "9999") {
				t.Fatalf("MCP lifecycle warning leaked sensitive endpoint details: %q", ev.Summary)
			}
		}
	}
	if !foundEvent {
		t.Fatalf("expected StreamLifecycle warning event for skipped MCP, got %+v", lifecycleEvents)
	}
}

func TestACPSessionResumeAndFallbackToNewSession(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-resume")

	workDir := t.TempDir()
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	t.Cleanup(func() { pool.CloseAll(context.Background()) })

	prof := AgentProfile{
		ID:       "fake-acp",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  exe,
		Roles:    []workflow.Role{workflow.RolePlanner},
	}

	res1, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-resume-ok",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "hi",
		ResumeID:   "known-sess-1",
	})
	if err != nil {
		t.Fatalf("resume known session failed: %v", err)
	}
	if !strings.Contains(res1.Text, "resumed=known-sess-1 sess=known-sess-1") {
		t.Fatalf("expected resumed session id, got %q", res1.Text)
	}

	res2, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-resume-fallback",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "hi",
		ResumeID:   "stale-unknown-sess",
	})
	if err != nil {
		t.Fatalf("resume fallback failed: %v", err)
	}
	if !strings.Contains(res2.Text, "resumed= sess=sess-1") {
		t.Fatalf("expected fallback to new session sess-1, got %q", res2.Text)
	}
}

func TestBuildACPSessionEnvOpenCodeReadOnly(t *testing.T) {
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	_ = os.Unsetenv("OPENCODE_CONFIG_CONTENT")

	env, sandbox := buildACPSessionEnv(AgentProfile{ID: "opencode-acp", Command: "opencode"}, PermReadOnly)
	if sandbox != "opencode-perm-policy" {
		t.Fatalf("sandbox = %q, want opencode-perm-policy", sandbox)
	}
	found := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "OPENCODE_CONFIG_CONTENT=") {
			found = true
			for _, needle := range []string{`"edit":"deny"`, `"task":"deny"`, `"git status*":"allow"`} {
				if !strings.Contains(kv, needle) {
					t.Fatalf("expected %s in OPENCODE_CONFIG_CONTENT: %s", needle, kv)
				}
			}
		}
	}
	if !found {
		t.Fatal("expected OPENCODE_CONFIG_CONTENT in env for read-only opencode")
	}

	_, rwSandbox := buildACPSessionEnv(AgentProfile{ID: "opencode-acp", Command: "opencode"}, PermWorktreeWrite)
	if rwSandbox != "" {
		t.Fatalf("expected empty sandbox for worktree_write opencode, got %q", rwSandbox)
	}
}

func TestBuildACPMCPServersTransportsAndSignature(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	endpoints := []MCPServerEndpoint{
		{Name: "local-stdio", Transport: "stdio", Command: exe, Env: map[string]string{"B": "2", "A": "1"}},
		{Name: "remote-http", Transport: "http", URL: "https://example.com/mcp", Headers: map[string]string{"X-Key": "v"}},
		{Name: "remote-sse", Transport: "sse", URL: "http://127.0.0.1:8080/sse"},
	}

	// Baseline agent (no http/sse caps): only stdio is mapped with non-nil Args/Env.
	base, baseWarnings := buildACPMCPServers(acp.AgentCapabilities{}, endpoints)
	if len(base) != 1 || base[0].Stdio == nil {
		t.Fatalf("expected only stdio mapped without caps, got %+v", base)
	}
	if len(baseWarnings) != 2 ||
		!strings.Contains(baseWarnings[0], "remote-http") || !strings.Contains(baseWarnings[0], "mcpCapabilities.http") ||
		!strings.Contains(baseWarnings[1], "remote-sse") || !strings.Contains(baseWarnings[1], "mcpCapabilities.sse") {
		t.Fatalf("unexpected base warnings: %+v", baseWarnings)
	}
	if base[0].Stdio.Args == nil || len(base[0].Stdio.Env) != 2 || base[0].Stdio.Env[0].Name != "A" {
		t.Fatalf("unexpected stdio payload: %+v", base[0].Stdio)
	}

	// Full caps: all 3 transports mapped.
	full, fullWarnings := buildACPMCPServers(acp.AgentCapabilities{McpCapabilities: acp.McpCapabilities{Http: true, Sse: true}}, endpoints)
	if len(full) != 3 || full[0].Stdio == nil || full[1].Http == nil || full[2].Sse == nil {
		t.Fatalf("expected stdio+http+sse mapped, got %+v", full)
	}
	if len(fullWarnings) != 0 {
		t.Fatalf("expected no warnings with full caps, got %+v", fullWarnings)
	}

	sig1 := mcpServersSignature(endpoints)
	sig2 := mcpServersSignature([]MCPServerEndpoint{endpoints[2], endpoints[0], endpoints[1]})
	if sig1 != sig2 {
		t.Fatalf("expected order-independent signature: %q vs %q", sig1, sig2)
	}
	changed := []MCPServerEndpoint{endpoints[0], {Name: "remote-http", Transport: "http", URL: "https://example.com/mcp2"}, endpoints[2]}
	if mcpServersSignature(changed) == sig1 {
		t.Fatal("expected signature change when endpoint URL changes")
	}
}

func TestBuildACPMCPServersSkipWarningsAndRedaction(t *testing.T) {
	skipEndpoints := []MCPServerEndpoint{
		{Name: "stdio-empty", Transport: "stdio", Command: "   ", Env: map[string]string{"API_KEY": "secret-env-val"}},
		{Name: "stdio-missing", Transport: "stdio", Command: "definitely-not-a-real-dfs-mcp-bin-xyz", Env: map[string]string{"TOKEN": "secret-env-2"}},
		{Name: "http-empty-url", Transport: "http", URL: "  ", Headers: map[string]string{"Authorization": "Bearer secret-hdr-1"}},
		{Name: "sse-empty-url", Transport: "sse", URL: "", Headers: map[string]string{"X-Token": "secret-hdr-2"}},
		{Name: "http-no-cap", Transport: "http", URL: "https://secret-host.internal/mcp?token=secret-query", Headers: map[string]string{"Authorization": "Bearer secret-hdr-3"}},
	}
	servers, warnings := buildACPMCPServers(acp.AgentCapabilities{}, skipEndpoints)
	if len(servers) != 0 {
		t.Fatalf("expected 0 mapped servers, got %+v", servers)
	}
	wantSubstrings := []string{
		"stdio-empty",
		"stdio-missing",
		"http-empty-url",
		"sse-empty-url",
		"http-no-cap",
	}
	wantReasons := []string{
		"缺少 command",
		"未找到",
		"缺少 url",
		"缺少 url",
		"mcpCapabilities.http",
	}
	if len(warnings) != len(wantSubstrings) {
		t.Fatalf("got %d warnings (%+v), want %d", len(warnings), warnings, len(wantSubstrings))
	}
	secrets := []string{"secret-env-val", "secret-env-2", "secret-hdr-1", "secret-hdr-2", "secret-hdr-3", "secret-host.internal", "secret-query"}
	for i, w := range warnings {
		if !strings.Contains(w, wantSubstrings[i]) || !strings.Contains(w, wantReasons[i]) {
			t.Fatalf("warning[%d] = %q, want name %q and reason %q", i, w, wantSubstrings[i], wantReasons[i])
		}
		for _, s := range secrets {
			if strings.Contains(w, s) {
				t.Fatalf("warning[%d] leaked sensitive value %q: %q", i, s, w)
			}
		}
	}
}
