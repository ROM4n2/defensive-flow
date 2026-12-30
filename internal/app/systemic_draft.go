package app

import (
	"fmt"
	"strings"
)

// BuildSanitizedSystemicIssueDraft 基于 L2 汇流卡片中的体系改进建议生成脱敏的 GitHub Issue 草稿。
// 复用 redactHostPaths 去除宿主机绝对路径，严禁自动外写；提交前需由用户人工去重确认。
func BuildSanitizedSystemicIssueDraft(card ConfluenceCard) string {
	title := redactHostPaths(strings.TrimSpace(card.Title))
	if title == "" {
		title = "体系改进建议"
	}
	tier := strings.TrimSpace(card.Tier)
	if tier == "" {
		tier = "L2"
	}
	shortSHA := strings.TrimSpace(card.CommitSHA)
	if len(shortSHA) > 8 {
		shortSHA = shortSHA[:8]
	}

	var b strings.Builder
	fmt.Fprintf(&b, "### 标题建议\n[Systemic] %s\n\n", title)
	b.WriteString("### 来源与上下文（已脱敏）\n")
	fmt.Fprintf(&b, "- 汇流等级：`%s`\n", tier)
	if trib := strings.TrimSpace(card.TributaryID); trib != "" {
		fmt.Fprintf(&b, "- 支流：`%s`\n", redactHostPaths(trib))
	}
	if prof := strings.TrimSpace(card.WorkerProfile); prof != "" {
		fmt.Fprintf(&b, "- Worker：`%s`\n", prof)
	}
	if shortSHA != "" {
		fmt.Fprintf(&b, "- 候选提交：`%s`\n", shortSHA)
	}
	if card.VerifyRan {
		if card.VerifyPassed {
			b.WriteString("- 支流验证：通过\n")
		} else {
			fmt.Fprintf(&b, "- 支流验证：失败（exit %d）\n", card.VerifyExitCode)
		}
	}

	if reason := redactHostPaths(strings.TrimSpace(card.Reason)); reason != "" {
		fmt.Fprintf(&b, "\n### 触发原因\n%s\n", reason)
	}
	if sugg := redactHostPaths(strings.TrimSpace(card.SystemicSuggestion)); sugg != "" {
		fmt.Fprintf(&b, "\n### 体系改进建议\n%s\n", sugg)
	}

	b.WriteString("\n### 提交前检查\n- 请先执行 `gh issue list --state open --search \"<关键词>\"` 去重，并再次确认无敏感路径、秘钥或私有代码片段。\n")
	return b.String()
}
