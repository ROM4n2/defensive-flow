package views

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestSessionForkButtonAndACPSessionsModal(t *testing.T) {
	st := NewUIState()
	var forkedSID, forkedMsg, attachedID, attachedTitle string
	sh := NewWorkbenchShell(st, Actions{
		NavigationActions: NavigationActions{
			OnForkSession: func(sid, msgID string) {
				forkedSID = sid
				forkedMsg = msgID
			},
			OnAttachACPSession: func(rid, title string) {
				attachedID = rid
				attachedTitle = title
			},
		},
	})
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "sess-1", Repo: "D:/demo", RepoName: "demo", Title: "Demo", ProfileID: "coord"},
		Messages: []app.SessionMessage{
			{ID: "msg-1", Sender: "user", Content: "hello"},
			{ID: "msg-2", Sender: "assistant", Content: "world", Status: "completed"},
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("分叉对话:msg-2"); err != nil {
		t.Fatalf("click fork button failed: %v", err)
	}
	if forkedSID != "sess-1" || forkedMsg != "msg-2" {
		t.Fatalf("unexpected fork callback sid=%q msg=%q", forkedSID, forkedMsg)
	}

	st.Nav.ACPSessionsSupported.Set(true)
	st.Nav.ACPSessionsList.Set([]workflow.RemoteACPSession{
		{SessionID: "rem-99", Title: "Remote Bugfix", UpdatedAt: "2026-12-31T10:00:00Z"},
	})
	st.Nav.ACPSessionsOpen.Set(true)
	tt.Frame()

	if err := tt.Click("挂载远端会话:rem-99"); err != nil {
		t.Fatalf("click remote session failed: %v", err)
	}
	if attachedID != "rem-99" || attachedTitle != "Remote Bugfix" {
		t.Fatalf("unexpected attach callback id=%q title=%q", attachedID, attachedTitle)
	}
}

