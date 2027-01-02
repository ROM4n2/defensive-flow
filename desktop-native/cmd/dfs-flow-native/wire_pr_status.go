package main

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) resetReviewAndPRForRepo() {
	w.pendingLineMu.Lock()
	w.pendingLineKey = ""
	w.pendingLineNum = 0
	w.pendingLineMu.Unlock()
	if w.st.GitOps != nil {
		w.st.GitOps.ViewedDiffHashes.Set(map[string]string{})
		w.st.GitOps.PRStatus.Set(nil)
		w.st.GitOps.PRLoading.Set(false)
		w.st.GitOps.PRPopoverOpen.Set(false)
	}
}

func (w *runtimeWiring) applyDiffHunkAsync(path, patch, mode string) {
	label := "已应用补丁块"
	switch mode {
	case "stage":
		label = "已暂存此块"
	case "unstage":
		label = "已取消暂存此块"
	case "discard":
		label = "已回滚此块"
	}
	w.runWorkingTreeGitOp(label, func(repo string) (app.WorkingTreeDiffResult, error) {
		if err := w.ctrl.ApplyWorkingTreePatch(app.WorkingTreePatchRequest{
			Repo:  repo,
			Path:  path,
			Patch: patch,
			Mode:  mode,
		}); err != nil {
			return app.WorkingTreeDiffResult{}, err
		}
		wt, err := w.ctrl.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: repo})
		if err == nil {
			w.post(func() { w.st.StatusNotice.Set(label + "：" + path) })
		}
		return wt, err
	})
}

func (w *runtimeWiring) refreshPRStatusAsync() {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil || w.st.GitOps == nil {
		return
	}
	w.post(func() { w.st.GitOps.PRLoading.Set(true) })
	w.runAsync(func() {
		defer w.post(func() { w.st.GitOps.PRLoading.Set(false) })
		st, err := w.ctrl.InspectRepoPRStatus(repo)
		if err != nil {
			return
		}
		cp := st
		w.post(func() {
			if strings.EqualFold(w.activeRepo(), repo) {
				w.st.GitOps.PRStatus.Set(&cp)
			}
		})
	})
}

func (w *runtimeWiring) openSafePRURL(rawURL string) {
	safeURL, ok := controller.ValidateSafeExternalURL(rawURL)
	if !ok {
		w.st.StatusNotice.Set("已拦截不安全的 PR 链接")
		return
	}
	if w.openExternalURLFn != nil {
		w.openExternalURLFn(safeURL)
		return
	}
	w.st.StatusNotice.Set("已拦截：当前环境未挂载浏览器打开器")
}

func (w *runtimeWiring) startTributaryFromBase(baseSHA, title, brief, worker string) {
	cur := w.st.ActiveSession.Peek()
	if cur == nil {
		return
	}
	sid := cur.Session.ID
	w.st.BranchLaunching.Set(true)
	w.runAsync(func() {
		defer w.post(func() { w.st.BranchLaunching.Set(false) })
		_, err := w.ctrl.StartTributary(app.StartTributaryRequest{
			SessionID: sid, BaseSHA: baseSHA, Title: title, Brief: brief, WorkerProfile: worker,
		})
		if err != nil {
			w.post(func() {
				if w.targetSession() != sid {
					return
				}
				w.st.BranchTitle.Set(title)
				w.st.BranchBrief.Set(brief)
				w.st.BranchBaseSHA.Set(baseSHA)
				w.st.ShowBranchDrawer.Set(true)
			})
			return
		}
		_, _ = w.ctrl.RefreshSessions("")
	})
}

func (w *runtimeWiring) copyPRDraftAsync() {
	repo := w.activeRepo()
	if repo == "" || w.ctrl == nil {
		return
	}
	w.runAsync(func() {
		draft, err := w.ctrl.BuildSanitizedPRDraft(repo)
		if err != nil || strings.TrimSpace(draft) == "" {
			return
		}
		w.post(func() {
			if w.copyTextFn != nil {
				w.copyTextFn(draft)
				w.st.StatusNotice.Set("已复制脱敏 PR 草稿（未执行任何外写）")
			}
		})
	})
}
