package controller

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// PastedSnippetMinLines 触发粘贴文本折叠的最小行数。
	PastedSnippetMinLines = 6
	// PastedSnippetMinRunes 触发粘贴文本折叠的最小字符数。
	PastedSnippetMinRunes = 500
	// MaxPastedSnippetsPerLane 单条泳道最多同时挂接的折叠粘贴片段数量。
	MaxPastedSnippetsPerLane = 6
	// MaxPastedSnippetBytes 单个粘贴片段的安全字节上限（按 UTF-8 边界截断）。
	MaxPastedSnippetBytes = 64 * 1024
)

// PastedSnippet 表示输入框中自动折叠的长粘贴文本片段（发送时无损拼入提示词）。
type PastedSnippet struct {
	ID      string
	Label   string
	Preview string
	Text    string
	Lines   int
	Runes   int
}

func normalizeLineBreaks(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func clipUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// ShouldCollapsePastedText 判断粘贴文本是否达到自动折叠为芯片的阈值（>=6 行或 >=500 字符）。
func ShouldCollapsePastedText(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	norm := normalizeLineBreaks(text)
	if utf8.RuneCountInString(norm) >= PastedSnippetMinRunes {
		return true
	}
	return strings.Count(norm, "\n")+1 >= PastedSnippetMinLines
}

// NewPastedSnippet 创建按 UTF-8 边界裁剪并带单行摘要的 PastedSnippet。
func NewPastedSnippet(id, text string) PastedSnippet {
	norm := clipUTF8Bytes(normalizeLineBreaks(text), MaxPastedSnippetBytes)
	lines := strings.Count(norm, "\n") + 1
	runes := utf8.RuneCountInString(norm)
	label := fmt.Sprintf("粘贴片段 · %d 行", lines)
	if lines == 1 {
		label = fmt.Sprintf("粘贴片段 · %d 字", runes)
	}
	preview := ""
	for _, ln := range strings.Split(norm, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			preview = t
			break
		}
	}
	if utf8.RuneCountInString(preview) > 64 {
		preview = string([]rune(preview)[:64]) + "…"
	}
	return PastedSnippet{
		ID:      id,
		Label:   label,
		Preview: preview,
		Text:    norm,
		Lines:   lines,
		Runes:   runes,
	}
}

// ComposePromptWithSnippets 将输入框草稿与已折叠粘贴片段无损合并为待发送提示词。
func ComposePromptWithSnippets(draft string, snippets []PastedSnippet) string {
	trimmed := strings.TrimSpace(draft)
	if len(snippets) == 0 {
		return trimmed
	}
	parts := make([]string, 0, len(snippets)+1)
	if trimmed != "" {
		parts = append(parts, trimmed)
	}
	for _, sn := range snippets {
		if sn.Text != "" {
			parts = append(parts, sn.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}
