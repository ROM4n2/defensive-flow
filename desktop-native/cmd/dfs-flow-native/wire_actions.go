package main

import (
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) actions() views.Actions {
	return views.Actions{
		OnAddProject: func() {
			w.runAsync(func() {
				info, err := w.ctrl.AddProject("")
				if err != nil || info.Repo == "" {
					return
				}
				seq := w.beginSelect("")
				pSeq := w.projectSeq.Add(1)
				cp := info
				w.post(func() {
					if !w.isCurrentSeq(seq) || w.projectSeq.Load() != pSeq {
						return
					}
					if !strings.EqualFold(w.st.SelectedRepo.Peek(), cp.Repo) || !strings.EqualFold(w.st.Inspector.FilesRepo.Peek(), cp.Repo) {
						w.resetInspectorForRepo(cp.Repo)
					}
					w.st.SelectedRepo.Set(cp.Repo)
					w.st.ProjectInfo.Set(&cp)
					w.switchSessionDraft("")
					w.st.ActiveSession.Set(nil)
					w.resetPerSessionUI("main")
					w.loadGraphAsync(cp.Repo)
					w.loadWTDiffAsync(cp.Repo)
					w.loadDFSStatusAsync(cp.Repo)
				})
			})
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
					return
				}
				w.post(func() {
					if strings.EqualFold(w.st.SelectedRepo.Peek(), repo) {
						w.projectSeq.Add(1)
						w.st.SelectedRepo.Set("")
						w.st.ProjectInfo.Set(nil)
						w.resetInspectorForRepo("")
					}
				})
			})
		},
		OnNewSession: func(repo, opening string) {
			seq := w.reserveSelect()
			w.st.CreatingSession.Set(true)
			w.runAsync(func() {
				defer w.post(func() { w.st.CreatingSession.Set(false) })
				v, err := w.ctrl.CreateSession(app.CreateSessionRequest{Repo: repo})
				if err != nil {
					return
				}
				claimed := w.claimTargetIfSeq(seq, v.Session.ID)
				if claimed {
					cp := v
					w.post(func() {
						if !w.isCurrentSeq(seq) {
							return
						}
						if !strings.EqualFold(w.st.SelectedRepo.Peek(), cp.Session.Repo) || !strings.EqualFold(w.st.Inspector.FilesRepo.Peek(), cp.Session.Repo) {
							w.projectSeq.Add(1)
							w.st.ProjectInfo.Set(nil)
							w.resetInspectorForRepo(cp.Session.Repo)
						}
						w.st.SelectedRepo.Set(cp.Session.Repo)
						w.st.SelectedProfile.Set(cp.Session.ProfileID)
						w.switchSessionDraft(cp.Session.ID)
						w.st.ActiveSession.Set(&cp)
						w.resetPerSessionUI("main")
						w.loadGraphAsync(cp.Session.Repo)
						w.loadWTDiffAsync(cp.Session.Repo)
						w.loadDFSStatusAsync(cp.Session.Repo)
					})
				}
				_, _ = w.ctrl.RefreshSessions("")
				if claimed && w.isCurrentSeq(seq) {
					_, _ = w.ctrl.LoadSessionSnapshot(v.Session.ID)
					w.warmControlsAsync(v.Session.ID, "main", "")
				}
				if strings.TrimSpace(opening) != "" && claimed && w.isCurrentSeq(seq) {
					w.post(func() {
						if w.isCurrentSeq(seq) {
							w.sendMainAsync(v.Session.ID, opening, "")
						}
					})
				}
			})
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
					if !strings.EqualFold(w.st.SelectedRepo.Peek(), cp.Session.Repo) || !strings.EqualFold(w.st.Inspector.FilesRepo.Peek(), cp.Session.Repo) {
						w.projectSeq.Add(1)
						w.st.ProjectInfo.Set(nil)
						w.resetInspectorForRepo(cp.Session.Repo)
					}
					w.st.SelectedRepo.Set(cp.Session.Repo)
					w.st.SelectedProfile.Set(cp.Session.ProfileID)
					w.switchSessionDraft(cp.Session.ID)
					w.st.ActiveSession.Set(&cp)
					w.loadGraphAsync(cp.Session.Repo)
					w.loadWTDiffAsync(cp.Session.Repo)
					w.loadDFSStatusAsync(cp.Session.Repo)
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
		InspectorActions: w.inspectorActions(),
		DeliveryActions:  w.deliveryActions(),
		AdminActions:     w.adminActions(),
		ControlsActions:    w.controlsActions(),
		UXActions:          w.uxActions(),
		DFSActions:         w.dfsActions(),
		ReviewQueueActions: w.reviewQueueActions(),
	}
}
