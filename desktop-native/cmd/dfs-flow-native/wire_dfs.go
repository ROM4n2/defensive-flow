package main

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) loadDFSStatusAsync(repo string) {
	r := strings.TrimSpace(repo)
	if r == "" {
		return
	}
	seq := w.dfsSeq.Add(1)
	w.dfsMu.Lock()
	if w.dfsInFlight {
		w.dfsDirty = true
		w.dfsDirtyRepo = r
		w.dfsDirtyEpoch = seq
		w.dfsMu.Unlock()
		return
	}
	w.dfsInFlight = true
	w.dfsMu.Unlock()

	dfs := w.st.DFS
	w.post(func() {
		if w.dfsSeq.Load() == seq && strings.EqualFold(w.activeRepo(), r) {
			dfs.Repo.Set(r)
			dfs.Loading.Set(true)
			dfs.Error.Set("")
		}
	})
	w.runAsync(func() {
		curRepo, curSeq := r, seq
		for {
			snapRepo, snapSeq := curRepo, curSeq
			st, err := w.ctrl.InspectDFSStatus(snapRepo)
			w.post(func() {
				if w.dfsSeq.Load() != snapSeq || !strings.EqualFold(w.activeRepo(), snapRepo) {
					return
				}
				dfs.Loading.Set(false)
				if err != nil {
					dfs.Error.Set(err.Error())
					return
				}
				cp := st
				dfs.Status.Set(&cp)
			})

			w.dfsMu.Lock()
			if !w.dfsDirty || w.isClosed() {
				w.dfsInFlight = false
				w.dfsMu.Unlock()
				return
			}
			curRepo = w.dfsDirtyRepo
			curSeq = w.dfsDirtyEpoch
			w.dfsDirty = false
			w.dfsDirtyRepo = ""
			w.dfsDirtyEpoch = 0
			nextRepo, nextSeq := curRepo, curSeq
			w.dfsMu.Unlock()
			w.post(func() {
				if w.dfsSeq.Load() == nextSeq && strings.EqualFold(w.activeRepo(), nextRepo) {
					dfs.Repo.Set(nextRepo)
					dfs.Loading.Set(true)
					dfs.Error.Set("")
				}
			})
		}
	})
}

