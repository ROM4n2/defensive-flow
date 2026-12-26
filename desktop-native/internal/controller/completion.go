package controller

import (
	"regexp"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// CompletionKind 标识输入框补全弹层的触发类型。
type CompletionKind string

const (
	// CompletionSlash 表示 / 开头的斜杠命令补全。
	CompletionSlash CompletionKind = "slash"
	// CompletionMention 表示主河道 @ 开头的支流引用补全。
	CompletionMention CompletionKind = "mention"
)

// CompletionItem 表示单条补全候选项。
type CompletionItem struct {
	ID          string
	Label       string
	Description string
	Command     string
	TributaryID string
}

// CompletionMenu 表示当前草稿命中的补全候选集合。
type CompletionMenu struct {
	Kind  CompletionKind
	Items []CompletionItem
}

var (
	mentionPattern = regexp.MustCompile(`(?:^|\s)@([^\s]*)$`)
	mentionReplace = regexp.MustCompile(`@([^\s]*)$`)

	slashCommands = []CompletionItem{
		{ID: "branch", Label: "/branch", Description: "开启并行隔离支流（不阻塞主河道）", Command: "/branch"},
		{ID: "verify", Label: "/verify", Description: "在当前支流运行验证命令", Command: "/verify"},
		{ID: "clear", Label: "/clear", Description: "清空当前输入框", Command: "/clear"},
	}
)

// ResolveCompletion 为主河道与支流输入框计算 / 指令与 @ 支流补全候选（纯函数）。
func ResolveCompletion(mode, draft string, tributaries []app.TributarySummary) *CompletionMenu {
	if strings.HasPrefix(draft, "/") && !strings.ContainsAny(draft, " \t\n\r") {
		q := strings.ToLower(strings.TrimPrefix(draft, "/"))
		var items []CompletionItem
		for _, cmd := range slashCommands {
			name := strings.TrimPrefix(cmd.Command, "/")
			if strings.HasPrefix(name, q) || strings.Contains(strings.ToLower(cmd.Description), q) {
				items = append(items, cmd)
			}
		}
		if len(items) > 0 {
			return &CompletionMenu{Kind: CompletionSlash, Items: items}
		}
		return nil
	}

	if mode != "main" || len(tributaries) == 0 {
		return nil
	}
	match := mentionPattern.FindStringSubmatch(draft)
	if len(match) < 2 {
		return nil
	}
	q := strings.ToLower(match[1])
	var items []CompletionItem
	for _, tr := range tributaries {
		if strings.Contains(strings.ToLower(tr.ID), q) || strings.Contains(strings.ToLower(tr.Title), q) {
			items = append(items, CompletionItem{
				ID:          tr.ID,
				Label:       "@" + tr.ID,
				Description: tr.Title,
				TributaryID: tr.ID,
			})
		}
	}
	if len(items) == 0 {
		return nil
	}
	return &CompletionMenu{Kind: CompletionMention, Items: items}
}

// ApplyMentionCompletion 将草稿末尾的 @ 查询替换为 @<tributaryID> 并保留前文。
func ApplyMentionCompletion(draft, tributaryID string) string {
	return mentionReplace.ReplaceAllString(draft, "@"+tributaryID+" ")
}
