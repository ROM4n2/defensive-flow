package main

import (
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) listHandoffsAsync(sessionID, tribID string) {
	seq := w.handoffListSeq.Add(1)
	deliv := w.st.Delivery
	deliv.HandoffEnvelopes.Set([]workflow.HandoffEnvelope{})
	deliv.HandoffLedger.Set(nil)
	deliv.HandoffLoadingList.Set(true)
	w.runAsync(func() {
		defer w.post(func() {
			if w.handoffListSeq.Load() == seq {
				deliv.HandoffLoadingList.Set(false)
			}
		})
		res, err := w.ctrl.ListHandoffs(sessionID, tribID)
		if err != nil {
			return
		}
		w.post(func() {
			if w.handoffListSeq.Load() != seq ||
				deliv.HandoffMenuSessionID.Peek() != sessionID ||
				deliv.HandoffMenuTribID.Peek() != tribID {
				return
			}
			deliv.HandoffEnvelopes.Set(res.Envelopes)
			ledger := res.Ledger
			deliv.HandoffLedger.Set(&ledger)
		})
	})
}

func (w *runtimeWiring) previewHandoffByIDAsync(sessionID, tribID, handoffID string) {
	seq := w.handoffModalSeq.Add(1)
	deliv := w.st.Delivery
	deliv.HandoffBusy.Set(true)
	w.runAsync(func() {
		defer w.post(func() {
			if w.handoffModalSeq.Load() == seq {
				deliv.HandoffBusy.Set(false)
			}
		})
		res, err := w.ctrl.PreviewHandoff(app.PreviewHandoffRequest{
			SessionID: sessionID, TributaryID: tribID, HandoffID: handoffID,
		})
		if err != nil {
			return
		}
		w.post(func() {
			if w.handoffModalSeq.Load() != seq || w.targetSession() != sessionID {
				return
			}
			deliv.OpenHandoffPreview(views.HandoffPreviewState{
				SessionID: sessionID, TribID: tribID, Envelope: cloneEnvPtr(res.Envelope), Preview: res.Preview,
			})
		})
	})
}

func (w *runtimeWiring) exportAndPreviewHandoffAsync(sessionID, tribID, targetProfile string) {
	seq := w.handoffModalSeq.Add(1)
	deliv := w.st.Delivery
	w.post(func() {
		if w.handoffModalSeq.Load() == seq {
			deliv.HandoffBusy.Set(true)
		}
	})
	w.runAsync(func() {
		defer w.post(func() {
			if w.handoffModalSeq.Load() == seq {
				deliv.HandoffBusy.Set(false)
			}
		})
		exp, err := w.ctrl.ExportHandoff(app.ExportHandoffRequest{
			SessionID: sessionID, TributaryID: tribID, TargetProfile: targetProfile,
		})
		if err != nil {
			return
		}
		prev, perr := w.ctrl.PreviewHandoff(app.PreviewHandoffRequest{
			SessionID: sessionID, TributaryID: tribID, HandoffID: exp.Envelope.HandoffID,
		})
		if perr != nil {
			return
		}
		w.post(func() {
			if w.handoffModalSeq.Load() != seq || w.targetSession() != sessionID {
				return
			}
			deliv.OpenHandoffPreview(views.HandoffPreviewState{
				SessionID: sessionID, TribID: tribID, Envelope: cloneEnvPtr(prev.Envelope), Preview: prev.Preview,
			})
		})
	})
}

func (w *runtimeWiring) importOfflineHandoffAsync(sessionID, tribID string) {
	seq := w.handoffModalSeq.Add(1)
	deliv := w.st.Delivery
	w.runAsync(func() {
		path, err := w.ctrl.PickEnvelopeFile("选择离线交接信封 JSON")
		if err != nil || path == "" || w.handoffModalSeq.Load() != seq {
			return
		}
		w.post(func() {
			if w.handoffModalSeq.Load() == seq {
				deliv.HandoffBusy.Set(true)
			}
		})
		defer w.post(func() {
			if w.handoffModalSeq.Load() == seq {
				deliv.HandoffBusy.Set(false)
			}
		})
		prev, perr := w.ctrl.PreviewHandoff(app.PreviewHandoffRequest{
			SessionID: sessionID, TributaryID: tribID, EnvelopePath: path,
		})
		if perr != nil {
			return
		}
		w.post(func() {
			if w.handoffModalSeq.Load() != seq || w.targetSession() != sessionID {
				return
			}
			deliv.OpenHandoffPreview(views.HandoffPreviewState{
				SessionID:    sessionID,
				TribID:       tribID,
				EnvelopePath: path,
				Envelope:     cloneEnvPtr(prev.Envelope),
				Preview:      prev.Preview,
			})
		})
	})
}

func (w *runtimeWiring) acceptHandoffAsync(sessionID, tribID, handoffID, envelopePath, targetProfile string, confirmed bool, expectedSHA string) {
	deliv := w.st.Delivery
	deliv.HandoffBusy.Set(true)
	w.runAsync(func() {
		defer w.post(func() { deliv.HandoffBusy.Set(false) })
		res, err := w.ctrl.AcceptHandoff(app.AcceptHandoffRequest{
			SessionID: sessionID, TributaryID: tribID, HandoffID: handoffID, EnvelopePath: envelopePath,
			TargetProfile: targetProfile, ConfirmedByUser: confirmed, ExpectedContentSHA256: expectedSHA,
		})
		if err != nil {
			if res.View != nil && res.View.Tributary.ID != "" {
				w.post(func() { deliv.HandoffPreviewOpen.Set(false) })
				if w.targetSession() == sessionID {
					_, _ = w.ctrl.InspectSession(sessionID)
				}
				_, _ = w.ctrl.RefreshSessions("")
				return
			}
			if res.Preview.Verdict != "" {
				w.post(func() { deliv.UpdateHandoffPreview(sessionID, tribID, res.Preview) })
			}
			return
		}
		w.post(func() {
			deliv.HandoffPreviewOpen.Set(false)
			w.st.StatusNotice.Set("已接纳交接信封并启动新尝试")
		})
		if w.targetSession() == sessionID {
			_, _ = w.ctrl.InspectSession(sessionID)
		}
		_, _ = w.ctrl.RefreshSessions("")
	})
}

func (w *runtimeWiring) revokeHandoffAsync(sessionID, tribID, handoffID string) {
	seq := w.handoffListSeq.Add(1)
	deliv := w.st.Delivery
	deliv.HandoffBusy.Set(true)
	w.runAsync(func() {
		defer w.post(func() { deliv.HandoffBusy.Set(false) })
		ledger, err := w.ctrl.RevokeHandoff(app.RevokeHandoffRequest{
			SessionID: sessionID, TributaryID: tribID, HandoffID: handoffID,
		})
		if err != nil {
			return
		}
		w.post(func() {
			if w.handoffListSeq.Load() == seq &&
				deliv.HandoffMenuSessionID.Peek() == sessionID &&
				deliv.HandoffMenuTribID.Peek() == tribID {
				cp := ledger
				deliv.HandoffLedger.Set(&cp)
			}
			w.st.StatusNotice.Set("已撤销交接绑定：" + handoffID)
		})
	})
}

func cloneEnvPtr(env *workflow.HandoffEnvelope) *workflow.HandoffEnvelope {
	if env == nil {
		return nil
	}
	cp := *env
	return &cp
}
