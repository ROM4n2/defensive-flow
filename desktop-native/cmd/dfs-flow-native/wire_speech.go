package main

import (
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
)

func (w *runtimeWiring) syncVoiceAvailability() {
	if w.ctrl == nil {
		return
	}
	cur := w.st.ActiveSession.Peek()
	sid := ""
	lane := w.st.ActiveLane.Peek()
	if cur != nil {
		sid = cur.Session.ID
	}
	if lane == "" {
		lane = "main"
	}
	st := w.ctrl.SpeechAvailability(sid, lane)
	w.post(func() {
		w.st.Controls.VoiceAvailable.Set(st.Available)
		w.st.Controls.VoiceProviderLabel.Set(st.ProviderLabel)
	})
}

func (w *runtimeWiring) cancelActiveVoice() {
	w.voiceGen.Add(1)
	w.voiceMu.Lock()
	recID := w.activeRecID
	w.activeRecID = ""
	stopTick := w.voiceTickStop
	w.voiceTickStop = nil
	w.voiceMu.Unlock()
	if stopTick != nil {
		stopTick()
	}
	if recID != "" && w.ctrl != nil {
		w.ctrl.CancelVoiceRecording(recID)
	}
}

func (w *runtimeWiring) toggleVoiceRecording() {
	phase := w.st.Controls.VoicePhase.Peek()
	switch phase {
	case "recording":
		w.stopVoiceAndTranscribe()
	case "transcribing":
		return
	default:
		w.startVoiceRecording()
	}
}

func (w *runtimeWiring) startVoiceRecording() {
	cur := w.st.ActiveSession.Peek()
	sid := ""
	if cur != nil {
		sid = cur.Session.ID
	}
	lane := w.st.ActiveLane.Peek()
	if lane == "" {
		lane = "main"
	}
	gen := w.voiceGen.Add(1)
	w.post(func() {
		if w.voiceGen.Load() != gen {
			return
		}
		w.st.Controls.VoiceError.Set("")
		w.st.Controls.VoiceLevel.Set(0)
		w.st.Controls.VoiceElapsedSec.Set(0)
	})
	w.runAsync(func() {
		var lastLevelAt time.Time
		recID, err := w.ctrl.StartVoiceRecording(sid, lane, func(lvl float32) {
			if w.voiceGen.Load() != gen {
				return
			}
			now := time.Now()
			if now.Sub(lastLevelAt) < 60*time.Millisecond {
				return
			}
			lastLevelAt = now
			w.post(func() {
				if w.voiceGen.Load() == gen && w.st.Controls.VoicePhase.Peek() == "recording" {
					w.st.Controls.VoiceLevel.Set(lvl)
				}
			})
		})
		if err != nil {
			w.post(func() {
				if w.voiceGen.Load() != gen {
					return
				}
				w.st.Controls.VoicePhase.Set("idle")
				w.st.Controls.VoiceError.Set(err.Error())
			})
			return
		}
		if w.voiceGen.Load() != gen {
			w.ctrl.CancelVoiceRecording(recID)
			return
		}
		doneTick := make(chan struct{})
		w.voiceMu.Lock()
		w.activeRecID = recID
		w.voiceTickStop = func() {
			select {
			case <-doneTick:
			default:
				close(doneTick)
			}
		}
		w.voiceMu.Unlock()

		w.post(func() {
			if w.voiceGen.Load() != gen {
				return
			}
			w.st.Controls.VoicePhase.Set("recording")
		})
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			sec := 0
			for {
				select {
				case <-doneTick:
					return
				case <-ticker.C:
					if w.voiceGen.Load() != gen {
						return
					}
					sec++
					curSec := sec
					w.post(func() {
						if w.voiceGen.Load() == gen && w.st.Controls.VoicePhase.Peek() == "recording" {
							w.st.Controls.VoiceElapsedSec.Set(curSec)
						}
					})
				}
			}
		}()
	})
}

func (w *runtimeWiring) stopVoiceAndTranscribe() {
	gen := w.voiceGen.Load()
	w.voiceMu.Lock()
	recID := w.activeRecID
	w.activeRecID = ""
	stopTick := w.voiceTickStop
	w.voiceTickStop = nil
	w.voiceMu.Unlock()
	if stopTick != nil {
		stopTick()
	}
	if recID == "" {
		w.post(func() { w.st.Controls.VoicePhase.Set("idle") })
		return
	}
	lane := w.st.ActiveLane.Peek()
	if lane == "" {
		lane = "main"
	}
	w.post(func() {
		if w.voiceGen.Load() != gen {
			return
		}
		w.st.Controls.VoicePhase.Set("transcribing")
		w.st.Controls.VoiceLevel.Set(0)
	})
	w.runAsync(func() {
		res, err := w.ctrl.StopVoiceRecordingAndTranscribe(recID)
		w.post(func() {
			if w.voiceGen.Load() != gen {
				return
			}
			w.st.Controls.VoicePhase.Set("idle")
			if err != nil {
				w.st.Controls.VoiceError.Set(err.Error())
				return
			}
			if res.Text == "" {
				return
			}
			if lane == "main" {
				w.st.DraftMain.Set(controller.AppendTranscriptToDraft(w.st.DraftMain.Peek(), res.Text))
			} else {
				w.st.DraftTrib.Set(controller.AppendTranscriptToDraft(w.st.DraftTrib.Peek(), res.Text))
			}
		})
	})
}
