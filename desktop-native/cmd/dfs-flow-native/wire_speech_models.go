package main

import (
	"context"
	"fmt"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) refreshSpeechModelsAsync() {
	if w.ctrl == nil {
		return
	}
	w.runAsync(func() {
		list := w.ctrl.ListSpeechModels()
		w.post(func() {
			if w.st.Admin.Speech != nil {
				w.st.Admin.Speech.Models.Set(list)
			}
		})
	})
}

func (w *runtimeWiring) downloadSpeechModelAsync(modelID string) {
	sp := w.st.Admin.Speech
	if sp == nil || modelID == "" {
		return
	}
	w.cancelSpeechDownload()
	ctx, cancel := context.WithCancel(context.Background())
	w.voiceMu.Lock()
	w.speechDLcancel = cancel
	w.voiceMu.Unlock()

	w.post(func() {
		sp.DownloadingID.Set(modelID)
		sp.DownloadError.Set("")
		sp.DownloadStatus.Set("正在准备下载 " + modelID + "…")
	})

	w.runAsync(func() {
		defer func() {
			w.voiceMu.Lock()
			w.speechDLcancel = nil
			w.voiceMu.Unlock()
			w.post(func() { sp.DownloadingID.Set("") })
		}()
		var lastPost time.Time
		_, err := w.ctrl.DownloadSpeechModel(ctx, modelID, func(p workflow.SpeechDownloadProgress) {
			if !p.Done && time.Since(lastPost) < 150*time.Millisecond {
				return
			}
			lastPost = time.Now()
			pct := 0
			if p.Total > 0 {
				pct = int(p.Downloaded * 100 / p.Total)
			}
			msg := fmt.Sprintf("下载 %s（%s）：%d%%", p.ModelID, p.Source, pct)
			if p.Done {
				msg = fmt.Sprintf("模型 %s 下载完成（%s）", p.ModelID, p.Source)
			}
			w.post(func() { sp.DownloadStatus.Set(msg) })
		})
		if err != nil {
			w.post(func() {
				sp.DownloadStatus.Set("")
				sp.DownloadError.Set(err.Error())
			})
			return
		}
		list := w.ctrl.ListSpeechModels()
		w.post(func() {
			sp.Models.Set(list)
			sp.LocalModelID.Set(modelID)
		})
		w.syncVoiceAvailability()
	})
}

func (w *runtimeWiring) cancelSpeechDownload() {
	w.voiceMu.Lock()
	cancel := w.speechDLcancel
	w.speechDLcancel = nil
	w.voiceMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (w *runtimeWiring) deleteSpeechModelAsync(modelID string) {
	if modelID == "" {
		return
	}
	w.runAsync(func() {
		if err := w.ctrl.DeleteSpeechModel(modelID); err != nil {
			w.post(func() {
				if w.st.Admin.Speech != nil {
					w.st.Admin.Speech.DownloadError.Set(err.Error())
				}
			})
			return
		}
		list := w.ctrl.ListSpeechModels()
		w.post(func() {
			if w.st.Admin.Speech != nil {
				w.st.Admin.Speech.Models.Set(list)
			}
		})
		w.syncVoiceAvailability()
	})
}
