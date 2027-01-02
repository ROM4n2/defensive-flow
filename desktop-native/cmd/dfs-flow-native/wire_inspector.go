package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) activeRepo() string {
	if cur := w.st.ActiveSession.Peek(); cur != nil && cur.Session.Repo != "" {
		return cur.Session.Repo
	}
	return w.st.SelectedRepo.Peek()
}

func (w *runtimeWiring) stampRefreshed() string {
	return time.Now().Format("15:04:05")
}

func (w *runtimeWiring) loadGraphAsync(repo string) {
	r := strings.TrimSpace(repo)
	if r == "" {
		return
	}
	seq := w.graphSeq.Add(1)
	insp := w.st.Inspector
	w.post(func() {
		if w.graphSeq.Load() != seq {
			return
		}
		insp.GraphLoading.Set(true)
		insp.GraphError.Set("")
	})
	w.runAsync(func() {
		defer w.post(func() {
			if w.graphSeq.Load() == seq {
				insp.GraphLoading.Set(false)
			}
		})
		g, err := w.ctrl.ReadRepoGitGraph(r, 80)
		w.post(func() {
			if w.graphSeq.Load() != seq || !strings.EqualFold(w.activeRepo(), r) {
				return
			}
			if err != nil {
				insp.GraphError.Set(err.Error())
				return
			}
			cp := g
			insp.Graph.Set(&cp)
			insp.LastRefreshedAt.Set(w.stampRefreshed())
		})
	})
}

func (w *runtimeWiring) loadWTDiffAsync(repo string) {
	r := strings.TrimSpace(repo)
	if r == "" {
		return
	}
	seq := w.wtDiffSeq.Add(1)
	insp := w.st.Inspector
	w.post(func() {
		if w.wtDiffSeq.Load() != seq {
			return
		}
		insp.WTLoading.Set(true)
		insp.WTError.Set("")
	})
	w.runAsync(func() {
		defer w.post(func() {
			if w.wtDiffSeq.Load() == seq {
				insp.WTLoading.Set(false)
			}
		})
		diff, err := w.ctrl.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: r})
		w.post(func() {
			if w.wtDiffSeq.Load() != seq || !strings.EqualFold(w.activeRepo(), r) {
				return
			}
			if err != nil {
				insp.WTError.Set(err.Error())
				return
			}
			cp := diff
			insp.WTDiff.Set(&cp)
			insp.LastRefreshedAt.Set(w.stampRefreshed())
		})
	})
}

func (w *runtimeWiring) loadCompareDiffAsync(repo, fromSHA, toSHA string) {
	r := strings.TrimSpace(repo)
	from := strings.TrimSpace(fromSHA)
	to := strings.TrimSpace(toSHA)
	if r == "" || from == "" || to == "" {
		return
	}
	seq := w.compareDiffSeq.Add(1)
	insp := w.st.Inspector
	w.post(func() {
		if w.compareDiffSeq.Load() != seq {
			return
		}
		insp.DiffLoading.Set(true)
		insp.DiffError.Set("")
	})
	w.runAsync(func() {
		defer w.post(func() {
			if w.compareDiffSeq.Load() == seq {
				insp.DiffLoading.Set(false)
			}
		})
		dv, err := w.ctrl.ReadRepoDiff(app.RepoDiffRequest{Repo: r, FromSHA: from, ToSHA: to})
		w.post(func() {
			if w.compareDiffSeq.Load() != seq || !strings.EqualFold(w.activeRepo(), r) {
				return
			}
			if err != nil {
				insp.DiffError.Set(err.Error())
				return
			}
			cp := dv
			insp.Diff.Set(&cp)
			insp.SelectedFromSHA.Set(dv.FromSHA)
			insp.SelectedToSHA.Set(dv.ToSHA)
			insp.LastRefreshedAt.Set(w.stampRefreshed())
		})
	})
}

// syncCompareDiffSilently 静默刷新 compare Diff，绝不抢占右栏当前 Tab 或开合状态。
func (w *runtimeWiring) syncCompareDiffSilently(repo, fromSHA, toSHA string) {
	if strings.TrimSpace(repo) == "" || strings.TrimSpace(fromSHA) == "" || strings.TrimSpace(toSHA) == "" {
		return
	}
	w.loadCompareDiffAsync(repo, fromSHA, toSHA)
}

