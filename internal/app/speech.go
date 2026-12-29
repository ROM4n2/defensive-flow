package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/speech"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type activeVoiceRecording struct {
	id        string
	sessionID string
	laneID    string
	status    workflow.SpeechStatus
	cfg       workflow.SpeechConfig
	session   speech.RecordingSession
	startedAt time.Time
}

func newRecordingID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "rec-" + hex.EncodeToString(b[:])
}

func (s *Service) currentSpeechConfig() workflow.SpeechConfig {
	ws, err := s.GetSettings()
	if err != nil {
		return workflow.NormalizeSpeechConfig(workflow.SpeechConfig{})
	}
	return workflow.NormalizeSpeechConfig(ws.Speech)
}

// SpeechAvailability 按 auto 路由契约计算当前会话/泳道下语音听写是否可用及生效后端。
// 契约：off=禁用；auto=优先已就绪通用独立 STT，否则仅在 ACP 会话声明 audio=true 时走 acp_audio；
// 不支持音频的 Agent 且未配独立 STT 时返回 Available=false，绝不强行复用其他 Agent。
func (s *Service) SpeechAvailability(sessionID, laneID string) workflow.SpeechStatus {
	cfg := s.currentSpeechConfig()
	if cfg.Mode == workflow.SpeechModeOff {
		return workflow.SpeechStatus{Available: false, Reason: "已在设置中关闭语音听写"}
	}
	checkIndependent := func(mode workflow.SpeechProviderMode) (workflow.SpeechStatus, bool) {
		tr, ok := s.speechTranscribers.Get(mode)
		if !ok {
			return workflow.SpeechStatus{Available: false, ActiveProvider: mode, Reason: "转写后端未注册"}, false
		}
		ready, reason := tr.Ready(cfg)
		if !ready {
			return workflow.SpeechStatus{Available: false, ActiveProvider: mode, ProviderLabel: tr.Label(), Reason: reason}, false
		}
		return workflow.SpeechStatus{Available: true, ActiveProvider: mode, ProviderLabel: tr.Label()}, true
	}
	checkACP := func() workflow.SpeechStatus {
		if strings.TrimSpace(sessionID) == "" {
			return workflow.SpeechStatus{Available: false, ActiveProvider: workflow.SpeechModeACPAudio, ProviderLabel: "ACP 原生音频", Reason: "请先打开支持音频输入的 ACP 会话"}
		}
		snap := s.GetSessionControls(sessionID, laneID)
		if snap.Connected && snap.AudioInputSupported {
			label := "ACP 原生音频"
			if snap.ProfileID != "" {
				label = snap.ProfileID + " 原生音频"
			}
			return workflow.SpeechStatus{Available: true, ActiveProvider: workflow.SpeechModeACPAudio, ProviderLabel: label}
		}
		return workflow.SpeechStatus{Available: false, ActiveProvider: workflow.SpeechModeACPAudio, ProviderLabel: "ACP 原生音频", Reason: "当前会话未声明原生音频输入能力"}
	}

	if cfg.Mode == workflow.SpeechModeAuto {
		for _, mode := range []workflow.SpeechProviderMode{
			workflow.SpeechModeLocalWhisper,
			workflow.SpeechModeOpenAICompat,
			workflow.SpeechModeLocalCommand,
		} {
			if st, ok := checkIndependent(mode); ok {
				return st
			}
		}
		return checkACP()
	}
	if cfg.Mode == workflow.SpeechModeACPAudio {
		return checkACP()
	}
	st, _ := checkIndependent(cfg.Mode)
	return st
}

