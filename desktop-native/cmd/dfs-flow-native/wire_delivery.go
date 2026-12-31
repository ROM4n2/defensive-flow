package main

import (
	"maps"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) deliveryActions() views.DeliveryActions {
	deliv := w.st.Delivery
	insp := w.st.Inspector
	return views.DeliveryActions{
		OnInspectConfluenceDiff: func(card app.ConfluenceCard) {
			from := card.BaseSHA
			if from == "" {
				from = card.CommitSHA
			}
			insp.DiffSourceMode.Set("compare")
			insp.SetTabID("diff")
			insp.Collapsed.Set(false)
			w.loadCompareDiffAsync(w.activeRepo(), from, card.CommitSHA)
		},
		OnInspectWorkerDiff: func(card app.WorkerDispatchCard) {
			from := card.BaseSHA
			if from == "" {
				from = card.CommitSHA
			}
			insp.DiffSourceMode.Set("compare")
			insp.SetTabID("diff")
			insp.Collapsed.Set(false)
			w.loadCompareDiffAsync(w.activeRepo(), from, card.CommitSHA)
		},
		OnOpenAcceptance: func(sessionID, tribID, title string) {
			w.acceptLogSeq.Add(1)
			deliv.AcceptanceSessionID.Set(sessionID)
			deliv.AcceptanceTribID.Set(tribID)
			deliv.AcceptanceTitle.Set(title)
			deliv.AcceptanceSpecVersion.Set(0)
			deliv.AcceptanceView.Set(nil)
			deliv.AcceptanceLog.Set(nil)
			deliv.AcceptanceLogLoading.Set("")
			deliv.AcceptanceError.Set("")
			deliv.AcceptanceOpen.Set(true)
			w.refreshAcceptanceAsync(sessionID, tribID, 0)
		},
		OnRefreshAcceptance: w.refreshAcceptanceAsync,
		OnVerifyAcceptance: func(sessionID, tribID string) {
			seq := w.acceptSeq.Add(1)
			deliv.AcceptanceBusy.Set("verify")
			deliv.AcceptanceError.Set("")
			w.runAsync(func() {
				defer w.post(func() {
					if deliv.AcceptanceBusy.Peek() == "verify" {
						deliv.AcceptanceBusy.Set("")
					}
				})
				view, err := w.ctrl.VerifyTributaryAcceptance(app.VerifyTributaryAcceptanceRequest{
					SessionID: sessionID, TributaryID: tribID,
				})
				w.post(func() {
					if w.acceptSeq.Load() != seq || deliv.AcceptanceTribID.Peek() != tribID {
						return
					}
					if err != nil {
						deliv.AcceptanceError.Set(err.Error())
						return
					}
					cp := view
					deliv.AcceptanceView.Set(&cp)
				})
			})
		},
		OnConfirmManualCriterion: func(sessionID, tribID, criterionID, candidateSHA string, specVersion int) {
			seq := w.acceptSeq.Add(1)
			busyTag := "manual:" + criterionID
			deliv.AcceptanceBusy.Set(busyTag)
			deliv.AcceptanceError.Set("")
			w.runAsync(func() {
				defer w.post(func() {
					if deliv.AcceptanceBusy.Peek() == busyTag {
						deliv.AcceptanceBusy.Set("")
					}
				})
				view, err := w.ctrl.ConfirmManualCriterion(app.ConfirmManualCriterionRequest{
					SessionID: sessionID, TributaryID: tribID, CriterionID: criterionID,
					CandidateSHA: candidateSHA, SpecVersion: specVersion,
				})
				w.post(func() {
					if w.acceptSeq.Load() != seq || deliv.AcceptanceTribID.Peek() != tribID {
						return
					}
					if err != nil {
						deliv.AcceptanceError.Set(err.Error())
						return
					}
					cp := view
					deliv.AcceptanceView.Set(&cp)
				})
			})
		},
		OnReadCriterionLog: func(sessionID, tribID, criterionID string, specVersion int) {
			seq := w.acceptLogSeq.Add(1)
			deliv.AcceptanceLogLoading.Set(criterionID)
			w.runAsync(func() {
				defer w.post(func() {
					if w.acceptLogSeq.Load() == seq {
						deliv.AcceptanceLogLoading.Set("")
					}
				})
				logView, err := w.ctrl.ReadAcceptanceCriterionLog(app.ReadAcceptanceCriterionLogRequest{
					SessionID: sessionID, TributaryID: tribID, CriterionID: criterionID, SpecVersion: specVersion,
				})
				w.post(func() {
					if w.acceptLogSeq.Load() != seq || deliv.AcceptanceTribID.Peek() != tribID {
						return
					}
					if err != nil {
						deliv.AcceptanceError.Set(err.Error())
						return
					}
					cp := logView
					deliv.AcceptanceLog.Set(&cp)
				})
			})
		},
		OnResolveGuardApproval: func(tribID string, action workflow.PendingAction, allow bool) {
			sid := w.targetSession()
			if sid == "" {
				return
			}
			key := "guard:" + action.ActionID
			deliv.SetBusy(key, true)
			w.runAsync(func() {
				defer w.post(func() { deliv.SetBusy(key, false) })
				_, _ = w.ctrl.ResolveGuardApproval(app.ResolveGuardApprovalRequest{
					SessionID: sid, TributaryID: tribID, ActionID: action.ActionID,
					AttemptID: action.AttemptID, PolicyVersion: action.PolicyVersion, Allow: allow,
				})
			})
		},
		OnReconcileTributary: func(tribID string) {
			sid := w.targetSession()
			if sid == "" {
				return
			}
			key := "rec:" + tribID
			deliv.SetBusy(key, true)
			w.runAsync(func() {
				defer w.post(func() { deliv.SetBusy(key, false) })
				_, _ = w.ctrl.ReconcileTributaryAttempt(sid, tribID)
			})
		},
		OnClaimRecoveredCandidate: func(tribID, attemptID string) {
			sid := w.targetSession()
			if sid == "" {
				return
			}
			key := "claim:" + tribID
			deliv.SetBusy(key, true)
			w.runAsync(func() {
				defer w.post(func() { deliv.SetBusy(key, false) })
				_, _ = w.ctrl.ClaimRecoveredCandidate(app.ClaimRecoveredCandidateRequest{
					SessionID: sid, TributaryID: tribID, AttemptID: attemptID,
				})
			})
		},
		OnAbandonAttempt: func(tribID, attemptID string) {
			sid := w.targetSession()
			if sid == "" {
				return
			}
			key := "abandon:" + tribID
			deliv.SetBusy(key, true)
			w.runAsync(func() {
				defer w.post(func() { deliv.SetBusy(key, false) })
				_, _ = w.ctrl.AbandonUnconfirmedAttempt(app.AbandonUnconfirmedAttemptRequest{
					SessionID: sid, TributaryID: tribID, AttemptID: attemptID,
				})
			})
		},
		OnListHandoffs:            w.listHandoffsAsync,
		OnExportAndPreviewHandoff: w.exportAndPreviewHandoffAsync,
		OnImportOfflineHandoff:    w.importOfflineHandoffAsync,
		OnPreviewHandoffByID:      w.previewHandoffByIDAsync,
		OnAcceptHandoff:           w.acceptHandoffAsync,
		OnRevokeHandoff:           w.revokeHandoffAsync,
		OnFeedSystemicSuggestion: func(card app.ConfluenceCard) {
			sugg := strings.TrimSpace(card.SystemicSuggestion)
			if sugg == "" {
				return
			}
			if w.st.ActiveLane.Peek() != "main" {
				w.st.SwitchLane("main")
			}
			ref := ""
			if id := strings.TrimSpace(card.TributaryID); id != "" {
				ref = "@" + id + " "
			}
			entry := "请评估并跟进来自 " + ref + "的 L2 体系改进建议：" + sugg
			prev := strings.TrimSpace(w.st.DraftMain.Peek())
			if prev != "" {
				w.st.DraftMain.Set(prev + "\n\n" + entry)
			} else {
				w.st.DraftMain.Set(entry)
			}
			w.st.StatusNotice.Set("已将体系改进建议填入主河道输入框")
		},
		OnCopySystemicIssueDraft: func(card app.ConfluenceCard) {
			if strings.TrimSpace(card.SystemicSuggestion) == "" {
				return
			}
			draft := app.BuildSanitizedSystemicIssueDraft(card)
			if w.copyTextFn != nil {
				w.copyTextFn(draft)
			}
			w.st.StatusNotice.Set("已复制脱敏体系改进 Issue 草稿（请先去重确认）")
		},
		OnCheckSystemicDuplicates: w.checkSystemicDuplicatesAsync,
	}
}

