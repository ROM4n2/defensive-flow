package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) actions() views.Actions {
	return views.Actions{
		OnAddProject: func() {
			w.addProjectByPathAsync("")
		},
		OnRefreshProjects: func() {
			w.st.LoadingProjects.Set(true)
			w.runAsync(func() {
				_, _ = w.ctrl.RefreshProjects("")
				_, _ = w.ctrl.RefreshSessions("")
				w.post(func() { w.st.LoadingProjects.Set(false) })
			})
		},
		OnSelectProject: func(repo string) {
			w.beginSelect("")
			pSeq := w.projectSeq.Add(1)
			w.st.SelectedRepo.Set(repo)
			w.st.ProjectInfo.Set(nil)
			w.switchSessionDraft("")
			w.st.ActiveSession.Set(nil)
			w.resetPerSessionUI("main")
			w.resetInspectorForRepo(repo)
			w.loadGraphAsync(repo)
			w.loadWTDiffAsync(repo)
			w.loadDFSStatusAsync(repo)
			if w.st.Nav != nil {
				w.st.Nav.ExternalSessions.Set(nil)
			}
			w.loadExternalSessionsAsync(repo, pSeq)
			w.runAsync(func() {
				info, err := w.ctrl.InspectProject(repo)
				if err != nil || w.projectSeq.Load() != pSeq {
					return
				}
				cp := info
				w.post(func() {
					if w.projectSeq.Load() == pSeq && strings.EqualFold(w.st.SelectedRepo.Peek(), repo) {
						w.st.ProjectInfo.Set(&cp)
					}
				})
			})
		},
		OnRemoveProject: func(repo string) {
			w.runAsync(func() {
				if err := w.ctrl.RemoveProject(repo); err != nil {
					msg := "移出项目失败：" + views.RedactSensitiveText(err.Error())
					w.post(func() { w.st.StatusNotice.Set(msg) })
					return
				}
				w.post(func() {
					w.dropSidebarExternalSessions(repo)
					selected := strings.EqualFold(w.st.SelectedRepo.Peek(), repo)
					activeInRepo := false
					if cur := w.st.ActiveSession.Peek(); cur != nil && strings.EqualFold(cur.Session.Repo, repo) {
						activeInRepo = true
					}
					if selected || activeInRepo {
						w.beginSelect("")
						w.st.ActiveSession.Set(nil)
						w.switchSessionDraft("")
						w.resetPerSessionUI("main")
					}
					if selected {
						w.projectSeq.Add(1)
						w.st.SelectedRepo.Set("")
						w.st.ProjectInfo.Set(nil)
						w.resetInspectorForRepo("")
						if w.st.Nav != nil {
							w.st.Nav.ExternalSessions.Set(nil)
							w.st.Nav.ExternalSessionsLoading.Set(false)
						}
					}
					w.st.StatusNotice.Set("已移出项目，历史会话已移入归档区")
				})
			})
		},
		OnRestoreProject: func(repo string) {
			w.addProjectByPathAsync(repo)
		},
		OnNewSession: func(repo, opening string) {
			w.createNewSession(repo, opening)
		},
		OnSelectSession: func(sessionID string) {
			seq := w.beginSelect(sessionID)
			w.resetPerSessionUI("main")
			w.runAsync(func() {
				v, err := w.ctrl.InspectSession(sessionID)
				if err != nil || !w.isCurrentSeq(seq) {
					return
				}
				cp := v
				w.post(func() {
					if !w.isCurrentSeq(seq) {
						return
					}
					repoChanged := !strings.EqualFold(w.st.SelectedRepo.Peek(), cp.Session.Repo)
					if repoChanged || !strings.EqualFold(w.st.Inspector.FilesRepo.Peek(), cp.Session.Repo) {
						w.projectSeq.Add(1)
						w.st.ProjectInfo.Set(nil)
						w.resetInspectorForRepo(cp.Session.Repo)
					}
					w.st.SelectedRepo.Set(cp.Session.Repo)
					w.st.SelectedProfile.Set(cp.Session.ProfileID)
					w.switchSessionDraft(cp.Session.ID)
					w.st.SetBackgroundAttention(cp.Session.ID, "")
					w.st.ActiveSession.Set(&cp)
					w.st.Controls.PendingPermissions.Set(w.st.Controls.PendingPermsBySession.Peek()[cp.Session.ID])
					w.recordNavVisit(cp.Session.ID, "main")
					w.loadGraphAsync(cp.Session.Repo)
					w.loadWTDiffAsync(cp.Session.Repo)
					w.loadDFSStatusAsync(cp.Session.Repo)
					if repoChanged && w.st.Nav != nil {
						w.st.Nav.ExternalSessions.Set(nil)
						w.loadExternalSessionsAsync(cp.Session.Repo, w.projectSeq.Load())
					}
				})
				if w.isCurrentSeq(seq) {
					_, _ = w.ctrl.LoadSessionSnapshot(sessionID)
					w.warmControlsAsync(sessionID, "main", "")
				}
			})
		},
		OnDeleteSession: func(sessionID string) {
			w.runAsync(func() {
				if err := w.ctrl.DeleteSession(sessionID); err != nil {
					return
				}
				w.post(func() {
					w.st.Delivery.PruneSessionQuotes(sessionID)
					w.st.PruneSessionDraft(sessionID)
					w.st.Media.PruneSession(sessionID)
					w.pruneNavSession(sessionID)
					if w.inputHistory != nil {
						w.inputHistory.PruneSession(sessionID)
					}
				})
				if seq, cleared := w.clearTargetIfMatch(sessionID); cleared {
					w.post(func() {
						if w.isCurrentSeq(seq) {
							w.st.ActiveSession.Set(nil)
							w.resetPerSessionUI("main")
						}
					})
				}
				_, _ = w.ctrl.RefreshSessions("")
			})
		},
		OnOpenTerminal: func(dir string) {
			w.runAsync(func() { _ = w.ctrl.OpenTerminal(dir) })
		},
		OnSendMain: func(msg, override string) {
			if cur := w.st.ActiveSession.Peek(); cur != nil {
				w.sendMainAsync(cur.Session.ID, msg, override)
			}
		},
		OnCancelMain: func() {
			if cur := w.st.ActiveSession.Peek(); cur != nil {
				sid := cur.Session.ID
				w.runAsync(func() { _ = w.ctrl.CancelSessionTurn(sid) })
			}
		},
		OnRunVerify: func() {
			w.st.StatusNotice.Set("请先潜入具体支流后再执行 /verify 验证命令")
		},
		OnStartTributary: func(title, brief, worker string) {
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			sid := cur.Session.ID
			w.st.BranchLaunching.Set(true)
			w.runAsync(func() {
				defer w.post(func() { w.st.BranchLaunching.Set(false) })
				_, err := w.ctrl.StartTributary(app.StartTributaryRequest{
					SessionID: sid, Title: title, Brief: brief, WorkerProfile: worker,
				})
				if err != nil {
					w.post(func() {
						if w.targetSession() != sid {
							return
						}
						w.st.BranchTitle.Set(title)
						w.st.BranchBrief.Set(brief)
						w.st.ShowBranchDrawer.Set(true)
					})
					return
				}
				_, _ = w.ctrl.RefreshSessions("")
			})
		},
		OnSelectLane: func(laneID string) {
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			sid := cur.Session.ID
			repo := cur.Session.Repo
			w.recordNavVisit(sid, laneID)
			w.warmControlsAsync(sid, laneID, "")
			if laneID == "main" {
				return
			}
			w.runAsync(func() {
				tv, err := w.ctrl.InspectTributary(sid, laneID)
				if err == nil && tv.Tributary.BaseSHA != "" && tv.Tributary.LatestCommitSHA != "" {
					w.syncCompareDiffSilently(repo, tv.Tributary.BaseSHA, tv.Tributary.LatestCommitSHA)
				}
			})
		},
		OnSendTrib: func(tribID, msg string) {
			if cur := w.st.ActiveSession.Peek(); cur != nil {
				w.sendTributaryAsync(cur.Session.ID, tribID, msg)
			}
		},
		OnCancelTrib: func(tribID string) {
			if cur := w.st.ActiveSession.Peek(); cur != nil {
				sid := cur.Session.ID
				w.runAsync(func() { _ = w.ctrl.CancelTributaryTurn(sid, tribID) })
			}
		},
		OnVerifyTrib: func(tribID string) {
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			sid := cur.Session.ID
			busyKey := sid + ":" + tribID + ":verify"
			w.st.SetTribBusy(busyKey, true)
			w.runAsync(func() {
				defer w.post(func() { w.st.SetTribBusy(busyKey, false) })
				_, _ = w.ctrl.RunTributaryVerify(app.RunTributaryVerifyRequest{
					SessionID: sid, TributaryID: tribID,
				})
			})
		},
		OnAbsorbTrib: func(tribID string) {
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			sid := cur.Session.ID
			busyKey := sid + ":" + tribID + ":absorb"
			w.st.SetTribBusy(busyKey, true)
			w.runAsync(func() {
				defer w.post(func() { w.st.SetTribBusy(busyKey, false) })
				_, _ = w.ctrl.AbsorbTributaryToMain(sid, tribID)
			})
		},
		OnLaunchProposal: func(msgID, propID, worker string) {
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			sid := cur.Session.ID
			w.st.SetProposalBusy(propID, true)
			w.runAsync(func() {
				defer w.post(func() { w.st.SetProposalBusy(propID, false) })
				_, _ = w.ctrl.LaunchBranchProposal(controller.LaunchBranchProposalRequest{
					SessionID: sid, MessageID: msgID, ProposalID: propID, WorkerProfile: worker,
				})
				_, _ = w.ctrl.RefreshSessions("")
			})
		},
		OnDismissProposal: func(msgID, propID string) {
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			sid := cur.Session.ID
			w.st.SetProposalBusy(propID, true)
			w.runAsync(func() {
				defer w.post(func() { w.st.SetProposalBusy(propID, false) })
				_, _ = w.ctrl.DismissBranchProposal(controller.DismissBranchProposalRequest{
					SessionID: sid, MessageID: msgID, ProposalID: propID,
				})
			})
		},
		OnConfirmClose: func() {
			// 在 w.wg 之外执行，避免 confirmAbortAndClose -> closeResources -> w.close() 自等待死锁。
			go w.guard.confirmAbortAndClose(6 * time.Second)
		},
		OnCancelClose: func() {
			w.guard.cancelWait()
		},
		OnAdjustFontScale: func(delta int) {
			next := controller.StepFontScale(w.st.FontScale.Peek(), delta)
			w.st.FontScale.Set(next)
			w.st.StatusNotice.Set(fmt.Sprintf("字号缩放：%d%%", int(next*100+0.5)))
		},
		OnResetFontScale: func() {
			next := controller.ResetFontScale()
			w.st.FontScale.Set(next)
			w.st.StatusNotice.Set("字号缩放：100%")
		},
		InspectorActions: w.inspectorActions(),
		DeliveryActions:  w.deliveryActions(),
		AdminActions:     w.adminActions(),
		ControlsActions:      w.controlsActions(),
		ChatFlowActions:      w.chatFlowActions(),
		DFSActions:           w.dfsActions(),
		ReviewQueueActions:   w.reviewQueueActions(),
		TerminalActions:      w.terminalActions(),
		ComposerMediaActions: w.composerMediaActions(),
		NavigationActions:    w.navigationActions(),
		GitOpsActions:        w.gitOpsActions(),
		QuotaActions:         w.quota.Actions(),
		SideChatActions:      w.sideChatActions(),
		OnAskSideChat:        w.askMessageToSideChat,
	}
}
