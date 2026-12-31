package main

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) openWorktreesAsync() {
	repo := w.activeRepo()
	if repo == "" {
		return
	}
	w.post(func() { w.st.GitOps.WorktreeModalOpen.Set(true) })
	w.refreshWorktreesAsync(repo)
}

func (w *runtimeWiring) refreshWorktreesAsync(repo string) {
	if repo == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.WorktreeBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.WorktreeBusy.Set(false) })
		res, err := w.ctrl.ListRepoWorktrees(repo)
		if err != nil {
			return
		}
		list := res.Worktrees
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Worktrees.Set(list)
			}
		})
	})
}

func (w *runtimeWiring) removeWorktreeAsync(path string, force, deleteBranch bool) {
	repo := w.activeRepo()
	if repo == "" || strings.TrimSpace(path) == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.WorktreeBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.WorktreeBusy.Set(false) })
		res, err := w.ctrl.RemoveRepoWorktree(app.RemoveRepoWorktreeRequest{
			Repo:         repo,
			WorktreePath: path,
			Force:        force,
			DeleteBranch: deleteBranch,
		})
		if err != nil {
			return
		}
		list := res.Worktrees
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Worktrees.Set(list)
			}
		})
		w.loadGraphAsync(repo)
	})
}

func (w *runtimeWiring) pruneWorktreesAsync() {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.WorktreeBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.WorktreeBusy.Set(false) })
		_, res, err := w.ctrl.PruneRepoWorktrees(repo)
		if err != nil {
			return
		}
		list := res.Worktrees
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Worktrees.Set(list)
			}
		})
		w.loadGraphAsync(repo)
	})
}
