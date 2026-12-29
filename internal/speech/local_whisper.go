package speech

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// LocalWhisperTranscriber 经 internal/proc 调度本地 whisper.cpp / sherpa-onnx 离线可执行程序。
type LocalWhisperTranscriber struct {
	runner proc.Runner
	models *ModelManager
}

// NewLocalWhisperTranscriber 创建本地离线 Whisper/Sherpa 转写后端。
func NewLocalWhisperTranscriber(runner proc.Runner, models *ModelManager) *LocalWhisperTranscriber {
	return &LocalWhisperTranscriber{runner: runner, models: models}
}

func (t *LocalWhisperTranscriber) ID() workflow.SpeechProviderMode {
	return workflow.SpeechModeLocalWhisper
}

func (t *LocalWhisperTranscriber) Label() string {
	return "本地离线 Whisper/Sherpa"
}

func (t *LocalWhisperTranscriber) resolveBinary(cfg workflow.SpeechConfig) (string, error) {
	if custom := strings.TrimSpace(cfg.LocalBinaryPath); custom != "" {
		if _, err := os.Stat(custom); err == nil {
			return custom, nil
		}
		return "", fmt.Errorf("指定的本地转写程序不存在: %s", custom)
	}
	candidates := []string{"whisper-cli", "whisper"}
	if strings.EqualFold(cfg.LocalEngine, "sherpa") {
		candidates = []string{"sherpa-onnx-offline"}
	}
	for _, name := range candidates {
		if p, err := proc.CachedLookPath(name); err == nil && p != "" {
			return p, nil
		}
	}
	return "", fmt.Errorf("未找到本地转写程序（请安装 %s 或在设置中指定路径）", strings.Join(candidates, " / "))
}

func (t *LocalWhisperTranscriber) Ready(cfg workflow.SpeechConfig) (bool, string) {
	norm := workflow.NormalizeSpeechConfig(cfg)
	if _, err := t.resolveBinary(norm); err != nil {
		return false, err.Error()
	}
	if t.models == nil {
		return false, "模型管理器未初始化"
	}
	if _, ok := t.models.ModelPath(norm.LocalModelID); !ok {
		return false, fmt.Sprintf("本地模型 %s 尚未下载", norm.LocalModelID)
	}
	return true, ""
}

func (t *LocalWhisperTranscriber) Transcribe(ctx context.Context, req TranscribeRequest) (string, error) {
	if t.runner == nil {
		return "", errors.New("进程执行器未初始化")
	}
	norm := workflow.NormalizeSpeechConfig(req.Config)
	bin, err := t.resolveBinary(norm)
	if err != nil {
		return "", err
	}
	if t.models == nil {
		return "", errors.New("模型管理器未初始化")
	}
	modelPath, ok := t.models.ModelPath(norm.LocalModelID)
	if !ok {
		return "", fmt.Errorf("本地模型 %s 尚未下载", norm.LocalModelID)
	}

	tmp, err := os.CreateTemp("", "dfs-speech-*.wav")
	if err != nil {
		return "", fmt.Errorf("创建临时音频文件失败: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(req.Audio); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	var args []string
	lang := strings.TrimSpace(req.Language)
	if strings.EqualFold(norm.LocalEngine, "sherpa") {
		args = []string{"--sense-voice-model=" + modelPath, tmpPath}
	} else {
		args = []string{"-m", modelPath, "-f", tmpPath, "-nt"}
		if lang != "" && !strings.EqualFold(lang, "auto") {
			args = append(args, "-l", lang)
		}
	}

	var stdout bytes.Buffer
	_, err = t.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           args,
		Stdout:         &stdout,
		CeilingTimeout: 90 * time.Second,
		IdleTimeout:    45 * time.Second,
	})
	if err != nil {
		return "", fmt.Errorf("本地转写执行失败: %w", err)
	}
	text := strings.TrimSpace(stdout.String())
	if text == "" {
		return "", errors.New("未识别出有效文字")
	}
	return text, nil
}
