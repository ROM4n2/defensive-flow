package speech

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

var modelDownloadHosts = []struct {
	source string
	base   string
}{
	{source: "direct", base: "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/"},
	{source: "hf-mirror", base: "https://hf-mirror.com/ggerganov/whisper.cpp/resolve/main/"},
}

var builtinModels = []workflow.SpeechModelInfo{
	{ID: "tiny", Name: "Whisper Tiny（最快）", Engine: "whisper", Filename: "ggml-tiny.bin", SizeBytes: 77_691_713, Language: "多语言"},
	{ID: "base", Name: "Whisper Base（均衡推荐）", Engine: "whisper", Filename: "ggml-base.bin", SizeBytes: 147_951_465, Language: "多语言"},
	{ID: "small", Name: "Whisper Small（中英更准）", Engine: "whisper", Filename: "ggml-small.bin", SizeBytes: 487_601_967, Language: "多语言"},
	{ID: "medium", Name: "Whisper Medium（高精度）", Engine: "whisper", Filename: "ggml-medium.bin", SizeBytes: 1_533_763_059, Language: "多语言"},
	{ID: "large-v3-turbo", Name: "Whisper Large v3 Turbo", Engine: "whisper", Filename: "ggml-large-v3-turbo.bin", SizeBytes: 1_624_555_275, Language: "多语言"},
}

// ModelManager 管理本地 whisper.cpp GGML 模型目录（白名单校验 + hf-mirror 国内镜像回退 + 原子落盘）。
type ModelManager struct {
	Dir       string
	Transport http.RoundTripper
}

// NewModelManager 创建绑定指定目录的本地模型管理器。
func NewModelManager(dir string) *ModelManager {
	return &ModelManager{Dir: strings.TrimSpace(dir)}
}

func lookupBuiltinModel(id string) (workflow.SpeechModelInfo, bool) {
	target := strings.TrimSpace(id)
	for _, m := range builtinModels {
		if m.ID == target {
			return m, true
		}
	}
	return workflow.SpeechModelInfo{}, false
}

// ListModels 返回内置模型目录及本地下载状态。
func (m *ModelManager) ListModels() []workflow.SpeechModelInfo {
	out := make([]workflow.SpeechModelInfo, len(builtinModels))
	for i, item := range builtinModels {
		cp := item
		if p, ok := m.ModelPath(item.ID); ok {
			cp.Downloaded = true
			cp.LocalPath = p
		}
		out[i] = cp
	}
	return out
}

// ModelPath 按白名单检查指定模型是否已完整落盘并返回绝对路径。
func (m *ModelManager) ModelPath(id string) (string, bool) {
	if m == nil || strings.TrimSpace(m.Dir) == "" {
		return "", false
	}
	spec, ok := lookupBuiltinModel(id)
	if !ok {
		return "", false
	}
	p := filepath.Join(m.Dir, spec.Filename)
	info, err := os.Stat(p)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return "", false
	}
	return p, true
}

func (m *ModelManager) candidateHosts(pref string) []struct {
	source string
	base   string
} {
	switch strings.ToLower(strings.TrimSpace(pref)) {
	case "direct":
		return modelDownloadHosts[:1]
	case "hf-mirror":
		return modelDownloadHosts[1:]
	default:
		return modelDownloadHosts
	}
}

// DownloadModel 下载白名单模型至 <Dir>/<filename>（先写 .tmp 再原子 Rename；取消/失败自动清理 .tmp）。
func (m *ModelManager) DownloadModel(ctx context.Context, id, mirrorPref string, onProgress func(workflow.SpeechDownloadProgress)) (string, error) {
	if m == nil || strings.TrimSpace(m.Dir) == "" {
		return "", fmt.Errorf("未配置本地模型存储目录")
	}
	spec, ok := lookupBuiltinModel(id)
	if !ok {
		return "", fmt.Errorf("不支持的模型 ID: %s", id)
	}
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return "", err
	}
	dest := filepath.Join(m.Dir, spec.Filename)
	tmp := dest + ".tmp"
	hosts := m.candidateHosts(mirrorPref)
	var lastErr error
	for _, h := range hosts {
		url := h.base + spec.Filename
		if err := m.downloadOne(ctx, spec, h.source, url, tmp, dest, onProgress); err == nil {
			return dest, nil
		} else {
			_ = os.Remove(tmp)
			lastErr = err
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
		}
	}
	return "", fmt.Errorf("下载模型 %s 失败: %w", id, lastErr)
}

func (m *ModelManager) downloadOne(
	ctx context.Context,
	spec workflow.SpeechModelInfo,
	source, rawURL, tmp, dest string,
	onProgress func(workflow.SpeechDownloadProgress),
) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Transport: m.Transport, Timeout: 30 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s 返回 HTTP %d", source, resp.StatusCode)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = spec.SizeBytes
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	buf := make([]byte, 32*1024)
	var written int64
	var lastEmit time.Time
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return werr
			}
			written += int64(n)
			if onProgress != nil && (time.Since(lastEmit) >= 120*time.Millisecond || rerr == io.EOF) {
				lastEmit = time.Now()
				onProgress(workflow.SpeechDownloadProgress{
					ModelID:    spec.ID,
					Source:     source,
					Downloaded: written,
					Total:      total,
				})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = f.Close()
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(workflow.SpeechDownloadProgress{
			ModelID:    spec.ID,
			Source:     source,
			Downloaded: written,
			Total:      total,
			Done:       true,
		})
	}
	return nil
}

// DeleteModel 删除白名单内已下载的本地模型文件。
func (m *ModelManager) DeleteModel(id string) error {
	spec, ok := lookupBuiltinModel(id)
	if !ok {
		return fmt.Errorf("不支持的模型 ID: %s", id)
	}
	p := filepath.Join(m.Dir, spec.Filename)
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
