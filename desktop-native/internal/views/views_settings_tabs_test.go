package views

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func assertSettingsZeroLeaks(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u, w := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(w) != 0 {
		t.Fatalf("reactivity leak: untracked=%v owned=%v", u, w)
	}
}

func assertNoText(t *testing.T, tt *ui.Tester, forbidden ...string) {
	t.Helper()
	all := strings.Join(tt.Texts(), "\n")
	for _, f := range forbidden {
		if strings.Contains(all, f) {
			t.Fatalf("unexpected text %q found in:\n%s", f, all)
		}
	}
}

func assertHasTexts(t *testing.T, tt *ui.Tester, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !tt.HasText(want) {
			t.Fatalf("missing text %q in %v", want, tt.Texts())
		}
	}
}

func sampleExtCatalog() app.ExtensionCatalog {
	return app.ExtensionCatalog{
		Manifests: []app.ExtensionManifest{{ID: "core.workbench", Name: "工作台核心", Version: "0.6.0"}},
		Panels:    []app.PanelContribution{{ID: "diff", Title: "改动 Diff", BuiltIn: true}},
		Commands:  []app.CommandContribution{{ID: "settings.open", Title: "打开设置", Category: "工作台"}},
	}
}

func TestSettingsTabsGeneralAndNoLegacyControls(t *testing.T) {
	st := NewUIState()
	st.Admin.SyncSettings(app.WorkbenchSettings{BranchDispatchMode: app.BranchDispatchAuto, ThemeMode: app.ThemeLight, IndexPath: "cfg/index.json"})
	st.Admin.Extensions.Set(sampleExtCatalog())
	st.Admin.SettingsOpen.Set(true)

	var pickedDir, refreshedDiag, refreshedModels bool
	var savedReq *app.UpdateSettingsRequest
	sh := NewWorkbenchShell(st, Actions{
		AdminActions: AdminActions{
			OnPickSettingsDir: func() { pickedDir = true },
			OnRefreshDiagLog:  func() { refreshedDiag = true },
			OnSaveSettings:    func(req app.UpdateSettingsRequest) { cp := req; savedReq = &cp },
			SpeechSettingsActions: SpeechSettingsActions{
				OnRefreshSpeechModels: func() { refreshedModels = true },
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 960)
	defer tt.Close()
	tt.Frame()

	assertHasTexts(t, tt,
		"设置", "常规", "Agent 与扩展", "实验室与诊断",
		"外观主题", "侧栏显示", "显示其他工具的历史对话（Codex / Claude / CodeBuddy）",
		"在侧栏底部显示订阅额度", "并行任务启动方式", "直接开始", "先让我确认",
	)
	assertNoText(t, tt,
		"branch_dispatch_mode", "(auto)", "(confirm)",
		"Crisp Studio Light", "Slate Studio Dark",
		"本地目录选择", "core.workbench", "对标 Alma", "零凭据只读", "JSONL", "auth.json",
	)
	if pickedDir || refreshedDiag || refreshedModels {
		t.Fatalf("unexpected side effects on general tab: picked=%v diag=%v models=%v", pickedDir, refreshedDiag, refreshedModels)
	}

	st.Admin.SettingsThemeMode.Set(2)
	st.Admin.SettingsDispatchMode.Set(1)
	st.Admin.SettingsSidebarExternal.Set(true)
	st.Quota.SettingsShowQuotas.Set(false)
	tt.Frame()
	if err := tt.Click("保存设置"); err != nil {
		t.Fatalf("click save failed: %v", err)
	}
	if savedReq == nil || savedReq.ThemeMode == nil || *savedReq.ThemeMode != app.ThemeDark ||
		savedReq.BranchDispatchMode == nil || *savedReq.BranchDispatchMode != app.BranchDispatchConfirm ||
		savedReq.SidebarExternalSessions == nil || !*savedReq.SidebarExternalSessions ||
		savedReq.HideSubscriptionQuotas == nil || !*savedReq.HideSubscriptionQuotas {
		t.Fatalf("unexpected savedReq: %+v", savedReq)
	}
	assertSettingsZeroLeaks(t, tt)
}

func TestSettingsTabsAgentsMCPAndSpeech(t *testing.T) {
	st := NewUIState()
	st.Admin.SyncSettings(app.WorkbenchSettings{})
	st.Admin.SettingsOpen.Set(true)

	var openedAgents bool
	var speechRefreshCount int
	sh := NewWorkbenchShell(st, Actions{
		AdminActions: AdminActions{
			OnOpenAgents: func() { openedAgents = true },
			SpeechSettingsActions: SpeechSettingsActions{
				OnRefreshSpeechModels: func() { speechRefreshCount++ },
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 1000)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("Agent 与扩展"); err != nil {
		t.Fatalf("click agents&ext tab failed: %v", err)
	}
	tt.Frame()

	assertHasTexts(t, tt, "管理本机 AI Agent", "外部工具连接（MCP）", "按对话临时连接，不改其他工具的全局配置。", "语音输入")
	assertNoText(t, tt, "对标 Alma", "ACP session/new", "零全局配置污染", "外部 MCP 仓库范围")
	if speechRefreshCount != 0 {
		t.Fatalf("expected no speech refresh in auto mode, got %d", speechRefreshCount)
	}

	// stdio 仅显命令与参数；仓库范围默认折叠在「▸ 高级」。
	if _, ok := tt.AccessNamed("外部 MCP 命令"); !ok {
		t.Fatal("expected stdio command visible")
	}
	if _, ok := tt.AccessNamed("外部 MCP URL"); ok {
		t.Fatal("expected URL hidden for stdio")
	}
	if _, ok := tt.AccessNamed("外部 MCP 仓库范围"); ok {
		t.Fatal("expected repo scope collapsed")
	}

	// 带引号空格路径经 controller.TokenizeArgs 拆分，并清理残留 URL。
	st.Admin.MCPFormName.Set("spaces")
	st.Admin.MCPFormCommand.Set("node")
	st.Admin.MCPFormArgs.Set(`"/dir with spaces/srv.js" --flag`)
	st.Admin.MCPFormURL.Set("https://stale.example.com")
	tt.Frame()
	if err := tt.Click("添加外部 MCP"); err != nil {
		t.Fatalf("click add mcp failed: %v", err)
	}
	tt.Frame()
	mcps := st.Admin.SettingsExternalMCPs.Peek()
	if len(mcps) != 1 || len(mcps[0].Args) != 2 || mcps[0].Args[0] != "/dir with spaces/srv.js" || mcps[0].URL != "" {
		t.Fatalf("unexpected tokenized stdio MCP: %+v", mcps)
	}

	// http 与 sse 仅显服务 URL，英文错因映射为中文。
	for _, idx := range []int{1, 2} {
		st.Admin.MCPFormTransport.Set(idx)
		tt.Frame()
		if _, ok := tt.AccessNamed("外部 MCP URL"); !ok {
			t.Fatalf("transport idx=%d expected URL visible", idx)
		}
		if _, ok := tt.AccessNamed("外部 MCP 命令"); ok {
			t.Fatalf("transport idx=%d expected command hidden", idx)
		}
	}
	st.Admin.MCPFormName.Set("remote")
	st.Admin.MCPFormURL.Set("ftp://bad")
	tt.Frame()
	if err := tt.Click("添加外部 MCP"); err != nil {
		t.Fatalf("click add invalid mcp failed: %v", err)
	}
	tt.Frame()
	if gotErr := st.Admin.MCPFormError.Peek(); !strings.Contains(gotErr, "http://") || strings.Contains(gotErr, "external mcp server") {
		t.Fatalf("expected Chinese MCP error, got %q", gotErr)
	}
	if err := tt.Click("▸ 高级"); err != nil {
		t.Fatalf("click expand mcp advanced failed: %v", err)
	}
	tt.Frame()
	if _, ok := tt.AccessNamed("外部 MCP 仓库范围"); !ok {
		t.Fatal("expected repo scope visible after expand")
	}

	// OpenAI API Key 密码掩码 + 明文提示 + 语言下拉。
	st.Admin.Speech.Mode.Set(string(workflow.SpeechModeOpenAICompat))
	demoKey := strings.Join([]string{"tok", "demo", "mask"}, "-")
	st.Admin.Speech.OpenAIAPIKey.Set(demoKey)
	tt.Frame()
	keyInfo, ok := tt.AccessNamed("STT API Key")
	if !ok || !keyInfo.Password {
		t.Fatalf("expected STT API Key password masked, ok=%v info=%+v", ok, keyInfo)
	}
	assertNoText(t, tt, demoKey)
	assertHasTexts(t, tt, "明文保存在本机设置文件，建议优先填写环境变量名")
	if _, ok := tt.AccessNamed("语音语言"); !ok {
		t.Fatal("expected speech language dropdown")
	}

	// 选中本地离线识别且模型为空时仅触发一次刷新；镜像与程序路径默认折叠。
	st.Admin.Speech.Mode.Set(string(workflow.SpeechModeLocalWhisper))
	tt.Frame()
	st.Admin.Speech.Mode.Set(string(workflow.SpeechModeOff))
	tt.Frame()
	st.Admin.Speech.Mode.Set(string(workflow.SpeechModeLocalWhisper))
	tt.Frame()
	if speechRefreshCount != 1 {
		t.Fatalf("expected single lazy speech refresh, got %d", speechRefreshCount)
	}
	if _, ok := tt.AccessNamed("模型下载镜像"); ok {
		t.Fatal("expected mirror selector collapsed")
	}
	if _, ok := tt.AccessNamed("本地转写程序路径"); ok {
		t.Fatal("expected binary path collapsed")
	}

	if err := tt.Click("管理本机 AI Agent"); err != nil {
		t.Fatalf("click open agents failed: %v", err)
	}
	tt.Frame()
	if !openedAgents || st.Admin.SettingsOpen.Peek() {
		t.Fatalf("expected settings closed and OnOpenAgents called, opened=%v open=%v", openedAgents, st.Admin.SettingsOpen.Peek())
	}
	assertSettingsZeroLeaks(t, tt)
}

func TestSettingsTabsDiagnosticsCollapseDFSAndEscape(t *testing.T) {
	st := NewUIState()
	st.Admin.SyncSettings(app.WorkbenchSettings{})
	st.Admin.Extensions.Set(sampleExtCatalog())
	st.Admin.SettingsOpen.Set(true)

	var diagRefreshCount int
	var copiedTail string
	var exported bool
	sh := NewWorkbenchShell(st, Actions{
		AdminActions: AdminActions{
			OnRefreshDiagLog: func() {
				diagRefreshCount++
				st.Admin.DiagLog.Set(&app.DiagLogView{
					LogPath: "cfg/diag.jsonl", TotalBytes: 2048, ErrorCount: 1, RawTail: `{"op":"ui.panic"}`,
					Entries: []app.DiagLogEntry{{Timestamp: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC), Source: "desktop-native", Level: "error", Op: "ui.panic_boundary", OK: false, Code: "render_error", Message: "boom"}},
				})
			},
			OnCopyDiagLog:   func(raw string) { copiedTail = raw },
			OnExportDiagLog: func() { exported = true },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 1000)
	defer tt.Close()
	tt.Frame()

	if diagRefreshCount != 0 {
		t.Fatalf("expected diag log lazy-loaded on tab 2, got %d", diagRefreshCount)
	}
	if err := tt.Click("实验室与诊断"); err != nil {
		t.Fatalf("click diagnostics tab failed: %v", err)
	}
	tt.Frame()
	if diagRefreshCount != 1 {
		t.Fatalf("expected 1 lazy diag refresh, got %d", diagRefreshCount)
	}

	assertHasTexts(t, tt,
		"实验功能（默认关闭）", "Antigravity 用量命令行查询", "默认关闭，开启后执行 agy usage 会写入其自身缓存与日志。",
		"诊断与日志", "错误 1 条", "DFS 诊断与回执", "未检测到本机 dfs-cli",
	)
	assertNoText(t, tt, "显示其他工具的历史对话", "ui.panic_boundary", "render_error", "core.workbench", "0.6.0", "settings.open")

	if err := tt.Click("复制最近日志"); err != nil {
		t.Fatalf("click copy diag failed: %v", err)
	}
	if err := tt.Click("导出快照"); err != nil {
		t.Fatalf("click export diag failed: %v", err)
	}
	if copiedTail != `{"op":"ui.panic"}` || !exported {
		t.Fatalf("unexpected copy/export: copied=%q exported=%v", copiedTail, exported)
	}

	if err := tt.Click("▸ 查看原始日志"); err != nil {
		t.Fatalf("click expand raw logs failed: %v", err)
	}
	if err := tt.Click("▸ 开发者信息"); err != nil {
		t.Fatalf("click expand dev info failed: %v", err)
	}
	tt.Frame()
	assertHasTexts(t, tt, "ui.panic_boundary", "render_error", "core.workbench", "0.6.0", "settings.open")

	st.DFS.Status.Set(&app.DFSRepoStatus{Installed: true, Version: "v0.9.1", EventCount: 2})
	tt.Frame()
	assertHasTexts(t, tt, "v0.9.1 · 异常事件 2 条")

	// 保存中阻止 Escape 关闭，空闲时 Escape 正常关闭。
	st.Admin.SettingsSaving.Set(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !st.Admin.SettingsOpen.Peek() {
		t.Fatal("expected Escape blocked while saving")
	}
	st.Admin.SettingsSaving.Set(false)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.Admin.SettingsOpen.Peek() {
		t.Fatal("expected Escape to close settings when idle")
	}

	st.Admin.SettingsOpen.Set(true)
	tt.Frame()
	if err := tt.Click("实验室与诊断"); err != nil {
		t.Fatalf("re-enter diagnostics tab failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("打开 DFS 诊断与回执"); err != nil {
		t.Fatalf("click open DFS modal failed: %v", err)
	}
	tt.Frame()
	if st.Admin.SettingsOpen.Peek() || !st.DFS.ModalOpen.Peek() {
		t.Fatalf("expected settings closed and DFS modal open, settings=%v dfs=%v", st.Admin.SettingsOpen.Peek(), st.DFS.ModalOpen.Peek())
	}
	assertSettingsZeroLeaks(t, tt)
}

func TestFormatMCPValidationErrorChinese(t *testing.T) {
	cases := []struct {
		srv  workflow.ExternalMCPServer
		want string
	}{
		{workflow.ExternalMCPServer{Transport: "stdio"}, "名称"},
		{workflow.ExternalMCPServer{Name: "dfs-flow", Transport: "stdio", Command: "x"}, "保留名称"},
		{workflow.ExternalMCPServer{Name: "a", Transport: "stdio"}, "启动命令"},
		{workflow.ExternalMCPServer{Name: "a", Transport: "http"}, "HTTP"},
		{workflow.ExternalMCPServer{Name: "a", Transport: "sse"}, "SSE"},
		{workflow.ExternalMCPServer{Name: "a", Transport: "http", URL: "ftp://x"}, "http://"},
		{workflow.ExternalMCPServer{Name: "a", Transport: "grpc"}, "连接类型"},
	}
	for _, tc := range cases {
		err := workflow.ValidateExternalMCPServer(tc.srv)
		msg := formatMCPValidationError(err)
		if !strings.Contains(msg, tc.want) || strings.Contains(msg, "external mcp server") {
			t.Fatalf("formatMCPValidationError(%v) = %q, want %q without English prefix", err, msg, tc.want)
		}
	}
	if msg := formatMCPValidationError(errors.New("unexpected raw error")); strings.Contains(msg, "unexpected") {
		t.Fatalf("expected fallback Chinese error, got %q", msg)
	}
}
