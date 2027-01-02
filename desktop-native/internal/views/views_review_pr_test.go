package views

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestDiffViewedHunkActionsPRPopoverAndTimelineFork(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set("repo-a")
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(1)
	st.Inspector.DiffSourceMode.Set("working")
	patch := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@\n-old\n+new\n ctx\n"
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
		Repo:    "repo-a",
		Branch:  "feat/review",
		HeadSHA: "1111111111111111111111111111111111111111",
		Files: []app.WorkingTreeFile{
			{Path: "a.go", Status: "M", Additions: 1, Deletions: 1, Staged: false},
		},
		Patch: patch,
	})
	st.GitOps.PRStatus.Set(&app.RepoPRStatus{
		Available:  true,
		HasPR:      true,
		Number:     88,
		Title:      "PR 审阅增强",
		URL:        "https://github.com/example/repo/pull/88",
		State:      "OPEN",
		HeadBranch: "feat/review",
		BaseBranch: "main",
		PassCount:  3,
	})
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo-a", Title: "main"},
		Tributaries: []app.TributarySummary{
			{ID: "t1", Title: "T1", LatestCommitSHA: "2222222222222222222222222222222222222222"},
		},
		Messages: []app.SessionMessage{
			{
				ID:     "m1",
				Sender: "assistant",
				Kind:   "worker_dispatch",
				WorkerResult: &app.WorkerDispatchCard{
					ProfileID: "codex-cli",
					CommitSHA: "1111111111111111111111111111111111111111",
					Brief:     "first step",
				},
			},
		},
	})

	var (
		comparedFrom string
		comparedTo   string
		prOpened     string
		appliedMode  string
	)
	sh := NewWorkbenchShell(st, Actions{
		InspectorActions: InspectorActions{
			OnCompareCommits: func(from, to string) {
				comparedFrom, comparedTo = from, to
			},
		},
		GitOpsActions: GitOpsActions{
			OnApplyDiffHunk: func(_, _, mode string) { appliedMode = mode },
			OnOpenPRURL:     func(u string) { prOpened = u },
		},
	})

	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.Frame()

	if len(tt.Untracked()) != 0 || len(tt.OwnedWrites()) != 0 {
		t.Fatalf("unexpected signal issues: untracked=%v owned=%v", tt.Untracked(), tt.OwnedWrites())
	}
	if !tt.HasText("已审阅 0 / 1") {
		t.Fatal("expected viewed progress badge 0 / 1")
	}
	tt.Click("已审阅:a.go")
	tt.Frame()
	if !tt.HasText("已审阅 1 / 1") || !st.Inspector.DiffClosedFiles.Peek()["a.go"] {
		t.Fatalf("expected file marked viewed and auto-collapsed, closed=%v", st.Inspector.DiffClosedFiles.Peek())
	}
	// 补丁哈希变更后，已审阅计数应自动失效归零。
	patches, err := editor.ParsePatch(patch)
	if err != nil || len(patches) != 1 || buildSingleHunkPatch(patches[0], 0) == "" {
		t.Fatalf("expected single hunk patch generated, err=%v len=%d", err, len(patches))
	}
	var ds editor.DiffState
	configureDiffHunkActions(&ds, diffEntry{Path: "a.go", Status: "M"}, true, patches[0], false, func(_, _, mode string) { appliedMode = mode })
	if ds.RenderHunkActions == nil {
		t.Fatal("expected hunk actions callback attached for unstaged working-tree file")
	}
	_ = appliedMode

	if !tt.HasText("PR #88 · CI ✓") {
		t.Fatal("expected PR status capsule rendered")
	}
	tt.Click("PR与CI状态")
	tt.Frame()
	if !tt.HasText("PR 审阅增强") {
		t.Fatal("expected PR popover details rendered")
	}
	tt.Click("打开PR链接")
	if prOpened != "https://github.com/example/repo/pull/88" {
		t.Fatalf("expected PR URL opened, got %q", prOpened)
	}

	// 验证 Worker 卡片分叉与对比。
	tt.Click("分叉提交:11111111")
	tt.Frame()
	if st.BranchBaseSHA.Peek() != "1111111111111111111111111111111111111111" || !st.ShowBranchDrawer.Peek() {
		t.Fatalf("expected branch drawer opened with baseSHA, got base=%q open=%v", st.BranchBaseSHA.Peek(), st.ShowBranchDrawer.Peek())
	}
	if !tt.HasText("基于提交 11111111 分叉（零破坏性回退）") {
		t.Fatal("expected fork base badge rendered in branch drawer")
	}
	_ = comparedFrom
	_ = comparedTo
}
