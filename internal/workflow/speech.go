package workflow

import (
	"slices"
	"strings"
)

// SpeechProviderMode 标识语音听写转写引擎模式。
type SpeechProviderMode string

const (
	SpeechModeAuto         SpeechProviderMode = "auto"
	SpeechModeACPAudio     SpeechProviderMode = "acp_audio"
	SpeechModeLocalWhisper SpeechProviderMode = "local_whisper"
	SpeechModeOpenAICompat SpeechProviderMode = "openai_compatible"
	SpeechModeLocalCommand SpeechProviderMode = "local_command"
	SpeechModeOff          SpeechProviderMode = "off"
)

// SpeechConfig 描述语音听写持久化配置（纯值类型，零 I/O）。
type SpeechConfig struct {
	Mode             SpeechProviderMode `json:"mode,omitempty"`
	Language         string             `json:"language,omitempty"`
	LocalEngine      string             `json:"local_engine,omitempty"`      // "whisper" | "sherpa"
	LocalModelID     string             `json:"local_model_id,omitempty"`    // e.g. "small", "base", "large-v3-turbo"
	LocalBinaryPath  string             `json:"local_binary_path,omitempty"` // 用户可选指定的本地可执行路径
	MirrorPreference string             `json:"mirror_preference,omitempty"` // "auto" | "direct" | "hf-mirror"
	OpenAIBaseURL    string             `json:"openai_base_url,omitempty"`
	OpenAIModel      string             `json:"openai_model,omitempty"`
	OpenAIAPIKey     string             `json:"openai_api_key,omitempty"`
	OpenAIAPIKeyEnv  string             `json:"openai_api_key_env,omitempty"`
	LocalCommand     []string           `json:"local_command,omitempty"`
}

// SpeechStatus 描述当前会话下语音听写是否可用及生效后端。
type SpeechStatus struct {
	Available      bool               `json:"available"`
	ActiveProvider SpeechProviderMode `json:"active_provider,omitempty"`
	ProviderLabel  string             `json:"provider_label,omitempty"`
	Reason         string             `json:"reason,omitempty"`
}

// SpeechModelInfo 描述一个可选的本地离线语音模型条目。
type SpeechModelInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Engine     string `json:"engine"` // "whisper" | "sherpa"
	Filename   string `json:"filename"`
	SizeBytes  int64  `json:"size_bytes"`
	Language   string `json:"language"`
	Downloaded bool   `json:"downloaded"`
	LocalPath  string `json:"local_path,omitempty"`
}

// SpeechDownloadProgress 描述本地模型下载进度快照。
type SpeechDownloadProgress struct {
	ModelID    string `json:"model_id"`
	Source     string `json:"source,omitempty"` // "direct" | "hf-mirror"
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Done       bool   `json:"done,omitempty"`
	Error      string `json:"error,omitempty"`
}

// SpeechTranscribeResult 描述一次语音转写结果。
type SpeechTranscribeResult struct {
	Text       string             `json:"text"`
	Provider   SpeechProviderMode `json:"provider"`
	DurationMs int64              `json:"duration_ms,omitempty"`
	Language   string             `json:"language,omitempty"`
}

// NormalizeSpeechConfig 对语音配置应用默认值与空白裁剪，避免下游散落兜底。
func NormalizeSpeechConfig(cfg SpeechConfig) SpeechConfig {
	out := cfg
	out.Mode = normalizeSpeechMode(cfg.Mode)
	out.Language = strings.TrimSpace(cfg.Language)
	if out.Language == "" {
		out.Language = "auto"
	}
	out.LocalEngine = strings.ToLower(strings.TrimSpace(cfg.LocalEngine))
	if out.LocalEngine != "sherpa" {
		out.LocalEngine = "whisper"
	}
	out.LocalModelID = strings.TrimSpace(cfg.LocalModelID)
	if out.LocalModelID == "" {
		out.LocalModelID = "base"
	}
	out.LocalBinaryPath = strings.TrimSpace(cfg.LocalBinaryPath)
	out.MirrorPreference = strings.ToLower(strings.TrimSpace(cfg.MirrorPreference))
	switch out.MirrorPreference {
	case "direct", "hf-mirror":
	default:
		out.MirrorPreference = "auto"
	}
	out.OpenAIBaseURL = strings.TrimRight(strings.TrimSpace(cfg.OpenAIBaseURL), "/")
	out.OpenAIModel = strings.TrimSpace(cfg.OpenAIModel)
	if out.OpenAIModel == "" {
		out.OpenAIModel = "whisper-1"
	}
	out.OpenAIAPIKey = strings.TrimSpace(cfg.OpenAIAPIKey)
	out.OpenAIAPIKeyEnv = strings.TrimSpace(cfg.OpenAIAPIKeyEnv)
	if out.OpenAIAPIKeyEnv == "" {
		out.OpenAIAPIKeyEnv = "OPENAI_API_KEY"
	}
	out.LocalCommand = slices.Clone(cfg.LocalCommand)
	return out
}

func normalizeSpeechMode(mode SpeechProviderMode) SpeechProviderMode {
	switch SpeechProviderMode(strings.ToLower(strings.TrimSpace(string(mode)))) {
	case SpeechModeACPAudio:
		return SpeechModeACPAudio
	case SpeechModeLocalWhisper:
		return SpeechModeLocalWhisper
	case SpeechModeOpenAICompat:
		return SpeechModeOpenAICompat
	case SpeechModeLocalCommand:
		return SpeechModeLocalCommand
	case SpeechModeOff:
		return SpeechModeOff
	default:
		return SpeechModeAuto
	}
}
