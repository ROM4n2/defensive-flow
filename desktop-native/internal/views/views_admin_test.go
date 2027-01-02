package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func sampleAdminCatalog() app.AgentsCatalogResult {
	return app.AgentsCatalogResult{
		ConfigPath: "D:/cfg/agents.json",
		DefaultRoles: workflow.RoleBindings{
			Planner:  "claude-cli",
			Builder:  "codex-cli",
			Reviewer: "claude-cli",
		},
		Agents: []app.AgentEntry{
			{
				Profile:   app.AgentProfile{ID: "codex-cli", Label: "Codex CLI", Protocol: "cli", Driver: "codex", Command: "codex", Roles: []workflow.Role{workflow.RoleBuilder}},
				Builtin:   true, Available: true,
				Diagnostic: &app.AgentDiagnostic{
					State: app.ReadinessProbedReady, Version: "codex-cli 0.42.0", Protocol: "cli", ConfigSource: app.AgentConfigSourceBuiltin,
					Capabilities: app.AgentCapabilities{Version: app.CapabilitySupported, Resume: app.CapabilityUnknown, EphemeralMCP: app.CapabilityUnknown, StrictGuard: app.CapabilityUnsupported, Auth: app.CapabilityUnknown},
					Metrics:      app.ProbeMetrics{DurationMs: 12, ProcessCount: 1, CacheHit: false},
				},
			},
			{
				Profile:   app.AgentProfile{ID: "agy-acp", Label: "Antigravity ACP", Protocol: "acp", Driver: "acp", Command: "agy", Args: []string{"acp"}, Roles: []workflow.Role{workflow.RolePlanner}},
				Builtin:   true, Available: true,
				Diagnostic: &app.AgentDiagnostic{
					State: app.ReadinessFoundUnverified, Protocol: "acp", ConfigSource: app.AgentConfigSourceBuiltin,
					Capabilities:     app.AgentCapabilities{Version: app.CapabilityUnknown, Resume: app.CapabilityUnknown, EphemeralMCP: app.CapabilityUnknown, StrictGuard: app.CapabilitySupported, Auth: app.CapabilityUnknown},
					ActionableReason: "ACP 守护进程探测期不自动启动",
					Metrics:          app.ProbeMetrics{DurationMs: 0, ProcessCount: 0, CacheHit: true},
				},
			},
			{
				Profile:   app.AgentProfile{ID: "claude-cli", Label: "Claude CLI", Protocol: "cli", Driver: "claude", Command: "claude", Roles: []workflow.Role{workflow.RolePlanner, workflow.RoleReviewer}},
				Builtin:   true, Available: false,
				Diagnostic: &app.AgentDiagnostic{
					State: app.ReadinessNotInstalled, Protocol: "cli", ConfigSource: app.AgentConfigSourceBuiltin,
					Capabilities:     app.AgentCapabilities{Version: app.CapabilityUnknown, Resume: app.CapabilityUnknown, EphemeralMCP: app.CapabilityUnknown, StrictGuard: app.CapabilityUnsupported, Auth: app.CapabilityUnknown},
					ActionableReason: "未找到可执行文件", NextStep: "请安装 Claude Code CLI",
				},
			},
			{
				Profile:   app.AgentProfile{ID: "bad-ver", Label: "Bad Version CLI", Protocol: "cli", Driver: "codex", Command: "badcodex", Roles: []workflow.Role{workflow.RoleBuilder}},
				Builtin:   true, Available: true,
				Diagnostic: &app.AgentDiagnostic{
					State: app.ReadinessIncompatible, Protocol: "cli", ConfigSource: app.AgentConfigSourceBuiltin,
					Capabilities:     app.AgentCapabilities{Version: app.CapabilityUnsupported, Resume: app.CapabilityUnknown, EphemeralMCP: app.CapabilityUnknown, StrictGuard: app.CapabilityUnsupported, Auth: app.CapabilityUnknown},
					ActionableReason: "版本输出不兼容", NextStep: "请升级 CLI",
				},
			},
			{
				Profile:   app.AgentProfile{ID: "my-custom", Label: "My Custom Agent", Protocol: "cli", Driver: "cli-template", Command: "myagent", Args: []string{"--token", "super-secret-arg-999", "--header", "Authorization: Bearer bearer-secret-1234", "--env", "OPENAI_API_KEY=sk-proj-1234567890abcdef1234"}, Env: map[string]string{"API_KEY": "super-secret-env-888"}, Roles: []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder}},
				Builtin:   false, Available: true,
				Diagnostic: &app.AgentDiagnostic{
					State: app.ReadinessProbeError, Protocol: "cli", ConfigSource: app.AgentConfigSourceFlowManaged, ConfigPath: "D:/cfg/agents.json",
					Capabilities:     app.AgentCapabilities{Version: app.CapabilityUnknown, Resume: app.CapabilityUnknown, EphemeralMCP: app.CapabilityUnknown, StrictGuard: app.CapabilityUnsupported, Auth: app.CapabilityUnknown},
					ActionableReason: "探测失败", NextStep: "检查执行权限",
				},
			},
		},
	}
}