func (w *runtimeWiring) inspectorActions() views.InspectorActions {
	insp := w.st.Inspector
	return views.InspectorActions{
		OnChangeInspectorTab: func(tabID string) {
			repo := w.activeRepo()
			switch tabID {
			case "diff":
				w.loadWTDiffAsync(repo)
				if insp.Graph.Peek() == nil {
					w.loadGraphAsync(repo)
				}
			case "files":
				if _, ok := insp.DirCache.Peek()[""]; !ok {
					w.loadDirAsync(repo, "")
				}
			case views.InspectorTabSideChat, views.InspectorTabPreview, views.InspectorTabTerminal:
				// 旁聊/预览/终端标签不触发 Git Graph 刷新。
				return
			default:
				if insp.Graph.Peek() == nil {
					w.loadGraphAsync(repo)
				}
			}
		},
		OnRefreshInspector: func() {
			repo := w.activeRepo()
			w.loadGraphAsync(repo)
			w.loadWTDiffAsync(repo)
			if insp.TabID() == "files" {
				w.loadDirAsync(repo, "")
			}
		},
		OnCompareCommits: func(fromSHA, toSHA string) {
			w.loadCompareDiffAsync(w.activeRepo(), fromSHA, toSHA)
		},
		OnDiscardWorkingTreeFile: w.discardWorkingTreeFileAsync,
		OnLoadCommitDetail:       w.loadCommitDetailAsync,
		OnOpenCommitInDiff: func(detail app.CommitDetail) {
			from := detail.SHA
			if len(detail.Parents) > 0 {
				from = detail.Parents[0]
			}
			insp.DiffSourceMode.Set("compare")
			insp.SetTabID("diff")
			insp.Collapsed.Set(false)
			w.loadCompareDiffAsync(w.activeRepo(), from, detail.SHA)
		},
		OnOpenRepoFile:  w.openRepoFileFromGraph,
		OnLoadDir:       w.loadDirAsync,
		OnSearchFiles:   w.searchFilesAsync,
		OnOpenFile:      w.openFileAsync,
		OnSaveFile:      w.saveFileAsync,
		OnQuoteEvidence: w.appendQuoteToCurrentLane,
		OnCopyText: func(text, label string) {
			if w.copyTextFn != nil {
				w.copyTextFn(text)
			}
			w.st.StatusNotice.Set("已复制：" + label)
		},
	}
}

func (w *runtimeWiring) discardWorkingTreeFileAsync(path string) {
	repo := w.activeRepo()
	if repo == "" || path == "" {
		return
	}
	insp := w.st.Inspector
	insp.DiscardingPath.Set(path)
	w.runAsync(func() {
		defer w.post(func() { insp.DiscardingPath.Set("") })
		res, err := w.ctrl.DiscardWorkingTreeFile(app.DiscardWorkingTreeFileRequest{Repo: repo, Path: path})
		if err != nil {
			return
		}
		w.post(func() {
			if !strings.EqualFold(w.activeRepo(), repo) {
				return
			}
			cp := res
			insp.WTDiff.Set(&cp)
			insp.LastRefreshedAt.Set(w.stampRefreshed())
			w.st.StatusNotice.Set(fmt.Sprintf("已回滚未提交改动：%s", path))
		})
	})
}

func (w *runtimeWiring) loadCommitDetailAsync(repo, sha string) {
	r := strings.TrimSpace(repo)
	if r == "" || sha == "" {
		return
	}
	seq := w.commitDetailSeq.Add(1)
	insp := w.st.Inspector
	w.post(func() {
		if w.commitDetailSeq.Load() != seq {
			return
		}
		insp.CommitDetailLoading.Set(true)
		insp.CommitDetailError.Set("")
	})
	w.runAsync(func() {
		defer w.post(func() {
			if w.commitDetailSeq.Load() == seq {
				insp.CommitDetailLoading.Set(false)
			}
		})
		detail, err := w.ctrl.ReadCommitDetail(r, sha)
		w.post(func() {
			if w.commitDetailSeq.Load() != seq || !strings.EqualFold(w.activeRepo(), r) {
				return
			}
			if err != nil {
				insp.CommitDetailError.Set(err.Error())
				return
			}
			next := cloneCommitMap(insp.CommitDetailCache.Peek())
			next[sha] = detail
			insp.CommitDetailCache.Set(next)
		})
	})
}

func (w *runtimeWiring) appendQuoteToCurrentLane(q controller.EvidenceQuote) {
	sid := w.targetSession()
	if sid == "" {
		if cur := w.st.ActiveSession.Peek(); cur != nil {
			sid = cur.Session.ID
		}
	}
	if sid == "" {
		return
	}
	lane := w.st.ActiveLane.Peek()
	if lane == "" {
		lane = "main"
	}
	laneKey := sid + ":" + lane
	if !w.st.Delivery.AddQuote(laneKey, q) {
		w.st.StatusNotice.Set("该片段已在草稿引用中")
		return
	}
	if lane == "main" {
		w.st.DraftMain.Set(controller.AppendQuoteToDraft(w.st.DraftMain.Peek(), q))
	} else {
		w.st.DraftTrib.Set(controller.AppendQuoteToDraft(w.st.DraftTrib.Peek(), q))
	}
	w.st.StatusNotice.Set("已引用到草稿（未自动发送）")
}