func (w *runtimeWiring) refreshAcceptanceAsync(sessionID, tribID string, specVersion int) {
	seq := w.acceptSeq.Add(1)
	deliv := w.st.Delivery
	w.post(func() {
		if w.acceptSeq.Load() == seq {
			deliv.AcceptanceLoading.Set(true)
		}
	})
	w.runAsync(func() {
		defer w.post(func() {
			if w.acceptSeq.Load() == seq {
				deliv.AcceptanceLoading.Set(false)
			}
		})
		view, err := w.ctrl.InspectAcceptance(app.InspectAcceptanceRequest{
			SessionID: sessionID, TributaryID: tribID, SpecVersion: specVersion,
		})
		w.post(func() {
			if w.acceptSeq.Load() != seq || deliv.AcceptanceTribID.Peek() != tribID {
				return
			}
			if err != nil {
				deliv.AcceptanceError.Set(err.Error())
				return
			}
			cp := view
			deliv.AcceptanceView.Set(&cp)
		})
	})
}

func cloneDirMap(in map[string][]app.WorkspaceFileEntry) map[string][]app.WorkspaceFileEntry {
	out := make(map[string][]app.WorkspaceFileEntry, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneFileMap(in map[string]app.FileContentView) map[string]app.FileContentView {
	out := make(map[string]app.FileContentView, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneCommitMap(in map[string]app.CommitDetail) map[string]app.CommitDetail {
	out := make(map[string]app.CommitDetail, len(in)+1)
	maps.Copy(out, in)
	return out
}
