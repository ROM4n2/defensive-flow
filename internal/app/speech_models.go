package app

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ListSpeechModels 返回内置本地离线语音模型目录及下载状态。
func (s *Service) ListSpeechModels() []workflow.SpeechModelInfo {
	if s == nil || s.speechModels == nil {
		return nil
	}
	return s.speechModels.ListModels()
}

// DownloadSpeechModel 下载指定的本地离线语音模型（支持国内 hf-mirror 自动回退与进度回调）。
func (s *Service) DownloadSpeechModel(ctx context.Context, modelID string, onProgress func(workflow.SpeechDownloadProgress)) (workflow.SpeechModelInfo, error) {
	if s == nil || s.speechModels == nil {
		return workflow.SpeechModelInfo{}, appErr("internal", "模型管理器未初始化", "", "", false)
	}
	cfg := s.currentSpeechConfig()
	if _, err := s.speechModels.DownloadModel(ctx, modelID, cfg.MirrorPreference, onProgress); err != nil {
		return workflow.SpeechModelInfo{}, appErr("io", "下载语音模型失败", err.Error(), modelID, false)
	}
	for _, m := range s.speechModels.ListModels() {
		if m.ID == modelID {
			return m, nil
		}
	}
	return workflow.SpeechModelInfo{ID: modelID, Downloaded: true}, nil
}

// DeleteSpeechModel 删除已下载的本地离线语音模型。
func (s *Service) DeleteSpeechModel(modelID string) error {
	if s == nil || s.speechModels == nil {
		return nil
	}
	if err := s.speechModels.DeleteModel(modelID); err != nil {
		return appErr("io", "删除语音模型失败", err.Error(), modelID, false)
	}
	return nil
}
