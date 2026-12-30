package workflow

import (
	"fmt"
	"slices"
	"strings"
)

const (
	// AttachmentKindImage 表示图片附件（支持 ACP ImageBlock 或路径降级）。
	AttachmentKindImage = "image"
	// AttachmentKindFile 表示普通文件附件（经 ACP ResourceLinkBlock 或路径提示传递）。
	AttachmentKindFile = "file"
	// MaxAttachmentsPerTurn 限制单轮消息最多携带的附件数。
	MaxAttachmentsPerTurn = 6
	// MaxImageAttachmentBytes 限制单张图片附件的原始字节上限（8 MiB）。
	MaxImageAttachmentBytes = 8 << 20
)

// PromptAttachment 描述单轮发送时携带的内存附件（Raw Data 永不落盘 JSON）。
type PromptAttachment struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	MimeType  string `json:"mime_type,omitempty"`
	Path      string `json:"path,omitempty"`
	Data      []byte `json:"-"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

// AttachmentSummary 描述持久化于消息历史中的轻量附件元数据（不含原始二进制或 base64）。
type AttachmentSummary struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	MimeType  string `json:"mime_type,omitempty"`
	RelPath   string `json:"rel_path,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

// ValidatePromptAttachments 校验单轮附件的数量、类型、大小与载荷完整性。
func ValidatePromptAttachments(atts []PromptAttachment) error {
	if len(atts) > MaxAttachmentsPerTurn {
		return fmt.Errorf("附件数量超过上限（最多 %d 个）", MaxAttachmentsPerTurn)
	}
	for i, a := range atts {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			return fmt.Errorf("第 %d 个附件缺少文件名", i+1)
		}
		switch a.Kind {
		case AttachmentKindImage:
			if len(a.Data) == 0 && strings.TrimSpace(a.Path) == "" {
				return fmt.Errorf("图片附件 %q 缺少内容或路径", name)
			}
			size := int64(len(a.Data))
			if size == 0 {
				size = a.SizeBytes
			}
			if size > MaxImageAttachmentBytes {
				return fmt.Errorf("图片附件 %q 超过 8 MiB 上限", name)
			}
			if a.MimeType != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.MimeType)), "image/") {
				return fmt.Errorf("图片附件 %q 的 MIME 类型无效：%s", name, a.MimeType)
			}
		case AttachmentKindFile:
			if strings.TrimSpace(a.Path) == "" {
				return fmt.Errorf("文件附件 %q 缺少本地路径", name)
			}
		default:
			return fmt.Errorf("附件 %q 的类型不受支持：%s", name, a.Kind)
		}
	}
	return nil
}

// SummarizeAttachments 生成可安全持久化的轻量附件摘要切片（不含原始字节）。
func SummarizeAttachments(atts []PromptAttachment) []AttachmentSummary {
	if len(atts) == 0 {
		return nil
	}
	out := make([]AttachmentSummary, 0, len(atts))
	for _, a := range atts {
		size := a.SizeBytes
		if size == 0 && len(a.Data) > 0 {
			size = int64(len(a.Data))
		}
		out = append(out, AttachmentSummary{
			Kind:      a.Kind,
			Name:      strings.TrimSpace(a.Name),
			MimeType:  strings.TrimSpace(a.MimeType),
			SizeBytes: size,
		})
	}
	return out
}

// ClonePromptAttachments 深拷贝附件列表及其字节缓冲，防止跨协程共享可变切片。
func ClonePromptAttachments(in []PromptAttachment) []PromptAttachment {
	if len(in) == 0 {
		return nil
	}
	out := make([]PromptAttachment, len(in))
	for i, a := range in {
		cp := a
		cp.Data = slices.Clone(a.Data)
		out[i] = cp
	}
	return out
}
