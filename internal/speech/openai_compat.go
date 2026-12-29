package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const defaultOpenAIBaseURL = "https://api.openai.com/v1"

// OpenAICompatTranscriber 调用 OpenAI 兼容的出站 HTTPS /audio/transcriptions 接口（零监听端口）。
type OpenAICompatTranscriber struct {
	Transport http.RoundTripper
	Timeout   time.Duration
}

// NewOpenAICompatTranscriber 创建 OpenAI 兼容 STT 转写后端。
func NewOpenAICompatTranscriber(rt http.RoundTripper) *OpenAICompatTranscriber {
	return &OpenAICompatTranscriber{Transport: rt, Timeout: 60 * time.Second}
}

func (t *OpenAICompatTranscriber) ID() workflow.SpeechProviderMode {
	return workflow.SpeechModeOpenAICompat
}

func (t *OpenAICompatTranscriber) Label() string {
	return "OpenAI 兼容 STT"
}

func resolveOpenAIKey(cfg workflow.SpeechConfig) string {
	if k := strings.TrimSpace(cfg.OpenAIAPIKey); k != "" {
		return k
	}
	envName := strings.TrimSpace(cfg.OpenAIAPIKeyEnv)
	if envName == "" {
		envName = "OPENAI_API_KEY"
	}
	return strings.TrimSpace(os.Getenv(envName))
}

func isLoopbackBaseURL(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func (t *OpenAICompatTranscriber) Ready(cfg workflow.SpeechConfig) (bool, string) {
	if resolveOpenAIKey(cfg) != "" || isLoopbackBaseURL(cfg.OpenAIBaseURL) {
		return true, ""
	}
	return false, "请配置 API Key（或环境变量）或本地兼容服务地址"
}

func (t *OpenAICompatTranscriber) Transcribe(ctx context.Context, req TranscribeRequest) (string, error) {
	cfg := workflow.NormalizeSpeechConfig(req.Config)
	key := resolveOpenAIKey(cfg)
	if key == "" && !isLoopbackBaseURL(cfg.OpenAIBaseURL) {
		return "", errors.New("未配置 OpenAI 兼容 STT API Key")
	}
	baseURL := cfg.OpenAIBaseURL
	if baseURL == "" {
		baseURL = defaultOpenAIBaseURL
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/audio/transcriptions"

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "speech.wav")
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(req.Audio); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", cfg.OpenAIModel)
	_ = mw.WriteField("response_format", "json")
	lang := strings.TrimSpace(req.Language)
	if lang != "" && !strings.EqualFold(lang, "auto") {
		_ = mw.WriteField("language", lang)
	}
	if err := mw.Close(); err != nil {
		return "", err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return "", fmt.Errorf("构造转写请求失败: %w", err)
	}
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	if key != "" {
		httpReq.Header.Set("Authorization", "Bearer "+key)
	}

	timeout := t.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	client := &http.Client{Transport: t.Transport, Timeout: timeout}
	resp, err := client.Do(httpReq)
	if err != nil {
		msg := err.Error()
		if key != "" {
			msg = strings.ReplaceAll(msg, key, "[REDACTED]")
		}
		return "", fmt.Errorf("调用转写服务失败: %s", msg)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("读取转写响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(string(raw))
		if key != "" {
			detail = strings.ReplaceAll(detail, key, "[REDACTED]")
		}
		if len(detail) > 240 {
			detail = detail[:240] + "…"
		}
		return "", fmt.Errorf("转写服务返回 HTTP %d: %s", resp.StatusCode, detail)
	}

	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parsed); err == nil {
		text := strings.TrimSpace(parsed.Text)
		if text == "" {
			return "", errors.New("未识别出有效文字")
		}
		return text, nil
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", errors.New("未识别出有效文字")
	}
	return text, nil
}
