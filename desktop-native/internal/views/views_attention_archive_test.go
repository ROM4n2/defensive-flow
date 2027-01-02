package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestSidebarAttentionQueueArchivedSessionsAndSnippets(t *testing.T) {
	st := NewUIState()
	st.Projects.Set([]app.ProjectGroup{{Repo: "repo-a", RepoName: "demo"}})
	st.Sessions.Set([]app.SessionSummary{
		{ID: "s1", Repo: "repo-a", RepoName: "demo", Title: "当前活跃对话", ProfileID: "codex-acp"},
		{ID: "s2", Repo: "repo-a", RepoName: "demo", Title: "后台审批会话", ProfileID: "opencode-acp"},
		{ID: "s3", Repo: "repo-a", RepoName: "demo", Title: "已归档旧会话", ProfileID: "agy-acp", Archived: true},
	})
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo-a", RepoName: "demo", Title: "当前活跃对话", ProfileID: "codex-acp"},
	})
	st.Controls.PendingPermsBySession.Set(map[string][]workflow.PermissionPrompt{
		"s2": {{RequestID: "perm-1", SessionKey: "s2", Title: "write"}},
	})
	st.Media.SetSnippetsForLane("s1:main", []controller.PastedSnippet{
		controller.NewPastedSnippet("sn-1", "line1\nline2\nline3\nline4\nline5\nline6"),
	})

	var (
		selectedID   string
		unarchivedID string
		sentPrompt   string
		expandedID   string
	)
	sh := NewWorkbenchShell(st, Actions{
		OnSelectSession: func(id string) { selectedID = id },
		OnSendMain:      func(msg, _ string) { sentPrompt = msg },
		NavigationActions: NavigationActions{
			OnToggleArchiveSession: func(id string, archived bool) {
				if !archived {
					unarchivedID = id
				}
			},
		},
		ComposerMediaActions: ComposerMediaActions{
			OnExpandSnippetToDraft: func(_, id string) { expandedID = id },
		},
	})

	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	if len(tt.Untracked()) != 0 || len(tt.OwnedWrites()) != 0 {
		t.Fatalf("unexpected signal issues: untracked=%v owned=%v", tt.Untracked(), tt.OwnedWrites())
	}
	if !tt.HasText("待处理队列 (1)") || !tt.HasText("1 项权限待审批") {
		t.Fatal("expected global attention queue rendered for background session")
	}
	tt.Click("处理待办:后台审批会话")
	if selectedID != "s2" {
		t.Fatalf("expected clicking attention item to select s2, got %q", selectedID)
	}
	if !tt.HasText("已归档对话 (1)") || tt.HasText("已归档旧会话") {
		t.Fatal("expected archived session hidden under collapsed section")
	}
	tt.Click("切换已归档对话")
	tt.Frame()
	if !tt.HasText("已归档旧会话") {
		t.Fatal("expected archived session visible after expand")
	}
	tt.Click("取消归档:已归档旧会话")
	if unarchivedID != "s3" {
		t.Fatalf("expected restore callback for s3, got %q", unarchivedID)
	}

	if !tt.HasText("粘贴片段 · 6 行") {
		t.Fatal("expected pasted snippet chip rendered")
	}
	tt.Click("预览片段:sn-1")
	tt.Frame()
	if !tt.HasText("line1") || !tt.HasText("line6") {
		t.Fatal("expected snippet preview text visible")
	}
	tt.Click("展开片段:sn-1")
	if expandedID != "sn-1" {
		t.Fatalf("expected expand snippet callback, got %q", expandedID)
	}

	// 验证片段存在时可直接无草稿发送，并自动拼接完整内容后清空芯片。
	st.DraftMain.Set("请排查")
	tt.Frame()
	tt.Click("发送")
	tt.Frame()
	if !strings.Contains(sentPrompt, "请排查") || !strings.Contains(sentPrompt, "line6") {
		t.Fatalf("expected composed prompt containing draft and snippet, got %q", sentPrompt)
	}
	if len(st.Media.SnippetsForLanePeek("s1:main")) != 0 {
		t.Fatal("expected snippets cleared after send")
	}
}
