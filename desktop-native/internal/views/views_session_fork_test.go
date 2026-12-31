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
