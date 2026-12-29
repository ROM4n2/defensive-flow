package controller

import (
	"fmt"
	"strings"
)

const (
	maxReviewSnippetLines = 8
	maxReviewSnippetRunes = 400
)

// DiffReviewComment 表示用户在 Diff 审阅面板暂存的一条行内批注（纯值类型）。
type DiffReviewComment struct {
	ID           string
	Path         string
	StartLine    int
	EndLine      int
	CandidateSHA string
	Snippet      string
	Comment      string
}

// AddDiffReviewComment 向暂存队列追加一条非空批注，并对代码片段执行行数与字符上限裁剪。
func AddDiffReviewComment(list []DiffReviewComment, item DiffReviewComment) []DiffReviewComment {
	text := strings.TrimSpace(item.Comment)
	if text == "" {
		return list
	}
	item.Comment = text
	item.Path = strings.TrimSpace(item.Path)
	item.CandidateSHA = strings.TrimSpace(item.CandidateSHA)
	item.Snippet = truncateReviewSnippet(item.Snippet)
	if item.ID == "" {
		item.ID = fmt.Sprintf("rc-%d-%s", len(list)+1, shortSHA8(item.CandidateSHA))
	}
	out := make([]DiffReviewComment, len(list)+1)
	copy(out, list)
	out[len(list)] = item
	return out
}

// RemoveDiffReviewComment 从暂存队列中按 ID 移除指定批注。
func RemoveDiffReviewComment(list []DiffReviewComment, id string) []DiffReviewComment {
	if len(list) == 0 || id == "" {
		return list
	}
	out := make([]DiffReviewComment, 0, len(list))
	for _, c := range list {
		if c.ID != id {
			out = append(out, c)
		}
	}
	return out
}

// FormatDiffReviewBundle 将暂存的多条 Diff 批注汇总为结构化 Markdown 审阅指令。
func FormatDiffReviewBundle(comments []DiffReviewComment) string {
	if len(comments) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### Diff 行内审阅批注（%d 条）\n", len(comments))
	for i, c := range comments {
		loc := c.Path
		if loc == "" {
			loc = "(未指定文件)"
		}
		if c.StartLine > 0 {
			if c.EndLine > c.StartLine {
				fmt.Fprintf(&b, "\n%d. `%s:L%d-L%d`", i+1, loc, c.StartLine, c.EndLine)
			} else {
				fmt.Fprintf(&b, "\n%d. `%s:L%d`", i+1, loc, c.StartLine)
			}
		} else {
			fmt.Fprintf(&b, "\n%d. `%s`", i+1, loc)
		}
		if sha := shortSHA8(c.CandidateSHA); sha != "" && sha != "no-sha" {
			fmt.Fprintf(&b, "（`%s`）", sha)
		}
		fmt.Fprintf(&b, "\n   - 批注：%s\n", c.Comment)
		if snip := strings.TrimSpace(c.Snippet); snip != "" {
			b.WriteString("   ```\n")
			for _, line := range strings.Split(snip, "\n") {
				fmt.Fprintf(&b, "   %s\n", line)
			}
			b.WriteString("   ```\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func truncateReviewSnippet(raw string) string {
	trimmed := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if trimmed == "" {
		return ""
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > maxReviewSnippetLines {
		lines = lines[:maxReviewSnippetLines]
	}
	joined := strings.Join(lines, "\n")
	runes := []rune(joined)
	if len(runes) > maxReviewSnippetRunes {
		joined = string(runes[:maxReviewSnippetRunes]) + "…"
	}
	return joined
}

func shortSHA8(sha string) string {
	s := strings.TrimSpace(sha)
	if s == "" {
		return "no-sha"
	}
	if len(s) > 8 {
		return s[:8]
	}
	return s
}
