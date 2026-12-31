package views

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func TestSessionSearchShortcutScopeAndJump(t *testing.T) {
	st := NewUIState()
	st.Projects.Set([]app.ProjectGroup{{Repo: "repo", RepoName: "demo", Registered: true}})
	var openCalls int
	var lastQuery string
	var lastRepoOnly bool
	var jumped app.SessionSearchHit

	sh := NewWorkbenchShell(st, Actions{
		NavigationActions: NavigationActions{
			OnOpenSessionSearch: func() { openCalls++ },
			OnSearchSessions: func(q string, repoOnly bool) {
				lastQuery = q
				lastRepoOnly = repoOnly
			},
			OnJumpSearchHit: func(hit app.SessionSearchHit) { jumped = hit },
		},
	})
	tt := ui.NewTester(sh.Render, 1320, 860)
	defer tt.Close()
	tt.Frame()

	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Frame()
	if !st.Nav.SessionSearchOpen.Peek() || openCalls != 1 {
		t.Fatalf("expected Ctrl+Shift+F to open session search, open=%v calls=%d", st.Nav.SessionSearchOpen.Peek(), openCalls)
	}

	st.Nav.SessionSearchQuery.Set("timeout")
	tt.Frame()
	if lastQuery != "timeout" || lastRepoOnly {
		t.Fatalf("unexpected search callback: query=%q repoOnly=%v", lastQuery, lastRepoOnly)
	}

	if err := tt.Click("仅搜索当前项目"); err != nil {
		t.Fatalf("click repo scope: %v", err)
	}
	tt.Frame()
	if !lastRepoOnly {
		t.Fatal("expected repoOnly=true after clicking scope toggle")
	}

	st.Nav.SessionSearchHits.Set([]app.SessionSearchHit{
		{
			SessionID:    "sess-1",
			SessionTitle: "超时诊断",
			RepoName:     "demo",
			LaneID:       "trib-1",
			LaneTitle:    "支流排查",
			MessageID:    "m1",
			Snippet:      "定位 timeout 根因",
			MatchCount:   2,
		},
	})
	tt.Frame()
	if err := tt.Click("搜索命中:sess-1:m1"); err != nil {
		t.Fatalf("click search hit: %v", err)
	}
	tt.Frame()
	if jumped.SessionID != "sess-1" || jumped.LaneID != "trib-1" || st.Nav.SessionSearchOpen.Peek() {
		t.Fatalf("unexpected jump result: %+v open=%v", jumped, st.Nav.SessionSearchOpen.Peek())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
