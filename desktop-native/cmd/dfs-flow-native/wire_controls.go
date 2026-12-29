package main

import (
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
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
			prev := workflow.CloneSessionControls(w.st.Controls.Snapshot.Peek())
			w.post(func() {
				w.st.Controls.Busy.Set(true)
				w.st.Controls.Error.Set("")
			})
			w.runAsync(func() {
				snap, err := w.ctrl.SetSessionConfigOption(sid, lane, configID, value)
				w.post(func() {
					if w.controlsSeq.Load() != seq {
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
			prev := workflow.CloneSessionControls(w.st.Controls.Snapshot.Peek())
			w.post(func() {
				w.st.Controls.Busy.Set(true)
				w.st.Controls.Error.Set("")
			})
			w.runAsync(func() {
				snap, err := w.ctrl.SetSessionMode(sid, lane, modeID)
				w.post(func() {
					if w.controlsSeq.Load() != seq {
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
	}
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
}

func (w *runtimeWiring) applyPermissionsUpdate(sessionID string, prompts []workflow.PermissionPrompt) {
	target := w.targetSession()
	if target == "" || sessionID != target {
		return
	}
	w.st.Controls.PendingPermissions.Set(prompts)
}
