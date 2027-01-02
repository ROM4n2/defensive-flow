package main

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestWireBackgroundPermissionsPasteCollapseAndArchive(t *testing.T) {
	st := views.NewUIState()
	st.Sessions.Set([]app.SessionSummary{
		{ID: "s1", Repo: "repo-a", RepoName: "demo", Title: "active"},
		{ID: "s2", Repo: "repo-a", RepoName: "demo", Title: "bg"},
	})
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo-a", RepoName: "demo", Title: "active"},
	})
	w := newRuntimeWiring(st, &closeGuard{}, nil)
	w.setTargetSession("s1")

	// 1. 后台权限推送应同步至 PendingPermsBySession，但不污染当前 s1 的 PendingPermissions。
	w.applyAllPermissionsUpdate(map[string][]workflow.PermissionPrompt{
		"s2": {{RequestID: "p-bg", SessionKey: "s2", Title: "write"}},
	})
	if len(st.Controls.PendingPermissions.Peek()) != 0 {
		t.Fatal("background session permission must not leak into active session banner")
	}
	if len(st.Controls.PendingPermsBySession.Peek()["s2"]) != 1 {
		t.Fatal("expected background permission recorded in PendingPermsBySession")
	}

	// 2. 长粘贴文本折叠为芯片，短文本不拦截。
	if w.handleClipboardPaste("s1:main", "short text") {
		t.Fatal("short text must not collapse")
	}
	longText := "l1\nl2\nl3\nl4\nl5\nl6\nl7"
	if !w.handleClipboardPaste("s1:main", longText) {
		t.Fatal("long text must collapse into snippet chip")
	}
	snips := st.Media.SnippetsForLanePeek("s1:main")
	if len(snips) != 1 || snips[0].Lines != 7 {
		t.Fatalf("unexpected snippets: %+v", snips)
	}
	w.expandLaneSnippetToDraft("s1:main", snips[0].ID)
	if len(st.Media.SnippetsForLanePeek("s1:main")) != 0 || st.DraftMain.Peek() != longText {
		t.Fatalf("expected snippet expanded back to draft, got %q", st.DraftMain.Peek())
	}

	// 3. 归档当前活跃会话会退回项目主页且保留 SelectedRepo；跳转待处理优先非当前会话。
	if !controller.ShouldCollapsePastedText(longText) {
		t.Fatal("expected ShouldCollapsePastedText true")
	}
	w.toggleArchiveSession("s1", true)
	if st.ActiveSession.Peek() != nil || st.SelectedRepo.Peek() != "repo-a" {
		t.Fatalf("expected archiving active session to return to project home, got active=%v repo=%q", st.ActiveSession.Peek(), st.SelectedRepo.Peek())
	}
}
