package main

import (
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) emptySnapshot() workflow.SessionSnapshot {
	return workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		MainPhase:      workflow.PhaseIdle,
		Tributaries:    []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{},
	}
}

func (w *runtimeWiring) resetPerSessionUI(lane string) {
	w.st.ActiveLane.Set(lane)
	w.st.TributaryViews.Set(map[string]app.TributaryView{})
	w.st.DraftTrib.Set("")
	w.st.DraftByTrib.Set(map[string]string{})
	w.st.CompletionDismissed.Set(false)
	w.st.CompletionIdx.Set(0)
	w.controlsSeq.Add(1)
	w.cancelActiveVoice()
	w.st.Controls.Reset()
	w.st.Snapshot.Set(w.emptySnapshot())
	w.st.ResetChatScroll()
}

func (w *runtimeWiring) sendMainAsync(sessionID, msg, override string) {
	laneKey := sessionID + ":main"
	if snips := w.st.Media.ClearSnippetsForLane(laneKey); len(snips) > 0 {
		msg = controller.ComposePromptWithSnippets(msg, snips)
	}
	atts := w.st.Media.ClearAttachmentsForLane(laneKey)
	w.sendMainWithAttachmentsAsync(sessionID, msg, override, atts)
}

func (w *runtimeWiring) sendMainWithAttachmentsAsync(sessionID, msg, override string, atts []workflow.PromptAttachment) {
	if w.inputHistory != nil && msg != "" {
		w.inputHistory.Add(sessionID+":main", msg)
	}
	w.st.SetMainSending(sessionID, true)
	w.st.SetOptimisticMain(sessionID, msg)
	w.refreshTaskbarIndicator()
	w.runAsync(func() {
		res, err := w.ctrl.SendSessionMessage(app.SendSessionMessageRequest{
			SessionID:       sessionID,
			Message:         msg,
			Attachments:     atts,
			OverrideProfile: override,
		})
		if err == nil {
			_, _ = w.ctrl.RefreshSessions("")
		}
		turnOK := err == nil && res.Message.Status == "completed"
		errText := ""
		if err != nil {
			errText = err.Error()
		} else if res.Message.Error != "" {
			errText = res.Message.Error
		}
		w.post(func() {
			w.st.SetMainSending(sessionID, false)
			w.st.SetOptimisticMain(sessionID, "")
			if !turnOK && sessionID != w.targetSession() {
				w.st.SetBackgroundAttention(sessionID, "后台执行失败")
			}
			w.notifyTurnFinished(sessionID, "main", !turnOK, errText)
			w.drainLaneQueue(sessionID, "main", turnOK, "")
		})
		if repo := w.activeRepo(); repo != "" {
			w.loadWTDiffAsync(repo)
		}
	})
}
