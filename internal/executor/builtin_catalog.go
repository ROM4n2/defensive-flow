package executor

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// DefaultProfiles 返回内置默认异构 AgentProfile 列表（按 ACP Registry 标准收录 ACP 与 CLI 通道）。
func DefaultProfiles() []AgentProfile {
	allRoles := []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer}
	return []AgentProfile{
		{
			ID:       "agy-acp",
			Label:    "Antigravity (ACP)",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "agy",
			Args:     []string{"acp"},
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "opencode-acp",
			Label:    "OpenCode (ACP)",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "opencode",
			Args:     []string{"acp", "--pure"},
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "codex-acp",
			Label:    "Codex (ACP)",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "codex-acp",
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "codebuddy-acp",
			Label:    "CodeBuddy Code (ACP)",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "codebuddy",
			Args:     []string{"--acp"},
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "copilot-acp",
			Label:    "GitHub Copilot (ACP)",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "copilot",
			Args:     []string{"--acp"},
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "claude-agent-acp",
			Label:    "Claude Code (ACP)",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "claude-agent-acp",
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "codex-cli",
			Label:    "Codex CLI",
			Protocol: ProtocolCLI,
			Driver:   "codex",
			Command:  "codex",
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "claude-cli",
			Label:    "Claude Code CLI",
			Protocol: ProtocolCLI,
			Driver:   "claude",
			Command:  "claude",
			Roles:    slices.Clone(allRoles),
		},
	}
}

// PreferredDefaultProfileIDs 返回无显式角色配置时的智能默认优先级（ACP 优先于 CLI）。
func PreferredDefaultProfileIDs() []string {
	return []string{
		"agy-acp",
		"opencode-acp",
		"codex-acp",
		"codebuddy-acp",
		"copilot-acp",
		"claude-agent-acp",
		"claude-cli",
		"codex-cli",
	}
}

// BuiltinInstallHint 返回内置 Agent 的静态只读安装命令提示与官方仓库链接（绝不自动下载）。
// 未确认具体包名的条目仅返回已核实的链接或留空 cmdHint，避免误导用户。
func BuiltinInstallHint(profileID string) (cmdHint, docsURL string) {
	switch strings.TrimSpace(profileID) {
	case "codex-acp":
		return "npm i -g @agentclientprotocol/codex-acp", "https://github.com/agentclientprotocol/codex-acp"
	case "claude-agent-acp":
		return "", "https://github.com/agentclientprotocol/claude-agent-acp"
	case "opencode-acp":
		return "", "https://github.com/anomalyco/opencode"
	case "codex-cli":
		return "", "https://github.com/openai/codex"
	case "claude-cli":
		return "", "https://github.com/anthropics/claude-code"
	default:
		return "", ""
	}
}

// IsCopilotProfile 判断 Profile 是否指向 GitHub Copilot CLI ACP 适配器。
func IsCopilotProfile(p AgentProfile) bool {
	if p.ID == "copilot-acp" {
		return true
	}
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(strings.TrimSpace(p.Command), `\`, "/")))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		base = strings.TrimSuffix(base, ext)
	}
	return base == "copilot"
}

func buildACPClientCapabilities(p AgentProfile, perm PermissionMode) acp.ClientCapabilities {
	caps := acp.ClientCapabilities{
		Fs: acp.FileSystemCapabilities{
			ReadTextFile:  true,
			WriteTextFile: perm == PermWorktreeWrite || perm == PermNativeShell,
		},
		Session: &acp.ClientSessionCapabilities{
			Compaction: &acp.CompactionCapabilities{},
		},
		Terminal: false,
	}
	if IsCopilotProfile(p) {
		caps.Meta = acp.Meta{
			"github.com/copilot": json.RawMessage(`{"interactive":true}`),
		}
	}
	return caps
}