func (w *runtimeWiring) dfsActions() views.DFSActions {
	return views.DFSActions{
		OnRefreshDFSStatus: func() {
			w.loadDFSStatusAsync(w.activeRepo())
		},
		OnRunDFSCommand: func(action string) {
			repo := w.activeRepo()
			dfs := w.st.DFS
			if repo == "" || dfs.RunningAction.Peek() != "" {
				return
			}
			seq := w.dfsSeq.Load()
			w.post(func() {
				dfs.RunningAction.Set(action)
				dfs.Error.Set("")
			})
			w.runAsync(func() {
				res, err := w.ctrl.RunDFSCommand(app.RunDFSCommandRequest{
					Repo:   repo,
					Action: action,
				})
				w.post(func() {
					if !strings.EqualFold(w.activeRepo(), repo) {
						dfs.RunningAction.Set("")
						return
					}
					dfs.RunningAction.Set("")
					if err != nil {
						dfs.Error.Set(err.Error())
						return
					}
					cp := res
					dfs.LastResult.Set(&cp)
					if w.dfsSeq.Load() == seq || dfs.Status.Peek() == nil {
						st := res.Status
						dfs.Status.Set(&st)
					}
					if res.Passed {
						w.st.StatusNotice.Set(fmt.Sprintf("dfs-cli %s 通过（%dms）", action, res.DurationMs))
					} else {
						w.st.StatusNotice.Set(fmt.Sprintf("dfs-cli %s 失败（退出码 %d）", action, res.ExitCode))
					}
				})
			})
		},
		OnPreviewDFSToml: func() {
			repo := w.activeRepo()
			if repo == "" {
				return
			}
			seq := w.dfsTomlSeq.Add(1)
			dfs := w.st.DFS
			w.post(func() {
				dfs.TomlLoading.Set(true)
				dfs.Error.Set("")
			})
			w.runAsync(func() {
				prev, err := w.ctrl.PreviewDFSToml(repo)
				w.post(func() {
					if w.dfsTomlSeq.Load() != seq || !strings.EqualFold(w.activeRepo(), repo) {
						return
					}
					dfs.TomlLoading.Set(false)
					if err != nil {
						dfs.Error.Set(err.Error())
						return
					}
					dfs.TomlAlreadyExists.Set(prev.AlreadyExists)
					dfs.TomlDraft.Set(prev.ProposedContent)
					dfs.TomlNotice.Set(prev.Notice)
					dfs.TomlAdvisory.Set(prev.AdvisoryProposal)
					dfs.TomlAdvisoryNotice.Set(prev.AdvisoryNotice)
					dfs.TomlPreviewOpen.Set(true)
				})
			})
		},
		OnWriteDFSToml: func(content string, overwrite bool) {
			repo := w.activeRepo()
			dfs := w.st.DFS
			if repo == "" || dfs.TomlSaving.Peek() {
				return
			}
			w.post(func() {
				dfs.TomlSaving.Set(true)
				dfs.Error.Set("")
			})
			w.runAsync(func() {
				st, err := w.ctrl.WriteDFSToml(app.WriteDFSTomlRequest{
					Repo:      repo,
					Content:   content,
					Confirmed: true,
					Overwrite: overwrite,
				})
				w.post(func() {
					dfs.TomlSaving.Set(false)
					if err != nil {
						dfs.Error.Set(err.Error())
						return
					}
					if strings.EqualFold(w.activeRepo(), repo) {
						cp := st
						dfs.Status.Set(&cp)
						dfs.TomlPreviewOpen.Set(false)
						dfs.TomlAlreadyExists.Set(true)
					}
					w.st.StatusNotice.Set("已写入 .dfs.toml")
				})
			})
		},
		OnCopyDFSMarkdown: func(md string) {
			if strings.TrimSpace(md) == "" {
				return
			}
			if w.copyTextFn != nil {
				w.copyTextFn(md)
			}
			w.st.StatusNotice.Set("已复制 PR Markdown 回执证据")
		},
		OnCopyDFSIssueDraft: func(draft string) {
			if strings.TrimSpace(draft) == "" {
				return
			}
			if w.copyTextFn != nil {
				w.copyTextFn(draft)
			}
			w.st.StatusNotice.Set("已复制脱敏上游 Issue 草稿")
		},
		OnCopyDFSAdvisory: func(content string) {
			if strings.TrimSpace(content) == "" {
				return
			}
			if w.copyTextFn != nil {
				w.copyTextFn(content)
			}
			w.st.StatusNotice.Set("已复制 dfs-cli .dfs.toml 建议模板")
		},
	}
}

func (w *runtimeWiring) reviewQueueActions() views.ReviewQueueActions {
	return views.ReviewQueueActions{
		OnFillReviewToComposer: func(bundle string) {
			trimmed := strings.TrimSpace(bundle)
			if trimmed == "" {
				return
			}
			lane := w.st.ActiveLane.Peek()
			draftSig := w.st.DraftMain
			if lane != "" && lane != "main" {
				draftSig = w.st.DraftTrib
			}
			cur := strings.TrimSpace(draftSig.Peek())
			if cur == "" {
				draftSig.Set(trimmed)
			} else {
				draftSig.Set(cur + "\n\n" + trimmed)
			}
			w.st.StatusNotice.Set("已将 Diff 批注回填到输入框")
		},
		OnSendReviewBundle: func(bundle string) {
			trimmed := strings.TrimSpace(bundle)
			if trimmed == "" {
				return
			}
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				w.st.StatusNotice.Set("请先打开会话后再一键发送批注")
				return
			}
			lane := w.st.ActiveLane.Peek()
			if lane == "" || lane == "main" {
				override := ""
				if sel := w.st.SelectedProfile.Peek(); sel != "" && sel != cur.Session.ProfileID {
					override = sel
				}
				w.sendMainAsync(cur.Session.ID, trimmed, override)
			} else {
				w.sendTributaryAsync(cur.Session.ID, lane, trimmed)
			}
			w.st.ReviewQueue.Comments.Set(nil)
		},
	}
}
