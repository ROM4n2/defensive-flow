package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func TestWaveBGitBarSearchPinRenameAndInteractiveLaunch(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set("repo")
	st.Projects.Set([]app.ProjectGroup{{Repo: "repo", RepoName: "demo", Registered: true}})
	st.Sessions.Set([]app.SessionSummary{{ID: "s1", Repo: "repo", RepoName: "demo", Title: "主线会话", Pinned: true, ProfileID: "coord"}})
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo", RepoName: "demo", Title: "主线会话", Pinned: true, ProfileID: "coord"},
		Messages: []app.SessionMessage{
			{ID: "m1", Sender: "user", Content: "排查 timeout 问题"},
			{ID: "m2", Sender: "assistant", Content: "一切正常"},
		},
	})
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(1)
	st.Inspector.DiffSourceMode.Set("working")
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
		Repo:   "repo",
		Branch: "main",
		Files: []app.WorkingTreeFile{
			{Path: "a.go", Status: "M", Staged: true, Additions: 2},
			{Path: "b.go", Status: "M", Staged: false, Additions: 1},
		},
	})
	st.GitOps.CommitMessage.Set("feat: git ops")
	st.ChatFlow.ChatSearchOpen.Set(true)
	st.ChatFlow.ChatSearchQuery.Set("timeout")
	st.ChatFlow.ChatSearchOnlyMatches.Set(true)
	st.Terminal.Collapsed.Set(false)
	st.Terminal.TermRunOpen.Set(true)
	st.Terminal.TermRunCommand.Set("gh auth status")

	var stagedPath, unstagedPath, committedMsg, launchedCmd string
	var pinnedID string
	var pinnedVal bool
	sh := NewWorkbenchShell(st, Actions{
		GitOpsActions: GitOpsActions{
			OnStageFile:    func(p string) { stagedPath = p },
			OnUnstageFile:  func(p string) { unstagedPath = p },
			OnStageAll:     func() {},
			OnUnstageAll:   func() {},
			OnCommitStaged: func(m string) { committedMsg = m },
		},
		NavigationActions: NavigationActions{
			OnTogglePinSession: func(id string, pin bool) { pinnedID = id; pinnedVal = pin },
			OnRenameSession:    func(string, string) {},
		},
		TerminalActions: TerminalActions{
			OnStartInteractiveCommand: func(_, raw string) { launchedCmd = raw },
		},
	})
	tt := ui.NewTester(sh.Render, 1320, 860)
	tt.SetScale(1.5)
	tt.Frame()

	allText := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"已暂存 1 / 2", "提交", "置顶", "1 / 1", "排查 timeout 问题", "受控运行", "受控命令"} {
		if !strings.Contains(allText, want) {
			t.Fatalf("missing expected Wave B text %q in:\n%s", want, allText)
		}
	}
	if strings.Contains(allText, "一切正常") {
		t.Fatal("ChatSearchOnlyMatches should hide non-matching message")
	}

	tt.Click("暂存:b.go")
	tt.Click("取消暂存:a.go")
	tt.Click("提交暂存改动")
	tt.Click("取消置顶:主线会话")
	tt.Click("启动受控交互命令")
	tt.Frame()

	if stagedPath != "b.go" || unstagedPath != "a.go" || committedMsg != "feat: git ops" {
		t.Fatalf("unexpected git callbacks: stage=%q unstage=%q commit=%q", stagedPath, unstagedPath, committedMsg)
	}
	if pinnedID != "s1" || pinnedVal {
		t.Fatalf("unexpected pin callback: id=%q val=%v", pinnedID, pinnedVal)
	}
	if launchedCmd != "gh auth status" {
		t.Fatalf("unexpected interactive launch cmd: %q", launchedCmd)
	}
	if ut := tt.Untracked(); len(ut) > 0 {
		t.Fatalf("unexpected untracked signal reads: %+v", ut)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("unexpected owned signal writes: %+v", ow)
	}
}
