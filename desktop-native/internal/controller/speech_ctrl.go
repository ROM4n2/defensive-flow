package controller

import (
	"context"
	"strings"
	"unicode"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// AppendTranscriptToDraft 将语音转写结果安全追加到输入框草稿末尾，绝不自动发送。
func AppendTranscriptToDraft(draft, transcript string) string {
	text := strings.TrimSpace(transcript)
	if text == "" {
		return draft
	}
	if strings.TrimSpace(draft) == "" {
		return text
	}
	runes := []rune(draft)
	last := runes[len(runes)-1]
	if unicode.IsSpace(last) {
		return draft + text
	}
	return draft + " " + text
}

// SpeechAvailability 查询当前会话/泳道下语音听写是否可用及生效后端。
func (c *WorkbenchController) SpeechAvailability(sessionID, laneID string) workflow.SpeechStatus {
	if c == nil || c.svc == nil {
		return workflow.SpeechStatus{}
	}
	return c.svc.SpeechAvailability(strings.TrimSpace(sessionID), strings.TrimSpace(laneID))
}

// StartVoiceRecording 启动麦克风录音并透传实时 RMS 音量回调。
func (c *WorkbenchController) StartVoiceRecording(sessionID, laneID string, onLevel func(float32)) (string, error) {
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	recID, err := c.svc.StartVoiceRecording(ctx, strings.TrimSpace(sessionID), strings.TrimSpace(laneID), onLevel)
	if err != nil {
		ae := toAppError("io", err)
		c.emitNotice(ae.Message)
		return "", ae
	}
	return recID, nil
}

// StopVoiceRecordingAndTranscribe 停止指定录音并调用生效后端转写为纯文本。
func (c *WorkbenchController) StopVoiceRecordingAndTranscribe(recID string) (workflow.SpeechTranscribeResult, error) {
	res, err := c.svc.StopVoiceRecordingAndTranscribe(c.ctx, strings.TrimSpace(recID))
	if err != nil {
		ae := toAppError("executor", err)
		c.emitNotice(ae.Message)
		return workflow.SpeechTranscribeResult{}, ae
	}
	return res, nil
}

// CancelVoiceRecording 幂等取消当前进行中的录音。
func (c *WorkbenchController) CancelVoiceRecording(recID string) {
	if c == nil || c.svc == nil {
		return
	}
	c.svc.CancelVoiceRecording(strings.TrimSpace(recID))
}

// ListSpeechModels 返回内置本地离线语音模型目录及下载状态。
func (c *WorkbenchController) ListSpeechModels() []workflow.SpeechModelInfo {
	if c == nil || c.svc == nil {
		return nil
	}
	return c.svc.ListSpeechModels()
}

// DownloadSpeechModel 下载指定本地离线语音模型并透传进度回调。
func (c *WorkbenchController) DownloadSpeechModel(ctx context.Context, modelID string, onProgress func(workflow.SpeechDownloadProgress)) (workflow.SpeechModelInfo, error) {
	info, err := c.svc.DownloadSpeechModel(ctx, strings.TrimSpace(modelID), onProgress)
	if err != nil {
		ae := toAppError("io", err)
		c.emitNotice(ae.Message)
		return workflow.SpeechModelInfo{}, ae
	}
	return info, nil
}

// DeleteSpeechModel 删除已下载的本地离线语音模型。
func (c *WorkbenchController) DeleteSpeechModel(modelID string) error {
	if err := c.svc.DeleteSpeechModel(strings.TrimSpace(modelID)); err != nil {
		ae := toAppError("io", err)
		c.emitNotice(ae.Message)
		return ae
	}
	return nil
}
