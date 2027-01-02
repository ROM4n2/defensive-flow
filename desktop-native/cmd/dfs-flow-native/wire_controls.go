package main

import (
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) controlsActions() views.ControlsActions {
	return views.ControlsActions{
		OnSetConfigOption: func(configID, value string) {
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			sid := cur.Session.ID
			lane := w.st.ActiveLane.Peek()
			if lane == "" {
				lane = "main"
			}
			seq := w.controlsSeq.Load()
			opSeq := w.controlsOpSeq.Add(1)
			prev := workflow.CloneSessionControls(w.st.Controls.Snapshot.Peek())
			w.post(func() {
				if w.controlsSeq.Load() != seq || w.controlsOpSeq.Load() != opSeq {
					return
				}
				w.st.Controls.Busy.Set(true)
				w.st.Controls.Error.Set("")
			})
			w.runAsync(func() {
				snap, err := w.ctrl.SetSessionConfigOption(sid, lane, configID, value)
				w.post(func() {
					if w.controlsSeq.Load() != seq || w.controlsOpSeq.Load() != opSeq {
						return
					}
					w.st.Controls.Busy.Set(false)
					if err != nil {
						w.st.Controls.Snapshot.Set(prev)
						w.st.Controls.Error.Set(err.Error())
						return
					}
					w.st.Controls.Snapshot.Set(snap)
				})
			})
		},
		OnSetMode: func(modeID string) {
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			sid := cur.Session.ID
			lane := w.st.ActiveLane.Peek()
			if lane == "" {
				lane = "main"
			}
			seq := w.controlsSeq.Load()
			opSeq := w.controlsOpSeq.Add(1)
			prev := workflow.CloneSessionControls(w.st.Controls.Snapshot.Peek())
			w.post(func() {
				if w.controlsSeq.Load() != seq || w.controlsOpSeq.Load() != opSeq {
					return
				}
				w.st.Controls.Busy.Set(true)
				w.st.Controls.Error.Set("")
			})
			w.runAsync(func() {
				snap, err := w.ctrl.SetSessionMode(sid, lane, modeID)
				w.post(func() {
					if w.controlsSeq.Load() != seq || w.controlsOpSeq.Load() != opSeq {
						return
					}
					w.st.Controls.Busy.Set(false)
					if err != nil {
						w.st.Controls.Snapshot.Set(prev)
						w.st.Controls.Error.Set(err.Error())
						return
					}
					w.st.Controls.Snapshot.Set(snap)
				})
			})
		},
		OnSelectProfile: func(profileID string) {
			cur := w.st.ActiveSession.Peek()
			if cur == nil || profileID == "" {
				return
			}
			lane := w.st.ActiveLane.Peek()
			if lane != "" && lane != "main" {
				return
			}
			if curSnap := w.st.Controls.Snapshot.Peek(); curSnap.Connected && curSnap.ProfileID == profileID {
				return
			}
			if w.st.Controls.Loading.Peek() && cur.Session.ProfileID == profileID {
				return
			}
			w.warmControlsAsync(cur.Session.ID, "main", profileID)
		},
		OnRespondPermission: func(reqID, optionID string, cancelled bool) {
			w.runAsync(func() {
				_ = w.ctrl.RespondPermission(reqID, optionID, cancelled)
			})
		},
		OnToggleVoice: w.toggleVoiceRecording,
		OnCancelVoice: func() {
			w.cancelActiveVoice()
			w.post(func() {
				w.st.Controls.VoicePhase.Set("idle")
				w.st.Controls.VoiceLevel.Set(0)
				w.st.Controls.VoiceElapsedSec.Set(0)
			})
		},
		OnToggleFavoriteModel: func(modelValue string) {
			if modelValue == "" {
				return
			}
			cur := slices.Clone(w.st.Controls.FavoriteModels.Peek())
			if idx := slices.Index(cur, modelValue); idx >= 0 {
				cur = slices.Delete(cur, idx, idx+1)
			} else {
				cur = append(cur, modelValue)
			}
			next := slices.Clone(cur)
			w.post(func() { w.st.Controls.FavoriteModels.Set(next) })
			w.runAsync(func() {
				if w.ctrl != nil {
					_, _ = w.ctrl.UpdateSettings(app.UpdateSettingsRequest{FavoriteModels: &next})
				}
			})
		},
		OnTriggerCompact: func() {
			cur := w.st.ActiveSession.Peek()
			if cur == nil {
				return
			}
			sid := cur.Session.ID
			lane := w.st.ActiveLane.Peek()
			if lane == "" || lane == "main" {
				if w.st.MainSending.Peek()[sid] {
					return
				}
				w.sendMainAsync(sid, "/compact", "")
				return
			}
			if w.st.TribSending.Peek()[sid+":"+lane] {
				return
			}
			w.sendTributaryAsync(sid, lane, "/compact")
		},
		OnStartFreshSession: func() {
			repo := w.activeRepo()
			if repo == "" {
				return
			}
			w.createNewSession(repo, "")
		},
	}
}

