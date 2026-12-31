package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func TestGitBranchStashAndWorktreeModal(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set("repo")
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo", RepoName: "demo", Title: "GIT", ProfileID: "coord"},
	})
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(1)
	st.Inspector.DiffSourceMode.Set("working")
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{Repo: "repo", Branch: "main"})
	st.GitOps.Branches.Set([]app.BranchEntry{
		{Name: "main", Current: true, Ahead: 2, Behind: 1},
		{Name: "feat/search", Remote: false},
		{Name: "origin/main", Remote: true},
	})
	st.GitOps.Stashes.Set([]app.StashEntry{
		{Ref: "stash@{0}", ShortSHA: "abcdef1", Message: "wip note", Index: 0},
	})
	st.GitOps.Worktrees.Set([]app.ManagedWorktree{
		{WorktreeInfo: workspace.WorktreeInfo{Path: "D:/repo", Branch: "main", IsMain: true}, Removable: false, RefusalCode: "main_worktree", RefusalReason: "主工作区不可移除"},
		{WorktreeInfo: workspace.WorktreeInfo{Path: "D:/wt-run", Branch: "dfs/wb-run"}, ActiveTurn: true, ManagedByFlow: true, Removable: false, RefusalCode: "active_tributary", RefusalReason: "支流正在运行"},
		{WorktreeInfo: workspace.WorktreeInfo{Path: "D:/wt-dirty", Branch: "dfs/wb-dirty", Dirty: true, DirtyFiles: 2}, ManagedByFlow: true, Removable: true, RefusalCode: "dirty"},
	})

	var createdBranch, poppedRef, droppedRef, removedPath string
	var removedForce, removedDelBranch bool
	sh := NewWorkbenchShell(st, Actions{
		GitOpsActions: GitOpsActions{
			OnCreateBranch:   func(name string) { createdBranch = name },
			OnPopStash:       func(ref string) { poppedRef = ref },
			OnDropStash:      func(ref string) { droppedRef = ref },
			OnRemoveWorktree: func(path string, force, del bool) { removedPath = path; removedForce = force; removedDelBranch = del },
		},
	})
	tt := ui.NewTester(sh.Render, 1320, 860)
	defer tt.Close()
	tt.Frame()

	// 干净仓库依然显示分支/暂存栈/Worktrees 入口。
	if !tt.HasText("main ↑2 ↓1") || !tt.HasText("暂存栈 (1)") || !tt.HasText("Worktrees") {
		t.Fatalf("expected clean-repo git controls, texts=%v", tt.Texts())
	}

	// 打开分支选择器并创建新分支。
	if err := tt.Click("切换或新建分支"); err != nil {
		t.Fatalf("open branch popover: %v", err)
	}
	tt.Frame()
	st.GitOps.BranchQuery.Set("feat/new-one")
	tt.Frame()
	if err := tt.Click("创建分支"); err != nil {
		t.Fatalf("click create branch: %v", err)
	}
	if createdBranch != "feat/new-one" {
		t.Fatalf("expected createdBranch=feat/new-one, got %q", createdBranch)
	}

	// 打开暂存栈并触发弹出和删除确认。
	if err := tt.Click("打开暂存栈"); err != nil {
		t.Fatalf("open stash popover: %v", err)
	}
	tt.Frame()
	if err := tt.Click("弹出暂存:stash@{0}"); err != nil {
		t.Fatalf("pop stash: %v", err)
	}
	if poppedRef != "stash@{0}" {
		t.Fatalf("expected poppedRef=stash@{0}, got %q", poppedRef)
	}
	if err := tt.Click("删除暂存:stash@{0}"); err != nil {
		t.Fatalf("drop stash click: %v", err)
	}
	tt.Frame()
	if err := tt.Click("确认删除"); err != nil {
		t.Fatalf("confirm drop stash: %v", err)
	}
	if droppedRef != "stash@{0}" {
		t.Fatalf("expected droppedRef=stash@{0}, got %q", droppedRef)
	}

	// 打开 Worktree 弹窗：验证主工作区/运行中禁用、脏工作树强删确认。
	if err := tt.Click("管理 Worktrees"); err != nil {
		t.Fatalf("open worktrees modal: %v", err)
	}
	tt.Frame()
	if err := tt.Click("切换同时删除分支"); err != nil {
		t.Fatalf("toggle delete branch: %v", err)
	}
	if err := tt.Click("清理Worktree:D:/repo"); err != nil {
		t.Fatalf("click disabled main worktree clean button: %v", err)
	}
	tt.Frame()
	if st.GitOps.WorktreeRemoveDialogOpen.Peek() || st.GitOps.PendingRemoveWorktree.Peek() != nil {
		t.Fatal("main worktree clean button must be disabled and must not open confirm dialog")
	}
	if err := tt.Click("清理Worktree:D:/wt-run"); err != nil {
		t.Fatalf("click disabled active tributary clean button: %v", err)
	}
	tt.Frame()
	if st.GitOps.WorktreeRemoveDialogOpen.Peek() || st.GitOps.PendingRemoveWorktree.Peek() != nil {
		t.Fatal("active tributary worktree clean button must be disabled and must not open confirm dialog")
	}
	if err := tt.Click("清理Worktree:D:/wt-dirty"); err != nil {
		t.Fatalf("click dirty worktree clean: %v", err)
	}
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "强制移除") {
		t.Fatalf("expected force remove warning in dialog: %v", tt.Texts())
	}
	if err := tt.Click("确认清理"); err != nil {
		t.Fatalf("confirm remove worktree: %v", err)
	}
	if removedPath != "D:/wt-dirty" || !removedForce || !removedDelBranch {
		t.Fatalf("unexpected remove args: path=%q force=%v del=%v", removedPath, removedForce, removedDelBranch)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