func TestProjectHomeExternalSessionsRenderAndAttach(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set("D:/demo")
	var gotRepo, gotProfile, gotID, gotTitle string
	sh := NewWorkbenchShell(st, Actions{
		NavigationActions: NavigationActions{
			OnAttachExternalSession: func(repo, profileID, remoteSessionID, title string) {
				gotRepo = repo
				gotProfile = profileID
				gotID = remoteSessionID
				gotTitle = title
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	// Empty state should stay silent.
	if err := tt.Click("接力外部会话:ext-1"); err == nil {
		t.Fatalf("expected external session row to be hidden when empty")
	}

	st.Nav.ExternalSessions.Set([]app.ExternalSessionItem{
		{
			Source:          "codebuddy",
			SourceLabel:     "CodeBuddy",
			ProfileID:       "codebuddy-acp",
			RemoteSessionID: "ext-1",
			Title:           "外部排查任务",
			Repo:            "D:/demo",
			UpdatedAt:       "2027-01-01T12:00:00Z",
		},
	})
	tt.Frame()

	if err := tt.Click("接力外部会话:ext-1"); err != nil {
		t.Fatalf("click external session failed: %v", err)
	}
	if gotRepo != "D:/demo" || gotProfile != "codebuddy-acp" || gotID != "ext-1" || gotTitle != "外部排查任务" {
		t.Fatalf("unexpected attach callback repo=%q profile=%q id=%q title=%q", gotRepo, gotProfile, gotID, gotTitle)
	}
}

func TestSidebarArchivedProjectsRenderAndRestore(t *testing.T) {
	st := NewUIState()
	st.ArchivedProjects.Set([]app.ProjectGroup{
		{Repo: "D:/repo/alpha", RepoName: "alpha", Registered: false},
	})
	st.Sessions.Set([]app.SessionSummary{
		{ID: "arch-1", Repo: "D:/repo/alpha", RepoName: "alpha", Title: "归档的历史对话", ProfileID: "codex-cli"},
	})
	var restoredRepo string
	sh := NewWorkbenchShell(st, Actions{
		OnRestoreProject: func(repo string) { restoredRepo = repo },
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("已归档项目（1）") {
		t.Fatalf("expected archived section header, got %v", tt.Texts())
	}
	if tt.HasText("归档的历史对话") {
		t.Fatalf("expected archived sessions hidden until group expanded")
	}
	if err := tt.Click("展开归档项目:alpha"); err != nil {
		t.Fatalf("expand archived group failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("归档的历史对话") {
		t.Fatalf("expected archived session visible after expand, got %v", tt.Texts())
	}
	if err := tt.Click("恢复项目:alpha"); err != nil {
		t.Fatalf("click restore project failed: %v", err)
	}
	if restoredRepo != "D:/repo/alpha" {
		t.Fatalf("unexpected restored repo %q", restoredRepo)
	}
}

func TestSidebarExternalSessionsSettingAndAttach(t *testing.T) {
	st := NewUIState()
	st.Projects.Set([]app.ProjectGroup{
		{Repo: "D:/repo/alpha", RepoName: "alpha", Registered: true},
	})
	item := app.ExternalSessionItem{
		Source:          "codex",
		SourceLabel:     "Codex",
		ProfileID:       "codex-acp",
		RemoteSessionID: "ext-9",
		Title:           "侧栏接力任务",
		Repo:            "D:/repo/alpha",
		UpdatedAt:       "2027-01-01T12:00:00Z",
	}
	st.SidebarExternalSessions.Set(map[string][]app.ExternalSessionItem{
		"D:/repo/alpha": {item},
	})
	var gotRepo, gotProfile, gotID, gotTitle, refreshedRepo string
	sh := NewWorkbenchShell(st, Actions{
		NavigationActions: NavigationActions{
			OnAttachExternalSession: func(repo, profileID, remoteSessionID, title string) {
				gotRepo = repo
				gotProfile = profileID
				gotID = remoteSessionID
				gotTitle = title
			},
			OnRefreshExternalSessions: func(repo string) { refreshedRepo = repo },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	if tt.HasText("外部会话（1）") {
		t.Fatalf("sidebar external sessions must stay hidden while setting is off")
	}
	st.Admin.SettingsSidebarExternal.Set(true)
	tt.Frame()
	if !tt.HasText("侧栏接力任务") {
		t.Fatalf("expected sidebar external session title visible, got %v", tt.Texts())
	}
	if err := tt.Click("侧栏外部会话:ext-9"); err != nil {
		t.Fatalf("click sidebar external session failed: %v", err)
	}
	if gotRepo != "D:/repo/alpha" || gotProfile != "codex-acp" || gotID != "ext-9" || gotTitle != "侧栏接力任务" {
		t.Fatalf("unexpected attach callback repo=%q profile=%q id=%q title=%q", gotRepo, gotProfile, gotID, gotTitle)
	}
	if err := tt.Click("刷新侧栏外部会话:alpha"); err != nil {
		t.Fatalf("click refresh sidebar external sessions failed: %v", err)
	}
	if refreshedRepo != "D:/repo/alpha" {
		t.Fatalf("unexpected refreshed repo %q", refreshedRepo)
	}
}

func TestSettingsModalSidebarExternalCheckboxSubmitsToggle(t *testing.T) {
	st := NewUIState()
	st.Admin.SyncSettings(app.WorkbenchSettings{})
	var saved *app.UpdateSettingsRequest
	sh := NewWorkbenchShell(st, Actions{
		AdminActions: AdminActions{
			OnSaveSettings: func(req app.UpdateSettingsRequest) {
				cp := req
				saved = &cp
			},
		},
	})
	st.Admin.SettingsOpen.Set(true)
	tt := ui.NewTester(sh.Render, 1280, 900)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("侧栏常驻显示外部会话开关"); err != nil {
		t.Fatalf("click sidebar external checkbox failed: %v", err)
	}
	tt.Frame()
	if !st.Admin.SettingsSidebarExternal.Peek() {
		t.Fatalf("expected sidebar external draft toggled true")
	}
	if err := tt.Click("保存设置"); err != nil {
		t.Fatalf("click save settings failed: %v", err)
	}
	if saved == nil || saved.SidebarExternalSessions == nil || !*saved.SidebarExternalSessions {
		t.Fatalf("expected SidebarExternalSessions=true submitted, got %+v", saved)
	}
}
