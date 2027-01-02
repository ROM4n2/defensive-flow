package views

import (
	"slices"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func newM5NavTestState() *UIState {
	st := NewUIState()
	st.Projects.Set([]app.ProjectGroup{
		{
			Repo:       "D:/repo/alpha",
			RepoName:   "alpha",
			Registered: true,
			Profile:    &app.RepoProfile{Stack: "go", SuggestedVerify: []string{"go test ./..."}},
		},
		{Repo: "D:/repo/beta", RepoName: "beta", Registered: false},
	})
	st.Sessions.Set([]app.SessionSummary{
		{ID: "s1", Repo: "D:/repo/alpha", RepoName: "alpha", Title: "重构控制器", ProfileID: "claude-code", UpdatedAt: time.Now()},
		{ID: "s2", Repo: "D:/repo/alpha", RepoName: "alpha", Title: "补齐测试", ProfileID: "codex-cli", UpdatedAt: time.Now().Add(-30 * time.Minute)},
	})
	st.Agents.Set([]app.AgentAvailability{
		{Profile: app.AgentProfile{ID: "claude-code"}, Available: true},
		{Profile: app.AgentProfile{ID: "codex-cli"}, Available: false},
	})
	st.ProjectInfo.Set(&app.ProjectInfo{
		Repo:    "D:/repo/alpha",
		Name:    "alpha",
		Branch:  "main",
		Clean:   true,
		Profile: app.RepoProfile{Stack: "go", SuggestedVerify: []string{"go test ./..."}},
	})
	return st
}

func TestM5SidebarPolishLightAndDark(t *testing.T) {
	for _, mode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(mode, func(t *testing.T) {
			st := newM5NavTestState()
			st.ThemeMode.Set(mode)
			st.ActiveSession.Set(&app.SessionView{
				Session: app.SessionRecord{ID: "s1", Repo: "D:/repo/alpha", Title: "重构控制器", ProfileID: "claude-code"},
			})

			var newSessRepo, removedRepo, deletedSessID string
			var themeToggles, settingsOpened, addedProj, openedPalette int
			sh := NewWorkbenchShell(st, Actions{
				OnAddProject:    func() { addedProj++ },
				OnNewSession:    func(repo, _ string) { newSessRepo = repo },
				OnRemoveProject: func(repo string) { removedRepo = repo },
				OnDeleteSession: func(id string) { deletedSessID = id },
				AdminActions: AdminActions{
					OnOpenPalette:  func() { openedPalette++ },
					OnOpenSettings: func() { settingsOpened++ },
					OnToggleTheme: func() {
						themeToggles++
						st.SyncThemeMode(NextThemeMode(st.ThemeMode.Peek()))
					},
				},
			})

			tt := ui.NewTester(sh.Render, 1280, 860)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()

			for _, want := range []string{"dfs-flow", "Agents (1)", "重构控制器", "设置"} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] missing sidebar text %q in %v", mode, want, tt.Texts())
				}
			}
			for _, redundant := range []string{"flow", "Ctrl+K"} {
				if slices.Contains(tt.Texts(), redundant) {
					t.Fatalf("[%s] expected redundant sidebar label %q removed", mode, redundant)
				}
			}
			if err := tt.Click("添加项目"); err != nil {
				t.Fatalf("[%s] click add project icon failed: %v", mode, err)
			}
			if err := tt.Click("命令面板"); err != nil {
				t.Fatalf("[%s] click palette icon failed: %v", mode, err)
			}
			tt.Frame()
			if addedProj != 1 || openedPalette != 1 || !st.Admin.PaletteOpen.Peek() {
				t.Fatalf("[%s] expected icon callbacks invoked: add=%d palette=%d open=%v", mode, addedProj, openedPalette, st.Admin.PaletteOpen.Peek())
			}
			st.Admin.PaletteOpen.Set(false)
			tt.Frame()

			// Hover and click project group hover actions & session delete action.
			_ = tt.Hover("alpha")
			tt.Frame()
			if err := tt.Click("新建对话:alpha"); err != nil {
				t.Fatalf("[%s] click new session hover action failed: %v", mode, err)
			}
			if err := tt.Click("移出项目:alpha"); err != nil {
				t.Fatalf("[%s] click remove project hover action failed: %v", mode, err)
			}
			_ = tt.Hover("重构控制器")
			tt.Frame()
			if err := tt.Click("删除对话:重构控制器"); err != nil {
				t.Fatalf("[%s] click delete session hover action failed: %v", mode, err)
			}
			tt.Frame()
			if deletedSessID != "" {
				t.Fatalf("[%s] delete must require confirmation first, got %q", mode, deletedSessID)
			}
			if !tt.HasText("确认删除对话") {
				t.Fatalf("[%s] expected delete confirmation dialog text", mode)
			}
			if err := tt.Click("确认删除"); err != nil {
				t.Fatalf("[%s] click confirm delete failed: %v", mode, err)
			}
			tt.Frame()
			if newSessRepo != "D:/repo/alpha" || removedRepo != "D:/repo/alpha" || deletedSessID != "s1" {
				t.Fatalf("[%s] unexpected hover action callbacks: new=%q remove=%q del=%q", mode, newSessRepo, removedRepo, deletedSessID)
			}

			// Collapse & expand group and sidebar.
			if !tt.HasText("补齐测试") {
				t.Fatalf("[%s] expected non-active session visible before collapsing group", mode)
			}
			if err := tt.Click("折叠分组:alpha"); err != nil {
				t.Fatalf("[%s] collapse group failed: %v", mode, err)
			}
			tt.Frame()
			if !st.ClosedGroups.Peek()["D:/repo/alpha"] {
				t.Fatalf("[%s] expected ClosedGroups[\"D:/repo/alpha\"] true when collapsed", mode)
			}
			if tt.HasText("补齐测试") {
				t.Fatalf("[%s] expected session hidden when group collapsed", mode)
			}
			if err := tt.Click("折叠分组:alpha"); err != nil {
				t.Fatalf("[%s] expand group failed: %v", mode, err)
			}
			tt.Frame()
			if !tt.HasText("补齐测试") {
				t.Fatalf("[%s] expected non-active session visible after re-expanding group", mode)
			}

			// Footer theme toggle & settings button.
			if err := tt.Click("切换外观主题"); err != nil {
				t.Fatalf("[%s] click theme toggle failed: %v", mode, err)
			}
			tt.Frame()
			if themeToggles != 1 || st.ThemeMode.Peek() != NextThemeMode(mode) {
				t.Fatalf("[%s] theme toggle mismatch: count=%d mode=%q", mode, themeToggles, st.ThemeMode.Peek())
			}
			if err := tt.Click("设置"); err != nil {
				t.Fatalf("[%s] click settings failed: %v", mode, err)
			}
			if settingsOpened != 1 {
				t.Fatalf("[%s] expected settingsOpened=1, got %d", mode, settingsOpened)
			}

			// Collapse and re-expand sidebar.
			if err := tt.Click("收起左侧栏"); err != nil {
				t.Fatalf("[%s] collapse sidebar failed: %v", mode, err)
			}
			tt.Frame()
			if !st.LeftCollapsed.Peek() {
				t.Fatalf("[%s] expected LeftCollapsed true", mode)
			}
			if err := tt.Click("展开左侧栏"); err != nil {
				t.Fatalf("[%s] expand sidebar failed: %v", mode, err)
			}
			tt.Frame()
			if st.LeftCollapsed.Peek() {
				t.Fatalf("[%s] expected LeftCollapsed false", mode)
			}

			if u := tt.Untracked(); len(u) != 0 {
				t.Fatalf("[%s] untracked reads: %v", mode, u)
			}
			if w := tt.OwnedWrites(); len(w) != 0 {
				t.Fatalf("[%s] owned writes: %v", mode, w)
			}
		})
	}
}

