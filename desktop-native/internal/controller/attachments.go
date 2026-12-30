package controller

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// DefaultPasteDedupWindow 防止菜单 Paste 与快捷键双路由在短窗口内重复插入相同图片（对标 Alma cmp_paste_once）。
const DefaultPasteDedupWindow = 400 * time.Millisecond

// PasteDeduplicator 在指定时间窗口内按泳道 + 内容 SHA-256 去重粘贴事件。
type PasteDeduplicator struct {
	mu     sync.Mutex
	window time.Duration
	now    func() time.Time
	last   map[string]pasteMark
}

type pasteMark struct {
	sum [sha256.Size]byte
	at  time.Time
}

// NewPasteDeduplicator 创建可注入时钟的粘贴去重器。
func NewPasteDeduplicator(window time.Duration, now func() time.Time) *PasteDeduplicator {
	if window <= 0 {
		window = DefaultPasteDedupWindow
	}
	if now == nil {
		now = time.Now
	}
	return &PasteDeduplicator{
		window: window,
		now:    now,
		last:   make(map[string]pasteMark),
	}
}

// IsDuplicate 记录本次粘贴并返回是否属于去重窗口内的重复载荷。
func (d *PasteDeduplicator) IsDuplicate(laneKey string, raw []byte) bool {
	if d == nil || len(raw) == 0 {
		return false
	}
	sum := sha256.Sum256(raw)
	now := d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if prev, ok := d.last[laneKey]; ok && prev.sum == sum && now.Sub(prev.at) >= 0 && now.Sub(prev.at) < d.window {
		return true
	}
	d.last[laneKey] = pasteMark{sum: sum, at: now}
	return false
}

// DetectImageMime 返回受支持图片的 MIME 类型与扩展名。
func DetectImageMime(raw []byte) (mime string, ext string, ok bool) {
	if len(raw) == 0 {
		return "", "", false
	}
	detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(raw), ";")[0]))
	switch detected {
	case "image/png":
		return detected, ".png", true
	case "image/jpeg":
		return detected, ".jpg", true
	case "image/webp":
		return detected, ".webp", true
	case "image/gif":
		return detected, ".gif", true
	default:
		return "", "", false
	}
}

// BuildImageAttachmentFromBytes 从内存图片字节构造校验后的 PromptAttachment。
func BuildImageAttachmentFromBytes(seq int64, raw []byte, sourcePath string) (workflow.PromptAttachment, error) {
	if len(raw) == 0 {
		return workflow.PromptAttachment{}, fmt.Errorf("剪贴板图片内容为空")
	}
	if int64(len(raw)) > workflow.MaxImageAttachmentBytes {
		return workflow.PromptAttachment{}, fmt.Errorf("图片超过 8 MiB 上限")
	}
	mime, ext, ok := DetectImageMime(raw)
	if !ok {
		return workflow.PromptAttachment{}, fmt.Errorf("仅支持 PNG/JPEG/WebP/GIF 图片")
	}
	name := fmt.Sprintf("screenshot-%d%s", seq, ext)
	cleanPath := strings.TrimSpace(sourcePath)
	if cleanPath != "" {
		name = filepath.Base(cleanPath)
	}
	cp := make([]byte, len(raw))
	copy(cp, raw)
	return workflow.PromptAttachment{
		ID:        fmt.Sprintf("att-%d", seq),
		Kind:      workflow.AttachmentKindImage,
		Name:      name,
		MimeType:  mime,
		Path:      cleanPath,
		Data:      cp,
		SizeBytes: int64(len(cp)),
	}, nil
}

// BuildAttachmentFromPath 从本地文件路径构造图片或普通文件附件（跳过目录）。
func BuildAttachmentFromPath(seq int64, rawPath string) (workflow.PromptAttachment, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return workflow.PromptAttachment{}, fmt.Errorf("文件路径为空")
	}
	info, err := os.Stat(p)
	if err != nil {
		return workflow.PromptAttachment{}, fmt.Errorf("无法读取文件 %s: %w", filepath.Base(p), err)
	}
	if info.IsDir() {
		return workflow.PromptAttachment{}, fmt.Errorf("暂不支持直接拖入目录：%s", filepath.Base(p))
	}
	if isImageExt(filepath.Ext(p)) {
		if info.Size() > workflow.MaxImageAttachmentBytes {
			return workflow.PromptAttachment{}, fmt.Errorf("图片 %s 超过 8 MiB 上限", filepath.Base(p))
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return workflow.PromptAttachment{}, fmt.Errorf("读取图片失败：%w", err)
		}
		return BuildImageAttachmentFromBytes(seq, raw, p)
	}
	return workflow.PromptAttachment{
		ID:        fmt.Sprintf("att-%d", seq),
		Kind:      workflow.AttachmentKindFile,
		Name:      filepath.Base(p),
		Path:      p,
		SizeBytes: info.Size(),
	}, nil
}

func isImageExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	default:
		return false
	}
}