func TestM3AgentsViewFiveStatesRedactionAndCRUD(t *testing.T) {
	st := NewUIState()
	st.Admin.ActiveView.Set("agents")
	st.Admin.SyncAgentsCatalog(sampleAdminCatalog())

	var savedRoles workflow.RoleBindings
	var savedCustom app.AgentProfile
	var deletedID string
	var refreshed bool

	sh := NewWorkbenchShell(st, Actions{
		AdminActions: AdminActions{
			OnRefreshAgents:    func() { refreshed = true },
			OnSaveDefaultRoles: func(r workflow.RoleBindings) { savedRoles = r },
			OnSaveCustomAgent:  func(p app.AgentProfile) { savedCustom = p },
			OnDeleteCustomAgent: func(id string) { deletedID = id },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 1500)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{"已就绪", "已安装 · 首次使用验证", "未安装", "不兼容", "探测错误", "codex-cli 0.42.0"} {
		if !tt.HasText(want) {
			t.Fatalf("expected AgentsView text %q, got %v", want, tt.Texts())
		}
	}
	for _, id := range []string{"codex-cli", "agy-acp", "my-custom"} {
		if err := tt.Click("技术详情:" + id); err != nil {
			t.Fatalf("click tech details %s failed: %v", id, err)
		}
	}
	tt.Frame()
	if !tt.HasText("缓存命中") {
		t.Fatalf("expected cache hit inside expanded tech details, got %v", tt.Texts())
	}
	allText := strings.Join(tt.Texts(), "\n")
	for _, secret := range []string{"super-secret-arg-999", "super-secret-env-888", "bearer-secret-1234", "sk-proj-1234567890abcdef1234"} {
		if strings.Contains(allText, secret) {
			t.Fatalf("secret %q leaked in AgentsView!", secret)
		}
	}

	if err := tt.Click("重新探测"); err != nil {
		t.Fatalf("click refresh failed: %v", err)
	}
	if !refreshed {
		t.Fatal("expected OnRefreshAgents called")
	}

	if err := tt.Click("▸ 高级：按角色分别指定"); err != nil {
		t.Fatalf("click expand role split failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("保存默认绑定"); err != nil {
		t.Fatalf("click save roles failed: %v", err)
	}
	if savedRoles.Planner != "claude-cli" || savedRoles.Builder != "codex-cli" {
		t.Fatalf("unexpected saved roles: %+v", savedRoles)
	}

	// Custom agent creation via collapsed form + advanced options.
	if err := tt.Click("＋ 添加自定义 Agent"); err != nil {
		t.Fatalf("click open custom form failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("▸ 高级选项"); err != nil {
		t.Fatalf("click expand form advanced failed: %v", err)
	}
	tt.Frame()
	st.Admin.FormID.Set("codebuddy-acp")
	st.Admin.FormLabel.Set("CodeBuddy")
	st.Admin.FormCommand.Set("codebuddy")
	st.Admin.FormArgs.Set(`acp --mode "fast"`)
	tt.Frame()
	if err := tt.Click("保存 Agent"); err != nil {
		t.Fatalf("click add custom agent failed: %v", err)
	}
	if savedCustom.ID != "codebuddy-acp" || len(savedCustom.Args) != 3 || savedCustom.Args[2] != "fast" {
		t.Fatalf("unexpected saved custom agent: %+v", savedCustom)
	}

	// Delete confirmation dialog.
	if err := tt.Click("删除Agent:my-custom"); err != nil {
		t.Fatalf("click delete custom agent failed: %v", err)
	}
	tt.Frame()
	if !st.Admin.DeleteConfirmOpen.Peek() {
		t.Fatal("expected DeleteConfirmOpen true")
	}
	if err := tt.Click("确认删除"); err != nil {
		t.Fatalf("click confirm delete failed: %v", err)
	}
	tt.Frame()
	if deletedID != "my-custom" {
		t.Fatalf("expected deletedID=my-custom, got %q", deletedID)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("owned writes: %v", w)
	}
}

func TestM3SettingsModalDispatchExtensionsDiagLogAndEscape(t *testing.T) {
	st := NewUIState()
	st.Admin.SyncSettings(app.WorkbenchSettings{BranchDispatchMode: app.BranchDispatchAuto, IndexPath: "D:/cfg/index.json"})
	st.Admin.Extensions.Set(app.ExtensionCatalog{
		Manifests: []app.ExtensionManifest{{ID: "core.workbench", Name: "工作台核心", Version: "0.6.0"}},
		Panels:    []app.PanelContribution{{ID: "diff", Title: "改动 Diff", Order: 20, BuiltIn: true}},
		Commands:  []app.CommandContribution{{ID: "settings.open", Title: "打开设置与诊断日志", Category: "工作台", When: "always"}},
	})
	st.Admin.DiagLog.Set(&app.DiagLogView{
		LogPath:    "D:/cfg/diag.jsonl",
		TotalBytes: 2048,
		ErrorCount: 1,
		RawTail:    `{"op":"ui.panic"}`,
		Entries: []app.DiagLogEntry{
			{Timestamp: time.Date(2026, 12, 27, 1, 2, 3, 0, time.UTC), Source: "desktop-native", Level: "error", Op: "ui.panic_boundary", OK: false, Code: "render_error", Message: "boom"},
		},
	})
	st.Admin.SettingsOpen.Set(true)

	var savedMode string
	var copiedTail string
	var exported, refreshed bool
	sh := NewWorkbenchShell(st, Actions{
		AdminActions: AdminActions{
			OnSaveSettings:   func(req app.UpdateSettingsRequest) { if req.BranchDispatchMode != nil { savedMode = *req.BranchDispatchMode } },
			OnCopyDiagLog:    func(raw string) { copiedTail = raw },
			OnExportDiagLog:  func() { exported = true },
			OnRefreshDiagLog: func() { refreshed = true },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 1500)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("设置") {
		t.Fatalf("expected SettingsModal title 设置, got %v", tt.Texts())
	}
	if err := tt.Click("实验室与诊断"); err != nil {
		t.Fatalf("click diagnostics tab failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("错误 1 条") {
		t.Fatalf("expected error summary, got %v", tt.Texts())
	}
	if err := tt.Click("▸ 查看原始日志"); err != nil {
		t.Fatalf("expand raw logs failed: %v", err)
	}
	if err := tt.Click("▸ 开发者信息"); err != nil {
		t.Fatalf("expand dev info failed: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"工作台核心", "改动 Diff", "打开设置与诊断日志", "错误 1 条", "ui.panic_boundary", "render_error"} {
		if !tt.HasText(want) {
			t.Fatalf("expected SettingsModal text %q, got %v", want, tt.Texts())
		}
	}

	if err := tt.Click("复制最近日志"); err != nil {
		t.Fatalf("click copy diag failed: %v", err)
	}
	if err := tt.Click("导出快照"); err != nil {
		t.Fatalf("click export diag failed: %v", err)
	}
	if err := tt.Click("刷新诊断日志"); err != nil {
		t.Fatalf("click refresh diag failed: %v", err)
	}
	if copiedTail != `{"op":"ui.panic"}` || !exported || !refreshed {
		t.Fatalf("missing diag callbacks: copied=%q exported=%v refreshed=%v", copiedTail, exported, refreshed)
	}

	// Switch dispatch mode to confirm and save.
	st.Admin.SettingsDispatchMode.Set(1)
	tt.Frame()
	if err := tt.Click("保存设置"); err != nil {
		t.Fatalf("click save settings failed: %v", err)
	}
	if savedMode != app.BranchDispatchConfirm {
		t.Fatalf("expected savedMode=confirm, got %q", savedMode)
	}

	// Escape closes dialog when idle, is refused while saving, and clearing saving before closing succeeds.
	st.Admin.SettingsOpen.Set(true)
	st.Admin.SettingsSaving.Set(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !st.Admin.SettingsOpen.Peek() {
		t.Fatal("expected Escape blocked while SettingsSaving is true")
	}
	st.Admin.SettingsSaving.Set(false)
	st.Admin.SettingsOpen.Set(false)
	tt.Frame()
	if st.Admin.SettingsOpen.Peek() {
		t.Fatal("expected SettingsModal to stay closed when SettingsSaving clears before close")
	}
	st.Admin.SettingsOpen.Set(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.Admin.SettingsOpen.Peek() {
		t.Fatal("expected Escape to close SettingsModal when idle")
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("owned writes: %v", w)
	}
}

func TestAgentsViewCollapseUninstalledAndAutoDetectedBadge(t *testing.T) {
	st := NewUIState()
	st.Admin.ActiveView.Set("agents")
	cat := sampleAdminCatalog()
	cat.AutoDetectedRoles = true
	cat.AutoDetectedACP = true
	st.Admin.SyncAgentsCatalog(cat)

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1280, 1400)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("已自动选择推荐 ACP") {
		t.Fatalf("expected auto-detected ACP badge, got %v", tt.Texts())
	}
	if tt.HasText("Claude") {
		t.Fatalf("expected uninstalled agent card collapsed by default, got %v", tt.Texts())
	}
	if err := tt.Click("未安装（1） · 展开查看"); err != nil {
		t.Fatalf("click expand uninstalled failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Claude") {
		t.Fatalf("expected uninstalled agent card shown after expand, got %v", tt.Texts())
	}
	if err := tt.Click("未安装（1） · 收起"); err != nil {
		t.Fatalf("click collapse uninstalled failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("Claude") {
		t.Fatalf("expected uninstalled agent card hidden after collapse, got %v", tt.Texts())
	}

	opts := roleOptions([]app.AgentEntry{
		{Profile: app.AgentProfile{ID: "missing-acp", Protocol: "acp", Roles: []workflow.Role{workflow.RolePlanner}}, Available: false},
		{Profile: app.AgentProfile{ID: "avail-cli", Protocol: "cli", Roles: []workflow.Role{workflow.RolePlanner}}, Available: true},
		{Profile: app.AgentProfile{ID: "avail-acp", Protocol: "acp", Roles: []workflow.Role{workflow.RolePlanner}}, Available: true},
	}, workflow.RolePlanner, false)
	if len(opts) != 3 || opts[0] != "avail-acp" || opts[1] != "avail-cli" || opts[2] != "missing-acp" {
		t.Fatalf("unexpected roleOptions order: %v", opts)
	}
}