func TestM5ProjectHomeLightAndDark(t *testing.T) {
	for _, mode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(mode, func(t *testing.T) {
			st := newM5NavTestState()
			st.ThemeMode.Set(mode)

			var addedProj, selectedSess, termDir string
			sh := NewWorkbenchShell(st, Actions{
				OnAddProject:    func() { addedProj = "called" },
				OnSelectSession: func(id string) { selectedSess = id },
				OnOpenTerminal:  func(dir string) { termDir = dir },
			})

			tt := ui.NewTester(sh.Render, 1280, 860)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()

			// Empty state without SelectedRepo.
			for _, want := range []string{"dfs-flow 工作台", "主河道只读护栏", "并行隔离支流", "多 Agent 协同", "添加项目"} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] missing empty welcome text %q in %v", mode, want, tt.Texts())
				}
			}
			if err := tt.Click("添加项目"); err != nil {
				t.Fatalf("[%s] click add project failed: %v", mode, err)
			}
			if addedProj != "called" {
				t.Fatalf("[%s] expected OnAddProject invoked", mode)
			}

			// Switch to SelectedRepo with dirty working tree & recent sessions.
			st.ProjectInfo.Set(&app.ProjectInfo{
				Repo:    "D:/repo/alpha",
				Name:    "alpha",
				Branch:  "feat/polish",
				Clean:   false,
				Profile: app.RepoProfile{Stack: "go", SuggestedVerify: []string{"go test ./..."}},
			})
			st.SelectedRepo.Set("D:/repo/alpha")
			tt.Frame()

			for _, want := range []string{"feat/polish", "有未提交改动", "技术栈 · GO", "默认验证 · go test ./...", "本项目最近对话（2）", "新建空白对话"} {
				if !tt.HasText(want) {
					t.Fatalf("[%s] missing ProjectHome text %q in %v", mode, want, tt.Texts())
				}
			}
			if err := tt.Click("终端"); err != nil {
				t.Fatalf("[%s] click terminal button failed: %v", mode, err)
			}
			if termDir != "D:/repo/alpha" {
				t.Fatalf("[%s] expected OnOpenTerminal(D:/repo/alpha), got %q", mode, termDir)
			}
			if err := tt.Click("补齐测试"); err != nil {
				t.Fatalf("[%s] click recent session failed: %v", mode, err)
			}
			if selectedSess != "s2" {
				t.Fatalf("[%s] expected OnSelectSession(s2), got %q", mode, selectedSess)
			}

			if u := tt.Untracked(); len(u) != 0 {
				t.Fatalf("[%s] untracked reads: %v", mode, u)
			}
			if w := tt.OwnedWrites(); len(w) != 0 {
				t.Fatalf("[%s] owned writes: %v", mode, w)
			}
		})
	}
}
