package views

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func buildStudioSnapshotState(t *testing.T, scene string) *UIState {
	t.Helper()
	st := NewUIState()
	now := time.Date(2027, 1, 2, 18, 30, 0, 0, time.Local)
	st.Agents.Set(sampleAgents(t))
	st.Projects.Set([]app.ProjectGroup{
		{
			Repo:       "D:/repo/dfs-flow",
			RepoName:   "dfs-flow",
			Registered: true,
			Profile:    &app.RepoProfile{Stack: "go", SuggestedVerify: []string{"go test ./..."}},
		},
		{
			Repo:       "D:/repo/sandbox",
			RepoName:   "sandbox",
			Registered: true,
		},
	})
	st.Sessions.Set([]app.SessionSummary{
		{ID: "s-main", Repo: "D:/repo/dfs-flow", Title: "Calm Studio 精修", ProfileID: "claude-code", UpdatedAt: now, Pinned: true},
		{ID: "s-pend", Repo: "D:/repo/dfs-flow", Title: "检查并发锁恢复", ProfileID: "codex-cli", UpdatedAt: now.Add(-12 * time.Minute)},
		{ID: "s-old", Repo: "D:/repo/sandbox", Title: "整理文档路由", ProfileID: "claude-code", UpdatedAt: now.Add(-2 * time.Hour)},
	})
	st.Controls.PendingPermsBySession.Set(map[string][]workflow.PermissionPrompt{
		"s-pend": {{RequestID: "p1", Title: "运行测试命令"}},
	})
	st.Quota.Overview.Set(workflow.QuotaOverview{
		Providers: []workflow.ProviderQuotaSnapshot{
			{
				Provider:    workflow.QuotaProviderCodex,
				DisplayName: "Codex",
				Status:      workflow.QuotaStatusOK,
				Windows:     []workflow.QuotaWindow{{Label: "5h", Available: true, RemainingPct: 76}},
			},
			{
				Provider:    workflow.QuotaProviderAntigravity,
				DisplayName: "Antigravity",
				Status:      workflow.QuotaStatusOK,
				Windows:     []workflow.QuotaWindow{{Label: "daily", Available: true, RemainingPct: 44}},
			},
		},
	})

	switch scene {
	case "project_home":
		st.SelectedRepo.Set("D:/repo/dfs-flow")
		st.ProjectInfo.Set(&app.ProjectInfo{
			Name:    "dfs-flow",
			Branch:  "feat/ui-calm-studio-reset",
			Clean:   false,
			Profile: app.RepoProfile{Stack: "go", SuggestedVerify: []string{"dfs-cli run"}},
		})
		st.Inspector.Collapsed.Set(true)
	case "agents_view":
		st.Admin.SyncAgentsCatalog(sampleAdminCatalog())
		st.Admin.ActiveView.Set("agents")
		st.Inspector.Collapsed.Set(true)
	default:
		st.SelectedRepo.Set("D:/repo/dfs-flow")
		sv := &app.SessionView{
			Session: app.SessionRecord{
				ID: "s-main", Repo: "D:/repo/dfs-flow", RepoName: "dfs-flow",
				Title: "Calm Studio 精修", ProfileID: "claude-code",
			},
			Tributaries: []app.TributarySummary{
				{ID: "t1", Title: "排版主题", WorkerProfile: "codex-cli", Status: "running", WorktreeBranch: "dfs-flow/typography"},
				{ID: "t2", Title: "门禁自检", WorkerProfile: "claude-code", ConfluenceTier: "L0", Status: "done", Absorbed: true},
			},
			Messages: []app.SessionMessage{
				{
					ID: "u1", Sender: "user", CreatedAt: now.Add(-5 * time.Minute),
					Content: "帮我检查顶栏一体化留白、Markdown 代码块主题和 Diff 工具栏的层数压减。",
				},
				{
					ID: "a1", Sender: "assistant", ProfileID: "claude-code", CreatedAt: now.Add(-4 * time.Minute),
					Thinking:   "先梳理 TitleBarSafeInsets 和 Markdown Theme，再对比 Diff 面板三层横条。",
					ThinkingMs: 1400,
					Tools: []app.SessionToolEvent{
						{Kind: "read_file", Title: "theme.go", Path: "desktop-native/internal/views/theme.go", Status: "ok"},
						{Kind: "read_file", Title: "diff_tab.go", Path: "desktop-native/internal/views/diff_tab.go", Status: "ok"},
					},
					Content: "### 精修方案\n\n已定位三处高噪声区域，建议按 **平衡型 Studio** 收敛：\n\n- 启用 `TitleBarHidden` + `ui.Context.TitleBar()` 动态避让右上三键\n- 为 `markdown.Options` 注入克制的行高、代码块底色与引用竖条\n- 移除 `sidebar_tree.go` 与 `diff_tab.go` 中的多余 1px 硬框\n\n> 注意：保持 `ShareSelection = false`，避免破坏划词「在旁聊中追问」。\n\n```go\nwin := mygo.NewWindow(mygo.WindowOptions{\n\tTitleBarStyle:  mygo.TitleBarHidden,\n\tTitleBarHeight: 40,\n})\n```",
				},
			},
		}
		if err := json.Unmarshal([]byte(`{"turns":4,"containment":{"mode":"tool-policy","sandbox":"read-only","mcp_attached":true}}`), &sv.RuntimeStatus); err != nil {
			t.Fatalf("unmarshal runtime status: %v", err)
		}
		st.ActiveSession.Set(sv)
		st.Inspector.Collapsed.Set(false)
		st.Inspector.SetTabID(InspectorTabDiff)
		st.Inspector.DiffSourceMode.Set("working")
		st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
			Repo:   "D:/repo/dfs-flow",
			Branch: "feat/ui-calm-studio-reset",
			Files: []app.WorkingTreeFile{
				{Path: "desktop-native/internal/views/theme.go", Status: "M", Staged: true, Additions: 48, Deletions: 12},
				{Path: "desktop-native/internal/views/diff_tab.go", Status: "M", Staged: false, Additions: 16, Deletions: 22},
			},
			Patch: "diff --git a/desktop-native/internal/views/theme.go b/desktop-native/internal/views/theme.go\nindex 1111111..2222222 100644\n--- a/desktop-native/internal/views/theme.go\n+++ b/desktop-native/internal/views/theme.go\n@@ -10,4 +10,5 @@\n func CrispLightTheme() *ui.Theme {\n-\tt.Background = s.Hex(\"#F8FAFC\")\n+\tt.Background = s.Hex(\"#FFFFFF\")\n+\tt.Radius = 7\n \treturn t\n }\n",
		})
		st.Terminal.Collapsed.Set(false)
		st.Terminal.Tabs.Set([]TerminalTab{
			{ID: "term-1", Label: "PowerShell", Dir: "D:/repo/dfs-flow"},
			{ID: "term-2", Label: "go test", Dir: "D:/repo/dfs-flow", Exited: true, ExitCode: 0},
		})
		st.Terminal.ActiveTabID.Set("term-1")
	}
	return st
}

