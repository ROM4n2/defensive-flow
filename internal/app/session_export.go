package app

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// SessionExportClean 仅导出对话正文与关键交付卡片摘要。
	SessionExportClean = "clean"
	// SessionExportFull 额外包含折叠的思考过程与受控截断的工具调用明细。
	SessionExportFull = "full"

	maxExportToolDetailRunes = 4096
	maxExportFilenameRunes   = 64
)

// ExportSessionMarkdownRequest 描述导出主河道或指定支流对话为脱敏 Markdown 的请求。
type ExportSessionMarkdownRequest struct {
	SessionID string `json:"session_id"`
	LaneID    string `json:"lane_id,omitempty"`
	Format    string `json:"format,omitempty"`
}

// ExportSessionMarkdownResult 返回生成后的建议文件名与脱敏 Markdown 正文。
type ExportSessionMarkdownResult struct {
	Filename     string `json:"filename"`
	Title        string `json:"title"`
	Format       string `json:"format"`
	Markdown     string `json:"markdown"`
	MessageCount int    `json:"message_count"`
}

func normalizeExportFormat(format string) string {
	if strings.EqualFold(strings.TrimSpace(format), SessionExportFull) {
		return SessionExportFull
	}
	return SessionExportClean
}

// BuildSessionMarkdown 将会话或支流视图渲染为脱敏 Markdown（纯函数，复用 redactHostPaths 与 RedactSensitiveText）。
func BuildSessionMarkdown(sv SessionView, tv *TributaryView, format string) ExportSessionMarkdownResult {
	mode := normalizeExportFormat(format)
	title := strings.TrimSpace(sv.Session.Title)
	if title == "" {
		title = defaultSessionTitle
	}
	profile := strings.TrimSpace(sv.Session.ProfileID)
	laneLabel := "主河道"
	branch := strings.TrimSpace(sv.Session.WorktreeBranch)
	sha := strings.TrimSpace(sv.Session.LatestCommitSHA)
	messages := sv.Messages
	fallbackID := sv.Session.ID

	if tv != nil {
		tribTitle := strings.TrimSpace(tv.Tributary.Title)
		if tribTitle == "" {
			tribTitle = tv.Tributary.ID
		}
		title = title + " · 支流：" + tribTitle
		laneLabel = "支流 · " + tribTitle
		if p := strings.TrimSpace(tv.Tributary.WorkerProfile); p != "" {
			profile = p
		}
		if b := strings.TrimSpace(tv.Tributary.WorktreeBranch); b != "" {
			branch = b
		}
		if s := strings.TrimSpace(tv.Tributary.LatestCommitSHA); s != "" {
			sha = s
		}
		messages = tv.Messages
		if tv.Tributary.ID != "" {
			fallbackID = tv.Tributary.ID
		}
	}

	safeTitle := sanitizeExportText(title)
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", safeTitle)
	if repo := strings.TrimSpace(sv.Session.RepoName); repo != "" {
		fmt.Fprintf(&b, "- 仓库：`%s`\n", sanitizeExportText(repo))
	}
	fmt.Fprintf(&b, "- 泳道：%s\n", sanitizeExportText(laneLabel))
	if profile != "" {
		fmt.Fprintf(&b, "- Agent：`%s`\n", sanitizeExportText(profile))
	}
	if branch != "" {
		fmt.Fprintf(&b, "- 分支：`%s`\n", sanitizeExportText(branch))
	}
	if sha != "" {
		shortSHA := sha
		if len(shortSHA) > 8 {
			shortSHA = shortSHA[:8]
		}
		fmt.Fprintf(&b, "- 候选提交：`%s`\n", shortSHA)
	}
	fmt.Fprintf(&b, "- 消息数：%d\n", len(messages))
	fmt.Fprintf(&b, "- 导出模式：`%s`（已脱敏宿主机路径与常见密钥）\n", mode)

	for _, m := range messages {
		b.WriteString("\n---\n\n")
		role := "用户"
		if m.Sender != "user" {
			role = strings.TrimSpace(m.ProfileID)
			if role == "" {
				role = profile
			}
			if role == "" {
				role = "助手"
			}
		}
		statusBadge := ""
		switch m.Status {
		case "error":
			statusBadge = " [出错]"
		case "cancelled":
			statusBadge = " [已取消]"
		}
		fmt.Fprintf(&b, "## %s%s\n\n", sanitizeExportText(role), statusBadge)

		if len(m.Attachments) > 0 {
			names := make([]string, 0, len(m.Attachments))
			for _, att := range m.Attachments {
				names = append(names, sanitizeExportText(att.Name))
			}
			fmt.Fprintf(&b, "> 附件：%s\n\n", strings.Join(names, "、"))
		}

		if mode == SessionExportFull && strings.TrimSpace(m.Thinking) != "" {
			b.WriteString("<details><summary>思考过程</summary>\n\n")
			b.WriteString(sanitizeExportText(strings.TrimSpace(m.Thinking)))
			b.WriteString("\n\n</details>\n\n")
		}

		if mode == SessionExportFull && len(m.Tools) > 0 {
			fmt.Fprintf(&b, "<details><summary>执行过程（%d 项工具调用）</summary>\n\n", len(m.Tools))
			for _, tool := range m.Tools {
				label := strings.TrimSpace(tool.Title)
				if label == "" {
					label = strings.TrimSpace(tool.Kind)
				}
				fmt.Fprintf(&b, "- **%s**", sanitizeExportText(label))
				if st := strings.TrimSpace(tool.Status); st != "" {
					fmt.Fprintf(&b, "（`%s`）", sanitizeExportText(st))
				}
				if p := strings.TrimSpace(tool.Path); p != "" {
					fmt.Fprintf(&b, " · `%s`", sanitizeExportText(p))
				}
				b.WriteByte('\n')
				if sum := strings.TrimSpace(tool.Summary); sum != "" {
					fmt.Fprintf(&b, "  - 摘要：%s\n", truncateRunesExport(sanitizeExportText(sum), 300))
				}
				if det := strings.TrimSpace(tool.Detail); det != "" {
					fmt.Fprintf(&b, "\n```text\n%s\n```\n", truncateRunesExport(sanitizeExportText(det), maxExportToolDetailRunes))
				}
			}
			b.WriteString("\n</details>\n\n")
		}

		if content := strings.TrimSpace(m.Content); content != "" {
			b.WriteString(sanitizeExportText(content))
			b.WriteByte('\n')
		}
		if errText := strings.TrimSpace(m.Error); errText != "" {
			fmt.Fprintf(&b, "\n> 错误：%s\n", sanitizeExportText(errText))
		}
		if m.Compaction != nil {
			fmt.Fprintf(&b, "\n> **上下文压缩** `%s`", sanitizeExportText(string(m.Compaction.Outcome)))
			if m.Compaction.AuthoritativeStatePreserved {
				b.WriteString("（权威状态已保留）")
			}
			if r := strings.TrimSpace(m.Compaction.Reason); r != "" {
				fmt.Fprintf(&b, "：%s", sanitizeExportText(r))
			}
			b.WriteByte('\n')
			if m.Compaction.DeniedWrites > 0 {
				fmt.Fprintf(&b, "> 压缩期拦截写入：%d 次\n", m.Compaction.DeniedWrites)
			}
			if m.Compaction.WorktreeDrifted {
				b.WriteString("> 警告：工作树出现漂移（需人工核对）\n")
			}
			if mode == SessionExportFull && strings.TrimSpace(m.Compaction.Summary) != "" {
				b.WriteString("\n<details><summary>压缩摘要（仅作可观测参考）</summary>\n\n")
				b.WriteString(truncateRunesExport(sanitizeExportText(strings.TrimSpace(m.Compaction.Summary)), maxExportToolDetailRunes))
				b.WriteString("\n\n</details>\n")
			}
		}
		if m.Confluence != nil {
			b.WriteString("\n> **汇流卡片**")
			if m.Confluence.Tier != "" {
				fmt.Fprintf(&b, " `%s`", sanitizeExportText(m.Confluence.Tier))
			}
			if r := strings.TrimSpace(m.Confluence.Reason); r != "" {
				fmt.Fprintf(&b, "：%s", sanitizeExportText(r))
			}
			b.WriteByte('\n')
			if s := strings.TrimSpace(m.Confluence.SystemicSuggestion); s != "" {
				fmt.Fprintf(&b, "> 体系建议：%s\n", sanitizeExportText(s))
			}
		}
		if m.VerifyResult != nil {
			status := "失败"
			if m.VerifyResult.Passed {
				status = "通过"
			}
			fmt.Fprintf(&b, "\n> **验证结果**：%s（exit %d）\n", status, m.VerifyResult.ExitCode)
		}
		if m.WorkerResult != nil && strings.TrimSpace(m.WorkerResult.Brief) != "" {
			fmt.Fprintf(&b, "\n> **支流派工**（`%s`）：%s\n", sanitizeExportText(m.WorkerResult.ProfileID), truncateRunesExport(sanitizeExportText(m.WorkerResult.Brief), 240))
		}
	}

	return ExportSessionMarkdownResult{
		Filename:     sanitizeExportFilename(safeTitle, fallbackID, mode),
		Title:        safeTitle,
		Format:       mode,
		Markdown:     b.String(),
		MessageCount: len(messages),
	}
}

