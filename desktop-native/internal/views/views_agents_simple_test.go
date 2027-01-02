package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func sampleSimpleAgentsCatalog(autoACP bool) app.AgentsCatalogResult {
	tok := strings.Join([]string{"super", "secret", "arg", "999"}, "-")
	envTok := strings.Join([]string{"super", "secret", "env", "888"}, "-")
	bearer := strings.Join([]string{"bearer", "secret", "1234"}, "-")
	apiKey := strings.Join([]string{"sk", "proj", "1234567890abcdef1234"}, "-")
	allRoles := []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer}

	return app.AgentsCatalogResult{
		ConfigPath:        "agents.json",
		AutoDetectedRoles: true,
		AutoDetectedACP:   autoACP,
		DefaultRoles: workflow.RoleBindings{
			Planner:  "codex-acp",
			Builder:  "codex-acp",
			Reviewer: "codex-acp",
		},
		Agents: []app.AgentEntry{
			{
				Profile:   app.AgentProfile{ID: "codex-acp", Label: "Codex (ACP)", Protocol: "acp", Driver: "acp", Command: "codex-acp", Roles: allRoles},
				Builtin:   true,
				Available: true,
				Diagnostic: &app.AgentDiagnostic{
					State:        app.ReadinessFoundUnverified,
					Protocol:     "acp",
					ConfigSource: app.AgentConfigSourceBuiltin,
					Capabilities: app.AgentCapabilities{Version: app.CapabilityUnknown, Resume: app.CapabilityUnknown, EphemeralMCP: app.CapabilityUnknown, StrictGuard: app.CapabilitySupported, Auth: app.CapabilityUnknown},
					Metrics:      app.ProbeMetrics{DurationMs: 0, ProcessCount: 0, CacheHit: true},
				},
			},
			{
				Profile:   app.AgentProfile{ID: "codex-cli", Label: "Codex CLI", Protocol: "cli", Driver: "codex", Command: "codex", Roles: allRoles},
				Builtin:   true,
				Available: true,
				Diagnostic: &app.AgentDiagnostic{
					State:        app.ReadinessProbedReady,
					Version:      "codex-cli 0.42.0",
					Protocol:     "cli",
					ConfigSource: app.AgentConfigSourceBuiltin,
				},
			},
			{
				Profile:   app.AgentProfile{ID: "claude-agent-acp", Label: "Claude Code (ACP)", Protocol: "acp", Driver: "acp", Command: "claude-agent-acp", Roles: allRoles},
				Builtin:   true,
				Available: false,
				Diagnostic: &app.AgentDiagnostic{
					State:    app.ReadinessNotInstalled,
					Protocol: "acp",
				},
			},
			{
				Profile:   app.AgentProfile{ID: "my-custom", Label: "My Custom Agent", Protocol: "cli", Driver: "cli-template", Command: "myagent", Args: []string{"--token", tok, "--header", "Authorization: Bearer " + bearer, "--env", "OPENAI_API_KEY=" + apiKey}, Env: map[string]string{"API_KEY": envTok}, Roles: allRoles},
				Builtin:   false,
				Available: true,
				Diagnostic: &app.AgentDiagnostic{
					State:            app.ReadinessProbeError,
					Protocol:         "cli",
					ConfigSource:     app.AgentConfigSourceFlowManaged,
					ActionableReason: "探测失败",
				},
			},
		},
	}
}

