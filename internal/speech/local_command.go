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

// LocalCommandTranscriber 经 internal/proc 调用用户自定义本地转写命令（支持 {file} / {lang} 占位符）。
type LocalCommandTranscriber struct {
	runner proc.Runner
}

// NewLocalCommandTranscriber 创建自定义本地命令 STT 后端。
func NewLocalCommandTranscriber(runner proc.Runner) *LocalCommandTranscriber {
	return &LocalCommandTranscriber{runner: runner}
}

func (t *LocalCommandTranscriber) ID() workflow.SpeechProviderMode {
	return workflow.SpeechModeLocalCommand
}

func (t *LocalCommandTranscriber) Label() string {
	return "自定义本地命令"
}

func (t *LocalCommandTranscriber) resolveBinary(cmd []string) (string, error) {
	if len(cmd) == 0 || strings.TrimSpace(cmd[0]) == "" {
		return "", errors.New("未配置自定义转写命令")
	}
	bin := strings.TrimSpace(cmd[0])
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}
	resolved, err := proc.CachedLookPath(bin)
	if err != nil {
		return "", fmt.Errorf("未找到自定义命令: %s", bin)
	}
	return resolved, nil
}

func (t *LocalCommandTranscriber) Ready(cfg workflow.SpeechConfig) (bool, string) {
	if _, err := t.resolveBinary(cfg.LocalCommand); err != nil {
		return false, err.Error()
	}
	return true, ""
}

func (t *LocalCommandTranscriber) Transcribe(ctx context.Context, req TranscribeRequest) (string, error) {
	if t.runner == nil {
		return "", errors.New("进程执行器未初始化")
	}
	bin, err := t.resolveBinary(req.Config.LocalCommand)
	if err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp("", "dfs-speech-cmd-*.wav")
	if err != nil {
		return "", err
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

	lang := strings.TrimSpace(req.Language)
	if lang == "" {
		lang = "auto"
	}
	usedFile := false
	args := make([]string, 0, len(req.Config.LocalCommand))
	for _, a := range req.Config.LocalCommand[1:] {
		if strings.Contains(a, "{file}") {
			usedFile = true
			a = strings.ReplaceAll(a, "{file}", tmpPath)
		}
		a = strings.ReplaceAll(a, "{lang}", lang)
		args = append(args, a)
	}
	if !usedFile {
		args = append(args, tmpPath)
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
		return "", fmt.Errorf("自定义命令转写失败: %w", err)
	}
	text := strings.TrimSpace(stdout.String())
	if text == "" {
		return "", errors.New("未识别出有效文字")
	}
	return text, nil
}
