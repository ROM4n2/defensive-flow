package executor

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func filePathToURI(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	slash := filepath.ToSlash(trimmed)
	if len(slash) >= 2 && slash[1] == ':' && ((slash[0] >= 'A' && slash[0] <= 'Z') || (slash[0] >= 'a' && slash[0] <= 'z')) {
		slash = "/" + slash
	} else if !strings.HasPrefix(slash, "/") {
		if abs, err := filepath.Abs(trimmed); err == nil {
			slash = filepath.ToSlash(abs)
			if len(slash) >= 2 && slash[1] == ':' {
				slash = "/" + slash
			}
		} else {
			slash = "/" + slash
		}
	}
	u := url.URL{Scheme: "file", Path: slash}
	return u.String()
}

func buildACPPromptBlocks(prompt string, atts []workflow.PromptAttachment, imageSupported bool) []acp.ContentBlock {
	if len(atts) == 0 {
		return []acp.ContentBlock{acp.TextBlock(prompt)}
	}
	var notes []string
	extra := make([]acp.ContentBlock, 0, len(atts))
	for _, a := range atts {
		name := strings.TrimSpace(a.Name)
		if name == "" {
			name = filepath.Base(a.Path)
		}
		switch a.Kind {
		case workflow.AttachmentKindImage:
			mime := strings.TrimSpace(a.MimeType)
			if mime == "" {
				mime = "image/png"
			}
			if imageSupported && len(a.Data) > 0 {
				extra = append(extra, acp.ImageBlock(base64.StdEncoding.EncodeToString(a.Data), mime))
				continue
			}
			if strings.TrimSpace(a.Path) != "" {
				extra = append(extra, acp.ResourceLinkBlock(name, filePathToURI(a.Path)))
				notes = append(notes, fmt.Sprintf("[附带图片: %s (%s)，当前 Agent 未声明图像直传，已按文件引用传递]", name, a.Path))
			} else {
				notes = append(notes, fmt.Sprintf("[附带图片: %s (%s)，当前 Agent 不支持直接接收剪贴板图像，请先保存为文件或切换到支持图像的模型]", name, mime))
			}
		case workflow.AttachmentKindFile:
			if strings.TrimSpace(a.Path) != "" {
				extra = append(extra, acp.ResourceLinkBlock(name, filePathToURI(a.Path)))
			}
		}
	}
	text := prompt
	if len(notes) > 0 {
		if strings.TrimSpace(text) != "" {
			text += "\n\n" + strings.Join(notes, "\n")
		} else {
			text = strings.Join(notes, "\n")
		}
	}
	blocks := make([]acp.ContentBlock, 0, 1+len(extra))
	blocks = append(blocks, acp.TextBlock(text))
	blocks = append(blocks, extra...)
	return blocks
}

func buildCLIAttachmentNote(atts []workflow.PromptAttachment) string {
	if len(atts) == 0 {
		return ""
	}
	var lines []string
	for _, a := range atts {
		name := strings.TrimSpace(a.Name)
		switch a.Kind {
		case workflow.AttachmentKindFile:
			if strings.TrimSpace(a.Path) != "" {
				lines = append(lines, fmt.Sprintf("- 文件: %s (%s)", name, a.Path))
			}
		case workflow.AttachmentKindImage:
			if strings.TrimSpace(a.Path) != "" {
				lines = append(lines, fmt.Sprintf("- 图片: %s (%s)", name, a.Path))
			} else {
				lines = append(lines, fmt.Sprintf("- 图片: %s（CLI 模式不支持内联图像二进制，请保存为文件后提供路径）", name))
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "附带上下文：\n" + strings.Join(lines, "\n")
}
