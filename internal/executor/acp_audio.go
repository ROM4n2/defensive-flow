package executor

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// AudioTranscriberRuntime 定义支持经隔离 ACP 会话进行原生音频转写的可选运行时接口。
type AudioTranscriberRuntime interface {
	TranscribeAudio(ctx context.Context, req SessionTurnRequest, audio []byte, mimeType, language string) (string, error)
}

func buildAudioTranscribePrompt(language string) string {
	lang := strings.TrimSpace(language)
	hint := "请准确识别这段语音的原始语言（常见中英文编程术语混说，请保留代码标识符与命令原样）。"
	if lang != "" && !strings.EqualFold(lang, "auto") {
		hint = fmt.Sprintf("请准确识别这段语音（优先语言：%s，常见中英文编程术语混说，请保留代码标识符与命令原样）。", lang)
	}
	return hint + "仅输出转写后的纯文本，不要回答问题，不要调用任何工具，不要添加引号、解释或前后缀。"
}

// TranscribeAudio 通过完全隔离的一次性 ACP 会话将 WAV/音频字节转写为纯文本，绝不污染当前会话上下文。
func (p *SessionPool) TranscribeAudio(ctx context.Context, req SessionTurnRequest, audio []byte, mimeType, language string) (string, error) {
	if req.Profile.Protocol != ProtocolACP && req.Profile.Driver != "acp" {
		return "", errors.New("当前 Agent 不是 ACP 协议通道，不支持原生音频转写")
	}
	if len(audio) == 0 {
		return "", errors.New("音频内容为空，无法转写")
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "audio/wav"
	}
	workDir := req.WorkDir
	if workDir == "" {
		workDir = "."
	}
	absWork, err := filepath.Abs(workDir)
	if err != nil {
		return "", fmt.Errorf("resolve audio workdir: %w", err)
	}
	if req.IdleTimeout <= 0 {
		req.IdleTimeout = 45 * time.Second
	}
	if req.CeilingTimeout <= 0 {
		req.CeilingTimeout = 60 * time.Second
	}

	isolatedReq := SessionTurnRequest{
		SessionKey:     fmt.Sprintf("%s:audio:%d", strings.TrimSpace(req.SessionKey), time.Now().UnixNano()),
		Role:           workflow.RolePlanner,
		Profile:        req.Profile,
		WorkDir:        absWork,
		Permission:     PermReadOnly,
		IdleTimeout:    req.IdleTimeout,
		CeilingTimeout: req.CeilingTimeout,
		Guard:          req.Guard,
	}

	sess, err := p.openACPSession(ctx, isolatedReq.SessionKey, absWork, PermReadOnly, isolatedReq)
	if err != nil {
		return "", fmt.Errorf("打开独立音频转写会话失败: %w", err)
	}
	defer sess.close(context.WithoutCancel(ctx))

	if !sess.client.controlsSnapshot().AudioInputSupported {
		return "", errors.New("当前 Agent 未声明原生音频输入能力（promptCapabilities.audio=false）")
	}

	sess.client.beginTurn(InvokeRequest{
		Role:           workflow.RolePlanner,
		Profile:        req.Profile,
		WorkDir:        absWork,
		Permission:     PermReadOnly,
		PersistSession: false,
		Guard:          req.Guard,
	}, sess.writeDiag)
	sess.proc.TouchActivity()
	resp, err := sess.conn.Prompt(ctx, acp.PromptRequest{
		SessionId: sess.sessionID,
		Prompt: []acp.ContentBlock{
			acp.TextBlock(buildAudioTranscribePrompt(language)),
			acp.AudioBlock(base64.StdEncoding.EncodeToString(audio), mimeType),
		},
	})
	if err != nil {
		return "", fmt.Errorf("音频转写请求失败: %w", err)
	}
	if stopErr := acpPromptStopError(resp.StopReason); stopErr != nil {
		return "", fmt.Errorf("音频转写未正常完成: %w", stopErr)
	}
	sess.client.mu.Lock()
	text := strings.TrimSpace(sess.client.text.String())
	sess.client.mu.Unlock()
	if text == "" {
		return "", errors.New("未识别出有效文字")
	}
	return text, nil
}