// StartVoiceRecording 启动麦克风录音并返回唯一 recID。
func (s *Service) StartVoiceRecording(ctx context.Context, sessionID, laneID string, onLevel func(float32)) (string, error) {
	status := s.SpeechAvailability(sessionID, laneID)
	if !status.Available {
		return "", appErr("input", "当前会话不支持语音听写", status.Reason, "", false)
	}
	s.speechMu.Lock()
	if s.activeRec != nil {
		s.speechMu.Unlock()
		return "", appErr("conflict", "已有正在进行的录音", "", "", false)
	}
	s.speechMu.Unlock()

	recSess, err := s.speechRecorder.Start(ctx, onLevel)
	if err != nil {
		return "", appErr("io", "无法启动麦克风录音", err.Error(), "", false)
	}
	rec := &activeVoiceRecording{
		id:        newRecordingID(),
		sessionID: strings.TrimSpace(sessionID),
		laneID:    normalizeLaneID(laneID),
		status:    status,
		cfg:       s.currentSpeechConfig(),
		session:   recSess,
		startedAt: s.now(),
	}
	s.speechMu.Lock()
	if s.activeRec != nil {
		s.speechMu.Unlock()
		recSess.Cancel()
		return "", appErr("conflict", "已有正在进行的录音", "", "", false)
	}
	s.activeRec = rec
	s.speechMu.Unlock()
	return rec.id, nil
}

// StopVoiceRecordingAndTranscribe 停止指定录音并路由至生效的转写后端返回纯文本。
func (s *Service) StopVoiceRecordingAndTranscribe(ctx context.Context, recID string) (workflow.SpeechTranscribeResult, error) {
	s.speechMu.Lock()
	rec := s.activeRec
	if rec == nil || (recID != "" && rec.id != recID) {
		s.speechMu.Unlock()
		return workflow.SpeechTranscribeResult{}, appErr("input", "未找到对应的进行中录音", recID, "", false)
	}
	s.activeRec = nil
	s.speechMu.Unlock()

	wavBytes, err := rec.session.Stop()
	if err != nil {
		return workflow.SpeechTranscribeResult{}, appErr("io", "停止录音失败", err.Error(), "", false)
	}
	durationMs := max(int64(0), s.now().Sub(rec.startedAt).Milliseconds())

	if rec.status.ActiveProvider == workflow.SpeechModeACPAudio {
		audioRT, ok := s.sessions.(executor.AudioTranscriberRuntime)
		if !ok {
			return workflow.SpeechTranscribeResult{}, appErr("internal", "当前运行时不支持 ACP 原生音频转写", "", "", false)
		}
		turnReq, _, _, err := s.buildControlsTurnRequest(rec.sessionID, rec.laneID, "")
		if err != nil {
			return workflow.SpeechTranscribeResult{}, err
		}
		text, err := audioRT.TranscribeAudio(ctx, turnReq, wavBytes, "audio/wav", rec.cfg.Language)
		if err != nil {
			return workflow.SpeechTranscribeResult{}, appErr("executor", "语音转写失败", err.Error(), "", false)
		}
		return workflow.SpeechTranscribeResult{
			Text:       strings.TrimSpace(text),
			Provider:   workflow.SpeechModeACPAudio,
			DurationMs: durationMs,
			Language:   rec.cfg.Language,
		}, nil
	}

	tr, ok := s.speechTranscribers.Get(rec.status.ActiveProvider)
	if !ok {
		return workflow.SpeechTranscribeResult{}, errors.New("未找到对应的语音转写后端")
	}
	text, err := tr.Transcribe(ctx, speech.TranscribeRequest{
		Audio:    wavBytes,
		MimeType: "audio/wav",
		Language: rec.cfg.Language,
		Config:   rec.cfg,
	})
	if err != nil {
		return workflow.SpeechTranscribeResult{}, appErr("executor", fmt.Sprintf("%s 转写失败", tr.Label()), err.Error(), "", false)
	}
	return workflow.SpeechTranscribeResult{
		Text:       strings.TrimSpace(text),
		Provider:   rec.status.ActiveProvider,
		DurationMs: durationMs,
		Language:   rec.cfg.Language,
	}, nil
}

// CancelVoiceRecording 幂等取消当前录音并丢弃音频缓冲。
func (s *Service) CancelVoiceRecording(recID string) {
	s.speechMu.Lock()
	rec := s.activeRec
	if rec == nil || (recID != "" && rec.id != recID) {
		s.speechMu.Unlock()
		return
	}
	s.activeRec = nil
	s.speechMu.Unlock()
	rec.session.Cancel()
}
