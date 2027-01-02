package controller

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// MaxQuoteChars 限制单条引用片段最大字符数（Unicode rune），严禁自动附加整份日志。
	MaxQuoteChars = 1200
	// MaxQuoteLines 限制单条引用片段最大行数。
	MaxQuoteLines = 24
)

// QuoteSource 标识 FLOW-C1 / #11 引用证据来源。
type QuoteSource string

const (
	QuoteSourceDiff     QuoteSource = "diff"
	QuoteSourceFile     QuoteSource = "file"
	QuoteSourceLog      QuoteSource = "log"
	QuoteSourceVerify   QuoteSource = "verify"
	QuoteSourceTerminal QuoteSource = "terminal"
	QuoteSourceSideChat QuoteSource = "side_chat"
)

// EvidenceQuote 描述一条可附着到草稿输入框的有界引用片段（零 I/O 纯值对象）。
type EvidenceQuote struct {
	ID           string
	Source       QuoteSource
	Label        string
	Path         string
	Side         string
	StartLine    int
	EndLine      int
	CandidateSHA string
	Snippet      string
	Truncated    bool
}

// TruncateQuoteSnippet 按行数与字符数双重上限安全截断片段（保持合法 UTF-8）。
func TruncateQuoteSnippet(raw string) (snippet string, truncated bool) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.TrimRight(normalized, "\n")
	if normalized == "" {
		return "", false
	}

	lines := strings.Split(normalized, "\n")
	if len(lines) > MaxQuoteLines {
		lines = lines[:MaxQuoteLines]
		truncated = true
	}
	out := strings.Join(lines, "\n")
	if utf8.RuneCountInString(out) > MaxQuoteChars {
		runes := []rune(out)
		out = string(runes[:MaxQuoteChars])
		truncated = true
	}
	return out, truncated
}

// ShortQuoteSHA 返回适合徽标与引用头展示的短 SHA（最长 8 位）。
func ShortQuoteSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

// FormatEvidenceQuote 生成注入草稿的 Markdown 引用块，严格有界并保留截断与候选 SHA 标记。
func FormatEvidenceQuote(q EvidenceQuote) string {
	snippet, wasTruncated := TruncateQuoteSnippet(q.Snippet)
	truncated := q.Truncated || wasTruncated

	var meta []string
	switch q.Source {
	case QuoteSourceDiff:
		meta = append(meta, "Diff")
	case QuoteSourceFile:
		meta = append(meta, "文件")
	case QuoteSourceLog:
		meta = append(meta, "验收日志")
	case QuoteSourceVerify:
		meta = append(meta, "测试输出")
	case QuoteSourceTerminal:
		meta = append(meta, "终端")
	case QuoteSourceSideChat:
		meta = append(meta, "旁聊")
	default:
		meta = append(meta, "证据")
	}
	if strings.TrimSpace(q.Path) != "" {
		meta = append(meta, strings.TrimSpace(q.Path))
	} else if strings.TrimSpace(q.Label) != "" {
		meta = append(meta, strings.TrimSpace(q.Label))
	}
	if q.StartLine > 0 {
		if q.EndLine > q.StartLine {
			meta = append(meta, fmt.Sprintf("L%d-L%d", q.StartLine, q.EndLine))
		} else {
			meta = append(meta, fmt.Sprintf("L%d", q.StartLine))
		}
	}
	if short := ShortQuoteSHA(q.CandidateSHA); short != "" {
		meta = append(meta, "@"+short)
	}

	fence := backtickFence(snippet)
	var b strings.Builder
	b.WriteString("> [引用 ")
	b.WriteString(strings.Join(meta, " · "))
	b.WriteString("]\n")
	b.WriteString(fence)
	b.WriteString("text\n")
	if snippet != "" {
		b.WriteString(snippet)
		b.WriteByte('\n')
	}
	if truncated {
		b.WriteString("…（已截断）\n")
	}
	b.WriteString(fence)
	return b.String()
}

func backtickFence(content string) string {
	maxRun := 2
	cur := 0
	for i := range len(content) {
		if content[i] == '`' {
			cur++
			if cur > maxRun {
				maxRun = cur
			}
		} else {
			cur = 0
		}
	}
	return strings.Repeat("`", maxRun+1)
}

// AppendQuoteToDraft 在保留用户已有草稿内容的前提下追加格式化引用块，不触发发送。
func AppendQuoteToDraft(draft string, q EvidenceQuote) string {
	block := FormatEvidenceQuote(q)
	existing := strings.TrimRight(draft, " \t\r\n")
	if existing == "" {
		return block
	}
	return existing + "\n\n" + block
}

// IsQuoteStale 判断引用绑定的候选 SHA 是否已落后于支流当前权威 candidate_sha（不改写原 SHA）。
func IsQuoteStale(q EvidenceQuote, currentCandidateSHA string) bool {
	orig := strings.TrimSpace(q.CandidateSHA)
	cur := strings.TrimSpace(currentCandidateSHA)
	if orig == "" || cur == "" {
		return false
	}
	return !strings.EqualFold(orig, cur)
}
