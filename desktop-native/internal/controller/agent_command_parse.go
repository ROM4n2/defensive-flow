package controller

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ParsedAgentCommand 描述粘贴启动命令后自动推断出的自定义 Agent 配置草稿。
type ParsedAgentCommand struct {
	ID       string
	Label    string
	Protocol app.Protocol
	Driver   string
	Command  string
	Args     []string
}

// AgentDisplayGroup 将同一工具的 ACP 主通道与兼容 CLI 通道归并展示。
type AgentDisplayGroup struct {
	Key       string
	Title     string
	Primary   app.AgentEntry
	Fallbacks []app.AgentEntry
}

var knownAgentLabels = map[string]string{
	"agy":       "Antigravity",
	"opencode":  "OpenCode",
	"codex":     "Codex",
	"claude":    "Claude Code",
	"codebuddy": "CodeBuddy",
	"copilot":   "GitHub Copilot",
}

var knownToolGroupKeys = map[string]string{
	"agy-acp":          "agy",
	"opencode-acp":     "opencode",
	"codex-acp":        "codex",
	"codex-cli":        "codex",
	"claude-agent-acp": "claude",
	"claude-cli":       "claude",
	"codebuddy-acp":    "codebuddy",
	"copilot-acp":      "copilot",
}

// ParseAgentCommandLine 将用户粘贴的一整条启动命令解析为自定义 Agent 配置。
// 复用 TokenizeArgs 切分命令与参数，自动推断 ID、友好名称与运行模式（标准 ACP / 通用命令行）。
func ParseAgentCommandLine(raw string) (ParsedAgentCommand, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedAgentCommand{}, "请粘贴完整启动命令，例如 npx @scope/agent --acp 或 opencode acp"
	}
	if hasUnclosedQuote(trimmed) {
		return ParsedAgentCommand{}, "命令中存在未闭合的引号，请检查后重试"
	}
	tokens := TokenizeArgs(trimmed)
	if len(tokens) == 0 || strings.TrimSpace(tokens[0]) == "" {
		return ParsedAgentCommand{}, "未能识别启动命令，请确认首个词为可执行程序名或路径"
	}

	cmd := strings.TrimSpace(tokens[0])
	args := tokens[1:]
	isACP := inferACPMode(cmd, args)
	proto := app.Protocol("cli")
	driver := "cli-template"
	if isACP {
		proto = app.Protocol("acp")
		driver = "acp"
	}

	seed := pickNameSeed(cmd, args)
	id := normalizeAgentID(seed, isACP)
	if !workflow.ValidProfileID(id) {
		return ParsedAgentCommand{}, "无法从该命令生成有效 ID，请展开「高级选项」手动填写"
	}
	return ParsedAgentCommand{
		ID:       id,
		Label:    buildFriendlyLabelFromSeed(seed, isACP),
		Protocol: proto,
		Driver:   driver,
		Command:  cmd,
		Args:     args,
	}, ""
}

func hasUnclosedQuote(s string) bool {
	var quote rune
	for _, ch := range s {
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
		}
	}
	return quote != 0
}

