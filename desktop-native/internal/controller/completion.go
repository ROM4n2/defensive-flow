package controller

import (
	"regexp"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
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
	InputHint   string
	Source      string
	TributaryID string
	FilePath    string
}

const maxMentionFileItems = 12

// ExtractMentionQuery 提取草稿末尾的 @ 查询词；未命中 @ 补全上下文时返回 ("", false)。
func ExtractMentionQuery(draft string) (string, bool) {
	match := mentionPattern.FindStringSubmatch(draft)
	if len(match) < 2 {
		return "", false
	}
	return match[1], true
}

// CompletionMenu 表示当前草稿命中的补全候选集合。
type CompletionMenu struct {
	Kind  CompletionKind
	Items []CompletionItem
}

var (
	mentionPattern = regexp.MustCompile(`(?:^|\s)@([^\s]*)$`)
	mentionReplace = regexp.MustCompile(`@([^\s]*)$`)
	slashPattern   = regexp.MustCompile(`(?:^|[\s\p{Z}])/([^\s]*)$`)
	slashReplace   = regexp.MustCompile(`/([^\s]*)$`)

	slashCommands = []CompletionItem{
		{ID: "branch", Label: "/branch", Description: "开启并行隔离支流（不阻塞主河道）", Command: "/branch", Source: "builtin"},
		{ID: "verify", Label: "/verify", Description: "在当前支流运行验证命令", Command: "/verify", Source: "builtin"},
		{ID: "term", Label: "/term", Description: "在底部终端以可人工接管模式运行交互命令（例：/term gh auth status）", Command: "/term", InputHint: "<command>", Source: "builtin"},
		{ID: "clear", Label: "/clear", Description: "清空当前输入框", Command: "/clear", Source: "builtin"},
		{ID: "btw", Label: "/btw", Description: "在右侧只读旁聊中追问（不污染主会话）", Command: "/btw", InputHint: "<问题>", Source: "builtin"},
	}
)

// ResolveCompletion 为主河道与支流输入框计算 / 指令（内置 + Agent 原生）与 @ 支流补全候选（纯函数）。
func ResolveCompletion(mode, draft string, tributaries []app.TributarySummary, agentCommands ...workflow.SlashCommand) *CompletionMenu {
	return ResolveCompletionWithFiles(mode, draft, tributaries, nil, agentCommands...)
}

// ResolveCompletionWithFiles 计算 / 指令与 @ 补全候选（主河道含支流 + 仓库文件，支流仅含仓库文件）。
func ResolveCompletionWithFiles(mode, draft string, tributaries []app.TributarySummary, files []app.WorkspaceFileEntry, agentCommands ...workflow.SlashCommand) *CompletionMenu {
	if match := slashPattern.FindStringSubmatch(draft); len(match) >= 2 {
		q := strings.TrimSpace(match[1])
		seen := make(map[string]bool, len(slashCommands)+len(agentCommands))
		var items []CompletionItem
		for _, cmd := range slashCommands {
			name := strings.TrimPrefix(cmd.Command, "/")
			if q == "" || strings.HasPrefix(name, strings.ToLower(q)) || FuzzyMatchText(q, cmd.Description) {
				seen[name] = true
				items = append(items, cmd)
			}
		}
		for _, cmd := range agentCommands {
			name := strings.TrimSpace(strings.TrimPrefix(cmd.Name, "/"))
			if name == "" || seen[name] {
				continue
			}
			if q == "" || FuzzyMatchText(q, name+" "+cmd.Description) {
				seen[name] = true
				items = append(items, CompletionItem{
					ID:          "agent:" + name,
					Label:       "/" + name,
					Description: strings.Join(strings.Fields(cmd.Description), " "),
					Command:     "/" + name,
					InputHint:   cmd.InputHint,
					Source:      "agent",
				})
			}
		}
		if len(items) > 0 {
			return &CompletionMenu{Kind: CompletionSlash, Items: items}
		}
		return nil
	}

	match := mentionPattern.FindStringSubmatch(draft)
	if len(match) < 2 {
		return nil
	}
	q := strings.TrimSpace(match[1])
	var items []CompletionItem
	if mode == "main" {
		for _, tr := range tributaries {
			if q == "" || FuzzyMatchText(q, tr.ID+" "+tr.Title) {
				items = append(items, CompletionItem{
					ID:          tr.ID,
					Label:       "@" + tr.ID,
					Description: tr.Title,
					Source:      "tributary",
					TributaryID: tr.ID,
				})
			}
		}
	}
	fileCount := 0
	for _, f := range files {
		if f.IsDir || f.Path == "" {
			continue
		}
		if q != "" && !MatchDiffPath(f.Path, q) && !FuzzyMatchText(q, f.Name) {
			continue
		}
		items = append(items, CompletionItem{
			ID:          "file:" + f.Path,
			Label:       "@" + f.Path,
			Description: "仓库文件",
			Source:      "file",
			FilePath:    f.Path,
		})
		fileCount++
		if fileCount >= maxMentionFileItems {
			break
		}
	}
	if len(items) == 0 {
		return nil
	}
	return &CompletionMenu{Kind: CompletionMention, Items: items}
}

// ParseSideChatSlashCommand 识别 /btw 与别名 /side 指令，返回可选的旁聊问题文本。
func ParseSideChatSlashCommand(input string) (question string, ok bool) {
	trimmed := strings.TrimSpace(input)
	for _, cmd := range []string{"/btw", "/side"} {
		if trimmed == cmd {
			return "", true
		}
		if strings.HasPrefix(trimmed, cmd) {
			rest := trimmed[len(cmd):]
			if rest != "" && (rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n' || rest[0] == '\r') {
				return strings.TrimSpace(rest), true
			}
		}
	}
	return "", false
}

// ApplySlashCompletion 处理斜杠补全选中项：无参内置命令返回 isBuiltin=true，带参 /btw、/term 与 Agent 原生命令替换末尾查询词。
func ApplySlashCompletion(draft string, item CompletionItem) (nextDraft string, isBuiltin bool) {
	if item.ID != "term" && item.ID != "btw" && item.ID != "side" && (item.Source == "builtin" || (item.Source == "" && item.Command != "")) {
		return "", true
	}
	cmd := item.Command
	if cmd == "" {
		cmd = item.Label
	}
	cmd = "/" + strings.TrimPrefix(strings.TrimSpace(cmd), "/")
	if slashPattern.MatchString(draft) {
		return slashReplace.ReplaceAllString(draft, cmd+" "), false
	}
	return cmd + " ", false
}

// ApplyMentionCompletion 将草稿末尾的 @ 查询替换为 @<tributaryID> 并保留前文。
func ApplyMentionCompletion(draft, tributaryID string) string {
	return mentionReplace.ReplaceAllString(draft, "@"+tributaryID+" ")
}

// ApplyFileMentionCompletion 将草稿末尾的 @ 查询替换为 @<filePath> 并保留前文。
func ApplyFileMentionCompletion(draft, filePath string) string {
	if mentionPattern.MatchString(draft) {
		return mentionReplace.ReplaceAllString(draft, "@"+filePath+" ")
	}
	if strings.TrimSpace(draft) == "" {
		return "@" + filePath + " "
	}
	return strings.TrimRight(draft, " ") + " @" + filePath + " "
}
