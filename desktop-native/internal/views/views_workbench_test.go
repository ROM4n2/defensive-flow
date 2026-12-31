package views

import (
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func TestM2SidebarProjectHomeCollapseAndCloseDialog(t *testing.T) {
	st := NewUIState()
	st.Projects.Set([]app.ProjectGroup{
		{Repo: "D:/repo/alpha", RepoName: "alpha", Registered: true, Profile: &app.RepoProfile{Stack: "go", SuggestedVerify: []string{"go test ./..."}}},
		{Repo: "D:/repo/beta", RepoName: "beta", Registered: false},
	})
	st.Sessions.Set([]app.SessionSummary{
		{ID: "s1", Repo: "D:/repo/alpha", RepoName: "alpha", Title: "重构控制器", ProfileID: "claude-code", UpdatedAt: time.Now()},
		{ID: "s2", Repo: "D:/repo/beta", RepoName: "beta", Title: "修补测试", ProfileID: "codex-cli", UpdatedAt: time.Now().Add(-2 * time.Hour)},
	})
	st.ProjectInfo.Set(&app.ProjectInfo{
		Repo:    "D:/repo/alpha",
		Name:    "alpha",
		Branch:  "main",
		Clean:   true,
		Profile: app.RepoProfile{Stack: "go", SuggestedVerify: []string{"go test ./..."}},
	})

	var selectedRepo, createdRepo, createdMsg, confirmedClose string
	sh := NewWorkbenchShell(st, Actions{
		OnSelectProject: func(repo string) {
			selectedRepo = repo
			st.SelectedRepo.Set(repo)
			st.ActiveSession.Set(nil)
		},
		OnNewSession: func(repo, opening string) {
			createdRepo = repo
			createdMsg = opening
		},
		OnConfirmClose: func() {
			confirmedClose = "aborted"
		},
		OnCancelClose: func() {
			confirmedClose = "waited"
		},
	})

	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	// Empty selected repo shows welcome prompt.
	if !tt.HasText("添加项目") || !tt.HasText("alpha") || !tt.HasText("重构控制器") {
		t.Fatalf("expected sidebar projects and sessions, got %v", tt.Texts())
	}

	// Collapse and expand project group.
	if err := tt.Click("折叠分组:alpha"); err != nil {
		t.Fatalf("click collapse group failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("重构控制器") {
		t.Fatalf("expected session hidden after collapsing alpha group")
	}
	if err := tt.Click("折叠分组:alpha"); err != nil {
		t.Fatalf("click expand group failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("重构控制器") {
		t.Fatalf("expected session visible after expanding alpha group")
	}

	// Select project switches center pane to ProjectHome.
	if err := tt.Click("alpha"); err != nil {
		t.Fatalf("click project alpha failed: %v", err)
	}
	tt.Frame()
	if selectedRepo != "D:/repo/alpha" || !tt.HasText("工作树干净") || !tt.HasText("go test ./...") {
		t.Fatalf("expected ProjectHome for alpha, selected=%q texts=%v", selectedRepo, tt.Texts())
	}

	// Fill opening prompt and start session.
	st.ProjectPrompt.Set("帮我梳理项目结构")
	tt.Frame()
	if err := tt.Click("开始对话"); err != nil {
		t.Fatalf("click start session failed: %v", err)
	}
	tt.Frame()
	if createdRepo != "D:/repo/alpha" || createdMsg != "帮我梳理项目结构" {
		t.Fatalf("unexpected new session call: repo=%q msg=%q", createdRepo, createdMsg)
	}

	// Collapse and expand left sidebar.
	if err := tt.Click("收起左侧栏"); err != nil {
		t.Fatalf("click collapse sidebar failed: %v", err)
	}
	tt.Frame()
	if !st.LeftCollapsed.Peek() {
		t.Fatal("expected LeftCollapsed true")
	}
	if err := tt.Click("展开左侧栏"); err != nil {
		t.Fatalf("click expand sidebar failed: %v", err)
	}
	tt.Frame()
	if st.LeftCollapsed.Peek() {
		t.Fatal("expected LeftCollapsed false")
	}

	// AlertDialog close confirmation shows Continue Waiting / Abort and Close.
	st.CloseConfirmOpen.Set(true)
	tt.Frame()
	if !tt.HasText("继续等待") || !tt.HasText("中止并关闭") {
		t.Fatalf("expected close confirm buttons, got %v", tt.Texts())
	}
	if err := tt.Click("中止并关闭"); err != nil {
		t.Fatalf("click abort and close failed: %v", err)
	}
	tt.Frame()
	if confirmedClose != "aborted" {
		t.Fatalf("expected OnConfirmClose invoked, got %q", confirmedClose)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
