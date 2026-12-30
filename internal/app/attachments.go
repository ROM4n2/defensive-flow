package app

import (
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const defaultAttachmentPrompt = "请结合附带的图片/文件进行分析。"

// normalizeAttachmentsForTurn 校验并归一化本轮附件；
// 当仅提交附件而正文为空时提供默认提示词，且持久化摘要绝不包含原始二进制或仓库外绝对路径。
func normalizeAttachmentsForTurn(repo, msg string, atts []workflow.PromptAttachment) (string, []workflow.AttachmentSummary, error) {
	trimmed := strings.TrimSpace(msg)
	if len(atts) == 0 {
		if trimmed == "" {
			return "", nil, appErr("input", "消息内容不能为空", "", "", false)
		}
		return trimmed, nil, nil
	}
	if err := workflow.ValidatePromptAttachments(atts); err != nil {
		return "", nil, appErr("input", err.Error(), "", "", false)
	}
	if trimmed == "" {
		trimmed = defaultAttachmentPrompt
	}
	sums := workflow.SummarizeAttachments(atts)
	absRepo := ""
	if strings.TrimSpace(repo) != "" {
		if r, err := filepath.Abs(repo); err == nil {
			absRepo = r
		}
	}
	for i, a := range atts {
		p := strings.TrimSpace(a.Path)
		if p == "" {
			continue
		}
		if absRepo != "" {
			if absP, err := filepath.Abs(p); err == nil {
				if rel, rErr := filepath.Rel(absRepo, absP); rErr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					sums[i].RelPath = filepath.ToSlash(rel)
					continue
				}
			}
		}
		sums[i].RelPath = filepath.Base(p)
	}
	return trimmed, sums, nil
}
