package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

// SpeechSettingsActions 封装设置弹窗中的离线语音模型管理回调。
type SpeechSettingsActions struct {
	OnRefreshSpeechModels  func()
	OnDownloadSpeechModel  func(modelID string)
	OnCancelSpeechDownload func()
	OnDeleteSpeechModel    func(modelID string)
}

// SpeechSettingsState 集中持有设置弹窗中的语音听写草稿与模型下载状态。
type SpeechSettingsState struct {
	Mode             *ui.Signal[string]
	Language         *ui.Signal[string]
	LocalEngine      *ui.Signal[string]
	LocalModelID     *ui.Signal[string]
	LocalBinaryPath  *ui.Signal[string]
	MirrorPreference *ui.Signal[string]
	OpenAIBaseURL    *ui.Signal[string]
	OpenAIModel      *ui.Signal[string]
	OpenAIAPIKey     *ui.Signal[string]
	OpenAIAPIKeyEnv  *ui.Signal[string]
	LocalCommandText *ui.Signal[string]

	Models         *ui.Signal[[]workflow.SpeechModelInfo]
	DownloadingID  *ui.Signal[string]
	DownloadStatus *ui.Signal[string]
	DownloadError  *ui.Signal[string]
}

// NewSpeechSettingsState 创建默认初始化的语音设置状态。
func NewSpeechSettingsState() *SpeechSettingsState {
	return &SpeechSettingsState{
		Mode:             ui.NewSignal(string(workflow.SpeechModeAuto)),
		Language:         ui.NewSignal("auto"),
		LocalEngine:      ui.NewSignal("whisper"),
		LocalModelID:     ui.NewSignal("base"),
		LocalBinaryPath:  ui.NewSignal(""),
		MirrorPreference: ui.NewSignal("auto"),
		OpenAIBaseURL:    ui.NewSignal(""),
		OpenAIModel:      ui.NewSignal("whisper-1"),
		OpenAIAPIKey:     ui.NewSignal(""),
		OpenAIAPIKeyEnv:  ui.NewSignal("OPENAI_API_KEY"),
		LocalCommandText: ui.NewSignal(""),
		Models:           ui.NewSignalFunc([]workflow.SpeechModelInfo{}, nil),
		DownloadingID:    ui.NewSignal(""),
		DownloadStatus:   ui.NewSignal(""),
		DownloadError:    ui.NewSignal(""),
	}
}

// SyncFromConfig 按持久化配置同步语音设置草稿信号。
func (s *SpeechSettingsState) SyncFromConfig(raw workflow.SpeechConfig) {
	if s == nil {
		return
	}
	cfg := workflow.NormalizeSpeechConfig(raw)
	s.Mode.Set(string(cfg.Mode))
	s.Language.Set(cfg.Language)
	s.LocalEngine.Set(cfg.LocalEngine)
	s.LocalModelID.Set(cfg.LocalModelID)
	s.LocalBinaryPath.Set(cfg.LocalBinaryPath)
	s.MirrorPreference.Set(cfg.MirrorPreference)
	s.OpenAIBaseURL.Set(cfg.OpenAIBaseURL)
	s.OpenAIModel.Set(cfg.OpenAIModel)
	s.OpenAIAPIKey.Set(cfg.OpenAIAPIKey)
	s.OpenAIAPIKeyEnv.Set(cfg.OpenAIAPIKeyEnv)
	s.LocalCommandText.Set(strings.Join(cfg.LocalCommand, " "))
}

// BuildConfig 从当前表单信号构建规范化后的 SpeechConfig。
func (s *SpeechSettingsState) BuildConfig() workflow.SpeechConfig {
	if s == nil {
		return workflow.NormalizeSpeechConfig(workflow.SpeechConfig{})
	}
	return workflow.NormalizeSpeechConfig(workflow.SpeechConfig{
		Mode:             workflow.SpeechProviderMode(s.Mode.Peek()),
		Language:         s.Language.Peek(),
		LocalEngine:      s.LocalEngine.Peek(),
		LocalModelID:     s.LocalModelID.Peek(),
		LocalBinaryPath:  s.LocalBinaryPath.Peek(),
		MirrorPreference: s.MirrorPreference.Peek(),
		OpenAIBaseURL:    s.OpenAIBaseURL.Peek(),
		OpenAIModel:      s.OpenAIModel.Peek(),
		OpenAIAPIKey:     s.OpenAIAPIKey.Peek(),
		OpenAIAPIKeyEnv:  s.OpenAIAPIKeyEnv.Peek(),
		LocalCommand:     strings.Fields(s.LocalCommandText.Peek()),
	})
}
