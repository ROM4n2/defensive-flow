package main

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) chatFlowActions() views.ChatFlowActions {
	return views.ChatFlowActions{
		OnMentionFileSearch: func(query string) {
			repo := w.activeRepo()
			if repo == "" {
				return
			}
			seq := w.mentionFileSeq.Add(1)
			q := strings.TrimSpace(query)
			w.runAsync(func() {
				res, err := w.ctrl.ListWorkspaceFiles(app.WorkspaceFilesRequest{
					Repo:  repo,
					Query: q,
				})
				w.post(func() {
					if w.mentionFileSeq.Load() != seq || !strings.EqualFold(w.activeRepo(), repo) || err != nil {
						return
					}
					w.st.ChatFlow.MentionFilesRepo.Set(repo)
					w.st.ChatFlow.MentionFiles.Set(res.Entries)
				})
			})
		},
		OnRetryMessage: func(laneID, prompt string) {
			trimmed := strings.TrimSpace(prompt)
			if trimmed == "" {
				return
			}
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			if laneID == "" || laneID == "main" {
				override := ""
				if sel := w.st.SelectedProfile.Peek(); sel != "" && sel != cur.Session.ProfileID {
					override = sel
				}
				w.sendMainAsync(cur.Session.ID, trimmed, override)
				return
			}
			w.sendTributaryAsync(cur.Session.ID, laneID, trimmed)
		},
		OnStepInputHistory: func(laneKey string, isUp bool, text string, selStart, selEnd int) (string, bool) {
			if w.inputHistory == nil {
				return "", false
			}
			return w.inputHistory.Step(laneKey, isUp, text, selStart, selEnd)
		},
	}
}

func (w *runtimeWiring) sendTributaryAsync(sessionID, tribID, msg string) {
	laneKey := sessionID + ":" + tribID
	if snips := w.st.Media.ClearSnippetsForLane(laneKey); len(snips) > 0 {
		msg = controller.ComposePromptWithSnippets(msg, snips)
	}
	atts := w.st.Media.ClearAttachmentsForLane(laneKey)
	w.sendTributaryWithAttachmentsAsync(sessionID, tribID, msg, atts)
}

func (w *runtimeWiring) sendTributaryWithAttachmentsAsync(sessionID, tribID, msg string, atts []workflow.PromptAttachment) {
	laneKey := sessionID + ":" + tribID
	if w.inputHistory != nil && msg != "" {
		w.inputHistory.Add(laneKey, msg)
	}
	w.st.SetTribSending(laneKey, true)
	w.st.SetOptimisticTrib(laneKey, msg)
	w.refreshTaskbarIndicator()
	w.runAsync(func() {
		res, err := w.ctrl.SendTributaryMessage(app.SendTributaryMessageRequest{
			SessionID:   sessionID,
			TributaryID: tribID,
			Message:     msg,
			Attachments: atts,
		})
		turnOK := err == nil && res.Message.Status == "completed"
		errText := ""
		if err != nil {
			errText = err.Error()
		} else if res.Message.Error != "" {
			errText = res.Message.Error
		}
		w.post(func() {
			w.st.SetTribSending(laneKey, false)
			w.st.SetOptimisticTrib(laneKey, "")
			if sessionID != w.targetSession() {
				switch {
				case !turnOK:
					w.st.SetBackgroundAttention(sessionID, "支流执行失败")
				case res.View.Tributary.ConfluenceTier == "L2" || res.View.Tributary.Status == "needs_attention":
					w.st.SetBackgroundAttention(sessionID, "支流待处理")
				}
			}
			w.notifyTurnFinished(sessionID, tribID, !turnOK, errText)
			w.drainLaneQueue(sessionID, tribID, turnOK, "")
		})
		if repo := w.activeRepo(); repo != "" {
			w.loadWTDiffAsync(repo)
		}
	})
}

func (w *runtimeWiring) switchSessionDraft(nextSessionID string) {
	if cur := w.st.ActiveSession.Peek(); cur != nil && cur.Session.ID != nextSessionID {
		w.st.SaveMainDraft(cur.Session.ID)
	}
	w.st.RestoreMainDraft(nextSessionID)
}