// ExportSessionMarkdown 读取指定会话或支流并生成脱敏 Markdown 导出结果。
func (s *Service) ExportSessionMarkdown(req ExportSessionMarkdownRequest) (ExportSessionMarkdownResult, error) {
	sv, err := s.InspectSession(strings.TrimSpace(req.SessionID))
	if err != nil {
		return ExportSessionMarkdownResult{}, err
	}
	var tv *TributaryView
	if lane := strings.TrimSpace(req.LaneID); lane != "" && lane != "main" {
		loaded, terr := s.InspectTributary(sv.Session.ID, lane)
		if terr != nil {
			return ExportSessionMarkdownResult{}, terr
		}
		tv = &loaded
	}
	return BuildSessionMarkdown(sv, tv, req.Format), nil
}

func sanitizeExportText(raw string) string {
	return redactHostPaths(RedactSensitiveText(raw))
}

func truncateRunesExport(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	return string([]rune(s)[:maxRunes]) + "\n…（已截断）"
}

func sanitizeExportFilename(title, fallbackID, mode string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.TrimSpace(title) {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) || unicode.IsSpace(r) {
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
			continue
		}
		b.WriteRune(r)
		lastDash = false
	}
	slug := strings.Trim(b.String(), ".-")
	if slug == "" {
		slug = strings.Trim(fallbackID, ".-")
	}
	if slug == "" {
		slug = "session"
	}
	if utf8.RuneCountInString(slug) > maxExportFilenameRunes {
		slug = strings.Trim(string([]rune(slug)[:maxExportFilenameRunes]), ".-")
	}
	suffix := ".md"
	if mode == SessionExportFull {
		suffix = "-full.md"
	}
	return "dfs-flow-" + slug + suffix
}