func TestStudioVisualSnapshotsNoSignalLeaks(t *testing.T) {
	outDir := os.Getenv("DFS_WRITE_SNAPSHOTS_DIR")
	scenes := []string{"chat_studio", "project_home", "agents_view"}
	modes := []string{app.ThemeLight, app.ThemeDark}

	for _, scene := range scenes {
		for _, mode := range modes {
			name := scene + "_" + mode
			t.Run(name, func(t *testing.T) {
				st := buildStudioSnapshotState(t, scene)
				st.SyncThemeMode(mode)
				sh := NewWorkbenchShell(st, Actions{
					OnCommitStaged: func(string) {},
					OnStageAll:     func() {},
					OnUnstageAll:   func() {},
					OnCopyText:     func(string, string) {},
					OnAskSideChat:  func(app.SessionMessage) {},
				})
				tt := ui.NewTester(sh.Render, 1280, 860)
				defer tt.Close()
				tt.SetScale(1.5)
				tt.Advance(16 * time.Millisecond)
				tt.Frame()

				img := tt.Image()
				if img == nil {
					t.Fatalf("[%s] expected non-nil rendered image", name)
				}
				px := img.RGBAAt(20, 20)
				if mode == app.ThemeLight && px.R < 180 {
					t.Fatalf("[%s] expected light background pixel at (20,20), got %v", name, px)
				}
				if mode == app.ThemeDark && px.R > 90 {
					t.Fatalf("[%s] expected dark background pixel at (20,20), got %v", name, px)
				}
				if u := tt.Untracked(); len(u) != 0 {
					t.Fatalf("[%s] untracked signal reads: %v", name, u)
				}
				if w := tt.OwnedWrites(); len(w) != 0 {
					t.Fatalf("[%s] owned writes: %v", name, w)
				}
				if outDir != "" {
					if err := os.MkdirAll(outDir, 0o755); err != nil {
						t.Fatalf("mkdir snapshot dir: %v", err)
					}
					fp := filepath.Join(outDir, name+".png")
					f, err := os.Create(fp)
					if err != nil {
						t.Fatalf("create snapshot %s: %v", fp, err)
					}
					encErr := png.Encode(f, img)
					closeErr := f.Close()
					if encErr != nil || closeErr != nil {
						t.Fatalf("write snapshot %s: enc=%v close=%v", fp, encErr, closeErr)
					}
				}
			})
		}
	}
}
