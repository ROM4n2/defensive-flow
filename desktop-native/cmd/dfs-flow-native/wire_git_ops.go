package main

import (
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

const focusRefreshCooldown = 2 * time.Second

func (w *runtimeWiring) gitOpsActions() views.GitOpsActions {
	return views.GitOpsActions{
		OnStageFile: func(path string) {
			w.runWorkingTreeGitOp("暂存 "+path, func(repo string) (app.WorkingTreeDiffResult, error) {
				return w.ctrl.StageWorkingTreeFile(app.WorkingTreeFileActionRequest{Repo: repo, Path: path})
			})
		},
		OnUnstageFile: func(path string) {
			w.runWorkingTreeGitOp("取消暂存 "+path, func(repo string) (app.WorkingTreeDiffResult, error) {
				return w.ctrl.UnstageWorkingTreeFile(app.WorkingTreeFileActionRequest{Repo: repo, Path: path})
			})
		},
		OnApplyDiffHunk: func(path, patch, mode string) {
			w.applyDiffHunkAsync(path, patch, mode)
		},
		OnRefreshPR: func() {
			w.refreshPRStatusAsync()
		},
		OnOpenPRURL: func(rawURL string) {
			w.openSafePRURL(rawURL)
		},
		OnCopyPRDraft: func() {
			w.copyPRDraftAsync()
		},
		OnStageAll: func() {
			w.runWorkingTreeGitOp("全部暂存", func(repo string) (app.WorkingTreeDiffResult, error) {
				return w.ctrl.StageAllWorkingTree(repo)
			})
		},
		OnUnstageAll: func() {
			w.runWorkingTreeGitOp("全部取消暂存", func(repo string) (app.WorkingTreeDiffResult, error) {
				return w.ctrl.UnstageAllWorkingTree(repo)
			})
		},
		OnCommitStaged: func(msg string) {
			w.commitStagedAsync(msg)
		},
		OnLoadBranches: func() {
			w.loadBranchesAsync(w.activeRepo())
		},
		OnSwitchBranch: func(branch string) {
			w.switchBranchAsync(branch)
		},
		OnCreateBranch: func(name string) {
			w.createBranchAsync(name)
		},
		OnLoadStashes: func() {
			w.loadStashesAsync(w.activeRepo())
		},
		OnPushStash: func(message string, includeUntracked bool) {
			w.pushStashAsync(message, includeUntracked)
		},
		OnApplyStash: func(ref string) {
			w.applyOrPopStashAsync(ref, false)
		},
		OnPopStash: func(ref string) {
			w.applyOrPopStashAsync(ref, true)
		},
		OnDropStash: func(ref string) {
			w.dropStashAsync(ref)
		},
		OnOpenWorktrees: func() {
			w.openWorktreesAsync()
		},
		OnRefreshWT: func() {
			w.refreshWorktreesAsync(w.activeRepo())
		},
		OnRemoveWorktree: func(path string, force, deleteBranch bool) {
			w.removeWorktreeAsync(path, force, deleteBranch)
		},
		OnPruneWorktrees: func() {
			w.pruneWorktreesAsync()
		},
	}
}

func (w *runtimeWiring) runWorkingTreeGitOp(_ string, fn func(repo string) (app.WorkingTreeDiffResult, error)) {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.GitOpBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.GitOpBusy.Set(false) })
		wt, err := fn(repo)
		if err != nil {
			return
		}
		cp := wt
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.Inspector.WTDiff.Set(&cp)
				w.st.Inspector.LastRefreshedAt.Set(w.stampRefreshed())
			}
		})
	})
}

func (w *runtimeWiring) commitStagedAsync(msg string) {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.GitOpBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.GitOpBusy.Set(false) })
		_, wt, err := w.ctrl.CommitStagedChanges(app.CommitWorkingTreeRequest{Repo: repo, Message: msg})
		if err != nil {
			return
		}
		cp := wt
		w.post(func() {
			w.st.GitOps.CommitMessage.Set("")
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.Inspector.WTDiff.Set(&cp)
				w.st.Inspector.LastRefreshedAt.Set(w.stampRefreshed())
			}
		})
		w.loadGraphAsync(repo)
	})
}

func (w *runtimeWiring) refreshActiveRepoOnFocus() {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil {
		return
	}
	now := time.Now().UnixNano()
	prev := w.lastFocusRefreshNs.Load()
	if prev > 0 && time.Duration(now-prev) < focusRefreshCooldown {
		return
	}
	if !w.lastFocusRefreshNs.CompareAndSwap(prev, now) {
		return
	}
	w.loadWTDiffAsync(repo)
	w.loadGraphAsync(repo)
}