func commandBaseName(cmd string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(cmd), `\`, "/")
	base := strings.ToLower(filepath.Base(norm))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		base = strings.TrimSuffix(base, ext)
	}
	return base
}

func inferACPMode(cmd string, args []string) bool {
	base := commandBaseName(cmd)
	if base == "acp" || strings.HasSuffix(base, "-acp") || strings.HasSuffix(base, "_acp") {
		return true
	}
	for _, arg := range args {
		lower := strings.ToLower(strings.TrimSpace(arg))
		if lower == "acp" || lower == "--acp" || lower == "acp-stdio" {
			return true
		}
		if strings.HasSuffix(lower, "/acp") || strings.HasSuffix(lower, "-acp") {
			return true
		}
	}
	return false
}

func isWrapperCommand(base string) bool {
	switch base {
	case "npx", "uvx", "node", "python", "python3", "bunx", "pnpm", "dlx":
		return true
	default:
		return false
	}
}

func pickNameSeed(cmd string, args []string) string {
	base := commandBaseName(cmd)
	if !isWrapperCommand(base) {
		return base
	}
	for _, arg := range args {
		t := strings.TrimSpace(arg)
		if t == "" || strings.HasPrefix(t, "-") {
			continue
		}
		lower := strings.ToLower(t)
		if lower == "acp" || lower == "dlx" || lower == "exec" {
			continue
		}
		t = strings.ReplaceAll(t, `\`, "/")
		if idx := strings.LastIndexByte(t, '/'); idx >= 0 && idx+1 < len(t) {
			t = t[idx+1:]
		}
		for _, ext := range []string{".js", ".mjs", ".cjs", ".py", ".exe"} {
			t = strings.TrimSuffix(t, ext)
		}
		return t
	}
	return base
}

func normalizeAgentID(seed string, isACP bool) string {
	var b strings.Builder
	prevDash := false
	for _, ch := range strings.ToLower(strings.TrimSpace(seed)) {
		isAlnum := (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')
		if isAlnum || ch == '_' {
			b.WriteRune(ch)
			prevDash = false
			continue
		}
		if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	id := strings.Trim(b.String(), "-_")
	if id == "" {
		id = "custom-agent"
	}
	if isACP && !strings.HasSuffix(id, "acp") {
		if len(id) > 59 {
			id = strings.TrimRight(id[:59], "-_")
		}
		id += "-acp"
	}
	if len(id) > 64 {
		id = strings.TrimRight(id[:64], "-_")
	}
	return id
}

func buildFriendlyLabelFromSeed(seed string, isACP bool) string {
	clean := strings.TrimSpace(seed)
	if clean == "" {
		clean = "Custom Agent"
	}
	if name, ok := knownAgentLabels[strings.ToLower(clean)]; ok {
		if isACP {
			return name + " (ACP)"
		}
		return name
	}
	parts := strings.FieldsFunc(clean, func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || unicode.IsSpace(r)
	})
	var out []string
	for _, part := range parts {
		lower := strings.ToLower(part)
		if lower == "acp" {
			continue
		}
		if known, ok := knownAgentLabels[lower]; ok {
			out = append(out, known)
			continue
		}
		runes := []rune(lower)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		out = append(out, string(runes))
	}
	label := strings.Join(out, " ")
	if label == "" {
		label = "Custom Agent"
	}
	if isACP {
		label += " (ACP)"
	}
	return label
}

// GroupAgentEntries 将同一工具的 ACP 与 CLI 通道归并分组，优先展示可用且为 ACP 的主通道。
func GroupAgentEntries(entries []app.AgentEntry) []AgentDisplayGroup {
	order := make([]string, 0, len(entries))
	grouped := make(map[string][]app.AgentEntry, len(entries))
	for _, e := range entries {
		key := e.Profile.ID
		if mapped, ok := knownToolGroupKeys[e.Profile.ID]; ok {
			key = mapped
		}
		if _, seen := grouped[key]; !seen {
			order = append(order, key)
		}
		grouped[key] = append(grouped[key], e)
	}
	out := make([]AgentDisplayGroup, 0, len(order))
	for _, key := range order {
		items := slices.Clone(grouped[key])
		slices.SortStableFunc(items, compareAgentChannelPriority)
		primary := items[0]
		var fallbacks []app.AgentEntry
		if len(items) > 1 {
			fallbacks = items[1:]
		}
		out = append(out, AgentDisplayGroup{
			Key:       key,
			Title:     FriendlyAgentName(primary),
			Primary:   primary,
			Fallbacks: fallbacks,
		})
	}
	return out
}

func compareAgentChannelPriority(a, b app.AgentEntry) int {
	if a.Available != b.Available {
		if a.Available {
			return -1
		}
		return 1
	}
	aACP := a.Profile.Protocol == app.Protocol("acp")
	bACP := b.Profile.Protocol == app.Protocol("acp")
	if aACP != bACP {
		if aACP {
			return -1
		}
		return 1
	}
	return strings.Compare(a.Profile.ID, b.Profile.ID)
}

// FriendlyAgentName 返回去掉协议括号尾注后的简洁显示名称。
func FriendlyAgentName(entry app.AgentEntry) string {
	label := strings.TrimSpace(entry.Profile.Label)
	if label == "" {
		return entry.Profile.ID
	}
	for _, suffix := range []string{" (ACP --pure)", " (ACP)", " CLI"} {
		label = strings.TrimSuffix(label, suffix)
	}
	return strings.TrimSpace(label)
}

// AgentChannelLabel 返回卡片上的通道标注（ACP / 兼容 CLI / CLI）。
func AgentChannelLabel(entry app.AgentEntry, isFallback bool) string {
	if entry.Profile.Protocol == app.Protocol("acp") {
		return "ACP"
	}
	if isFallback {
		return "兼容 CLI"
	}
	return "CLI"
}

// AgentModeLabel 返回面向用户的 Agent 运行模式名称。
func AgentModeLabel(protocol app.Protocol) string {
	if protocol == app.Protocol("acp") {
		return "标准 ACP"
	}
	return "通用命令行"
}

// FriendlyRoleLabel 返回简短中文角色名。
func FriendlyRoleLabel(role workflow.Role) string {
	switch role {
	case workflow.RolePlanner:
		return "规划"
	case workflow.RoleBuilder:
		return "实现"
	case workflow.RoleReviewer:
		return "审查"
	default:
		return string(role)
	}
}

// DefaultAgentDisplayLabel 返回「默认 Agent」下拉框中的友好展示文案。
func DefaultAgentDisplayLabel(entry app.AgentEntry) string {
	name := FriendlyAgentName(entry)
	if entry.Profile.Protocol == app.Protocol("acp") {
		return name + " · ACP"
	}
	return name + " · CLI"
}