func TestAgentsSimpleHeaderBadgesGroupingAndDetailsRedaction(t *testing.T) {
	st := NewUIState()
	st.Admin.ActiveView.Set("agents")
	st.Admin.SyncAgentsCatalog(sampleSimpleAgentsCatalog(true))

	var savedRoles workflow.RoleBindings
	var testedID string

	sh := NewWorkbenchShell(st, Actions{
		AdminActions: AdminActions{
			OnSaveDefaultRoles: func(r workflow.RoleBindings) { savedRoles = r },
			OnTestAgent:        func(id string) { testedID = id },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 1400)
	defer tt.Close()
	tt.SetScale(1.5)
	// 首帧即应显示当前默认徽章与下拉初值（不依赖额外 Advance）。
	tt.Frame()

	for _, want := range []string{"Agents", "返回工作台", "已自动选择推荐 ACP", "已安装 · 首次使用验证", "兼容 CLI", "当前默认", "Codex · ACP"} {
		if !tt.HasText(want) {
			t.Fatalf("expected text %q in simplified Agents view, got %v", want, tt.Texts())
		}
	}
	for _, forbidden := range []string{"Agents 管理与就绪诊断", "返回运行", "已发现未验证", "缓存命中", "子进程 0", "内置条目受保护"} {
		if tt.HasText(forbidden) {
			t.Fatalf("did not expect noisy text %q by default, got %v", forbidden, tt.Texts())
		}
	}

	// 首次通过「默认 Agent」下拉框切换应立即触发全角色保存。
	if err := tt.Click("默认 Agent"); err != nil {
		t.Fatalf("open default agent select failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Codex · CLI"); err != nil {
		t.Fatalf("choose Codex · CLI from select failed: %v", err)
	}
	tt.Frame()
	if savedRoles.Planner != "codex-cli" || savedRoles.Builder != "codex-cli" || savedRoles.Reviewer != "codex-cli" {
		t.Fatalf("expected dropdown change to save all roles to codex-cli, got %+v", savedRoles)
	}

	// 通过卡片「设为默认」切回 codex-acp 并测试连接按钮。
	savedRoles = workflow.RoleBindings{}
	if err := tt.Click("设为默认:codex-acp"); err != nil {
		t.Fatalf("click set default failed: %v", err)
	}
	if savedRoles.Planner != "codex-acp" || savedRoles.Builder != "codex-acp" || savedRoles.Reviewer != "codex-acp" {
		t.Fatalf("expected all roles saved to codex-acp, got %+v", savedRoles)
	}
	if err := tt.Click("测试连接:codex-acp"); err != nil {
		t.Fatalf("click test connection failed: %v", err)
	}
	if testedID != "codex-acp" {
		t.Fatalf("expected testedID=codex-acp, got %q", testedID)
	}

	// 展开技术详情后仍须严格脱敏。
	if err := tt.Click("技术详情:my-custom"); err != nil {
		t.Fatalf("click tech details failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("环境变量 1 项（已脱敏）") {
		t.Fatalf("expected redacted env summary inside tech details, got %v", tt.Texts())
	}
	allText := strings.Join(tt.Texts(), "\n")
	for _, secret := range []string{
		strings.Join([]string{"super", "secret", "arg", "999"}, "-"),
		strings.Join([]string{"super", "secret", "env", "888"}, "-"),
		strings.Join([]string{"bearer", "secret", "1234"}, "-"),
		strings.Join([]string{"sk", "proj", "1234567890abcdef1234"}, "-"),
	} {
		if strings.Contains(allText, secret) {
			t.Fatalf("secret leaked in AgentsView details!")
		}
	}

	// 展开按角色分别指定。
	if err := tt.Click("▸ 高级：按角色分别指定"); err != nil {
		t.Fatalf("click expand role split failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("保存默认绑定") {
		t.Fatalf("expected split role save button after expand, got %v", tt.Texts())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("owned writes: %v", w)
	}
}

func TestAgentsSimpleCLIFallbackBadgeInstallHintAndPasteForm(t *testing.T) {
	st := NewUIState()
	st.Admin.ActiveView.Set("agents")
	cat := sampleSimpleAgentsCatalog(false)
	cat.Agents = append(cat.Agents, app.AgentEntry{
		Profile:   app.AgentProfile{ID: "codex-acp", Label: "Codex (ACP)", Protocol: "acp", Driver: "acp", Command: "codex-acp"},
		Builtin:   true,
		Available: false,
	})
	// 仅保留一个未安装 codex-acp 以验证只读安装命令复制提示。
	cat.Agents[0].Available = false
	cat.Agents = cat.Agents[:len(cat.Agents)-1]
	cat.DefaultRoles = workflow.RoleBindings{Planner: "codex-cli", Builder: "codex-cli", Reviewer: "codex-cli"}
	st.Admin.SyncAgentsCatalog(cat)

	var copiedCmd string
	var savedCustom app.AgentProfile
	var deletedID, deletedFB string
	sh := NewWorkbenchShell(st, Actions{
		AdminActions: AdminActions{
			OnSaveCustomAgent: func(p app.AgentProfile) { savedCustom = p },
			OnDeleteCustomAgentWithFallback: func(id, fb string) {
				deletedID, deletedFB = id, fb
			},
		},
		InspectorActions: InspectorActions{
			OnCopyText: func(text, _ string) { copiedCmd = text },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 1400)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("已自动选用本机 CLI（未检测到 ACP）") {
		t.Fatalf("expected honest CLI fallback badge, got %v", tt.Texts())
	}

	// 展开未安装列表并复制只读安装命令。
	if err := tt.Click("未安装（2） · 展开查看"); err != nil {
		t.Fatalf("click expand uninstalled failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("复制安装命令:codex-acp"); err != nil {
		t.Fatalf("click copy install hint failed: %v", err)
	}
	if !strings.Contains(copiedCmd, "@agentclientprotocol/codex-acp") {
		t.Fatalf("unexpected copied install hint: %q", copiedCmd)
	}

	// 自定义表单默认折叠，展开后支持智能粘贴整条命令自动推断。
	if tt.HasText("粘贴启动命令") {
		t.Fatal("expected custom agent form collapsed by default")
	}
	if err := tt.Click("＋ 添加自定义 Agent"); err != nil {
		t.Fatalf("click open custom form failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("粘贴启动命令"); err != nil {
		t.Fatalf("focus paste input failed: %v", err)
	}
	tt.Type("npx @scope/my-agent --acp")
	tt.Frame()
	if !tt.HasText("已识别：My Agent (ACP) · 标准 ACP · 命令：npx") {
		t.Fatalf("expected live paste inference preview, got %v", tt.Texts())
	}
	if err := tt.Click("保存 Agent"); err != nil {
		t.Fatalf("click save agent failed: %v", err)
	}
	if savedCustom.ID != "my-agent-acp" || savedCustom.Protocol != "acp" || savedCustom.Driver != "acp" || savedCustom.Command != "npx" {
		t.Fatalf("unexpected saved custom agent from paste: %+v", savedCustom)
	}

	// 点击自定义卡片「编辑」回填并打开高级选项。
	if err := tt.Click("编辑Agent:my-custom"); err != nil {
		t.Fatalf("click edit custom agent failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("编辑自定义 Agent") || !tt.HasText("保存修改") {
		t.Fatalf("expected edit mode form open, got %v", tt.Texts())
	}

	// 删除被默认角色引用的自定义 Agent 时弹出回退选择器并传递 fallbackID。
	boundCat := sampleSimpleAgentsCatalog(false)
	boundCat.DefaultRoles = workflow.RoleBindings{Planner: "my-custom", Builder: "my-custom", Reviewer: "my-custom"}
	st.Admin.SyncAgentsCatalog(boundCat)
	tt.Frame()
	if err := tt.Click("删除Agent:my-custom"); err != nil {
		t.Fatalf("click delete bound custom agent failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("删除前请选择替代 Agent") {
		t.Fatalf("expected bound delete fallback prompt, got %v", tt.Texts())
	}
	if err := tt.Click("确认删除"); err != nil {
		t.Fatalf("click confirm bound delete failed: %v", err)
	}
	tt.Frame()
	if deletedID != "my-custom" || deletedFB != "codex-acp" {
		t.Fatalf("expected fallback delete (my-custom -> codex-acp), got (%q -> %q)", deletedID, deletedFB)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("owned writes: %v", w)
	}
}
