package main

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) uxActions() views.UXActions {
	return views.UXActions{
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
					w.st.UX.MentionFilesRepo.Set(repo)
					w.st.UX.MentionFiles.Set(res.Entries)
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
	}
}

func (w *runtimeWiring) sendTributaryAsync(sessionID, tribID, msg string) {
	laneKey := sessionID + ":" + tribID
	w.st.SetTribSending(laneKey, true)
	w.st.SetOptimisticTrib(laneKey, msg)
	w.runAsync(func() {
		defer w.post(func() {
			w.st.SetTribSending(laneKey, false)
			w.st.SetOptimisticTrib(laneKey, "")
		})
		_, _ = w.ctrl.SendTributaryMessage(app.SendTributaryMessageRequest{
			SessionID: sessionID, TributaryID: tribID, Message: msg,
		})
	})
}

func (w *runtimeWiring) switchSessionDraft(nextSessionID string) {
	if cur := w.st.ActiveSession.Peek(); cur != nil && cur.Session.ID != nextSessionID {
		w.st.SaveMainDraft(cur.Session.ID)
	}
	w.st.RestoreMainDraft(nextSessionID)
}