func (w *runtimeWiring) createNewSession(repo, opening string) {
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
				w.recordNavVisit(cp.Session.ID, "main")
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
}

func (w *runtimeWiring) warmControlsAsync(sessionID, laneID, profileOverride string) {
	if sessionID == "" {
		return
	}
	if laneID == "" {
		laneID = "main"
	}
	seq := w.controlsSeq.Add(1)
	w.post(func() {
		if w.controlsSeq.Load() != seq {
			return
		}
		w.st.Controls.Reset()
		w.st.Controls.Loading.Set(true)
	})
	w.runAsync(func() {
		w.ctrl.EnsurePermissionSubscription(sessionID)
		snap, err := w.ctrl.WarmSessionControls(sessionID, laneID, profileOverride)
		w.post(func() {
			if w.controlsSeq.Load() != seq {
				return
			}
			w.st.Controls.Loading.Set(false)
			if err != nil {
				w.st.Controls.Error.Set(err.Error())
				return
			}
			w.st.Controls.Snapshot.Set(snap)
			w.syncVoiceAvailability()
		})
	})
}

func (w *runtimeWiring) applyControlsUpdate(sessionID, laneID string, snap workflow.SessionControlsSnapshot) {
	target := w.targetSession()
	if target == "" || sessionID != target {
		return
	}
	curLane := w.st.ActiveLane.Peek()
	if curLane == "" {
		curLane = "main"
	}
	if laneID == "" {
		laneID = "main"
	}
	if laneID != curLane {
		return
	}
	// 同会话同泳道切换 Profile 时过滤旧进程迟到的控制通知。
	if exp := w.st.SelectedProfile.Peek(); laneID == "main" && exp != "" && snap.ProfileID != "" && snap.ProfileID != exp {
		return
	}
	w.st.Controls.Loading.Set(false)
	w.st.Controls.Snapshot.Set(snap)
	w.syncVoiceAvailability()
}

func (w *runtimeWiring) applyPermissionsUpdate(sessionID string, prompts []workflow.PermissionPrompt) {
	prev := w.st.Controls.PendingPermsBySession.Peek()
	next := make(map[string][]workflow.PermissionPrompt, len(prev)+1)
	for k, v := range prev {
		next[k] = v
	}
	if len(prompts) == 0 {
		delete(next, sessionID)
	} else {
		next[sessionID] = workflow.ClonePermissionPrompts(prompts)
	}
	w.st.Controls.PendingPermsBySession.Set(next)
	target := w.targetSession()
	if target == "" || sessionID != target {
		w.notifyPermissionUpdates(sessionID, prompts)
		return
	}
	w.st.Controls.PendingPermissions.Set(prompts)
	w.notifyPermissionUpdates(sessionID, prompts)
}

func (w *runtimeWiring) applyAllPermissionsUpdate(bySession map[string][]workflow.PermissionPrompt) {
	next := make(map[string][]workflow.PermissionPrompt, len(bySession))
	for sid, list := range bySession {
		if sid != "" && len(list) > 0 {
			next[sid] = workflow.ClonePermissionPrompts(list)
		}
	}
	w.st.Controls.PendingPermsBySession.Set(next)
	target := w.targetSession()
	if target != "" {
		w.st.Controls.PendingPermissions.Set(next[target])
	}
	for sid, list := range next {
		if sid != target {
			w.notifyPermissionUpdates(sid, list)
		}
	}
}
