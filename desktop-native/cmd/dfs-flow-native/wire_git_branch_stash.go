package main

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) loadBranchesAsync(repo string) {
	if repo == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.BranchBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.BranchBusy.Set(false) })
		res, err := w.ctrl.ListBranches(repo)
		if err != nil {
			return
		}
		branches := res.Branches
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Branches.Set(branches)
			}
		})
	})
}

func (w *runtimeWiring) switchBranchAsync(branch string) {
	repo := w.activeRepo()
	if repo == "" || strings.TrimSpace(branch) == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.BranchBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.BranchBusy.Set(false) })
		res, wt, err := w.ctrl.SwitchBranch(app.SwitchBranchRequest{Repo: repo, Branch: branch})
		if err != nil {
			return
		}
		branches := res.Branches
		cp := wt
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Branches.Set(branches)
				w.st.Inspector.WTDiff.Set(&cp)
				w.st.Inspector.LastRefreshedAt.Set(w.stampRefreshed())
			}
		})
		w.loadGraphAsync(repo)
	})
}

func (w *runtimeWiring) createBranchAsync(name string) {
	repo := w.activeRepo()
	if repo == "" || strings.TrimSpace(name) == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.BranchBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.BranchBusy.Set(false) })
		res, wt, err := w.ctrl.CreateBranch(app.CreateBranchRequest{Repo: repo, Name: name})
		if err != nil {
			return
		}
		branches := res.Branches
		cp := wt
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Branches.Set(branches)
				w.st.Inspector.WTDiff.Set(&cp)
				w.st.Inspector.LastRefreshedAt.Set(w.stampRefreshed())
			}
		})
		w.loadGraphAsync(repo)
	})
}

func (w *runtimeWiring) loadStashesAsync(repo string) {
	if repo == "" || w.ctrl == nil {
		return
	}
	w.runAsync(func() {
		res, err := w.ctrl.ListStashes(repo)
		if err != nil {
			return
		}
		stashes := res.Stashes
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Stashes.Set(stashes)
			}
		})
	})
}

func (w *runtimeWiring) pushStashAsync(message string, includeUntracked bool) {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.GitOpBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.GitOpBusy.Set(false) })
		res, wt, err := w.ctrl.PushStash(app.PushStashRequest{
			Repo:             repo,
			Message:          message,
			IncludeUntracked: includeUntracked,
		})
		if err != nil {
			return
		}
		stashes := res.Stashes
		cp := wt
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Stashes.Set(stashes)
				w.st.Inspector.WTDiff.Set(&cp)
				w.st.Inspector.LastRefreshedAt.Set(w.stampRefreshed())
			}
		})
		w.loadGraphAsync(repo)
	})
}

func (w *runtimeWiring) applyOrPopStashAsync(ref string, pop bool) {
	repo := w.activeRepo()
	if repo == "" || strings.TrimSpace(ref) == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.GitOpBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.GitOpBusy.Set(false) })
		var (
			res app.ListStashesResult
			wt  app.WorkingTreeDiffResult
			err error
		)
		req := app.StashActionRequest{Repo: repo, Ref: ref}
		if pop {
			res, wt, err = w.ctrl.PopStash(req)
		} else {
			res, wt, err = w.ctrl.ApplyStash(req)
		}
		if err != nil {
			return
		}
		stashes := res.Stashes
		cp := wt
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Stashes.Set(stashes)
				w.st.Inspector.WTDiff.Set(&cp)
				w.st.Inspector.LastRefreshedAt.Set(w.stampRefreshed())
			}
		})
		w.loadGraphAsync(repo)
	})
}

func (w *runtimeWiring) dropStashAsync(ref string) {
	repo := w.activeRepo()
	if repo == "" || strings.TrimSpace(ref) == "" || w.ctrl == nil {
		return
	}
	w.post(func() { w.st.GitOps.GitOpBusy.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.GitOpBusy.Set(false) })
		res, err := w.ctrl.DropStash(app.StashActionRequest{Repo: repo, Ref: ref})
		if err != nil {
			return
		}
		stashes := res.Stashes
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.Stashes.Set(stashes)
			}
		})
	})
}
