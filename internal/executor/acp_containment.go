package executor

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	acp "github.com/coder/acp-go-sdk"
)

// readOnlyModePriority 定义协调者只读模式自动协商优先级。
var readOnlyModePriority = []string{"plan", "ask", "architect", "read-only", "readonly"}

const openCodeReadOnlyConfigJSON = `{"permission":{"edit":"deny","task":"deny","bash":{"*":"deny","git status*":"allow","git diff*":"allow","git log*":"allow","git branch*":"allow","git show*":"allow","git rev-parse*":"allow","ls*":"allow","rg *":"allow","find *":"allow","cat *":"allow","head *":"allow","tail *":"allow","wc *":"allow"}}}`

// buildACPSessionEnv 为特定只读 ACP 后端构造进程级零落盘环境约束，不修改磁盘配置文件。
func buildACPSessionEnv(profile AgentProfile, perm PermissionMode) ([]string, string) {
	return buildACPSessionEnvForMode(profile, perm, false)
}

func buildACPSessionEnvForMode(profile AgentProfile, perm PermissionMode, strict bool) ([]string, string) {
	extra := profile.Env
	sandbox := ""
	if perm == PermReadOnly && isOpenCodeProfile(profile) {
		// 严格模式强制在进程内存中注入只读策略，防止宿主空值/大小写变量绕过。
		if strict {
			merged := make(map[string]string, len(extra)+1)
			for k, v := range extra {
				if !strings.EqualFold(k, "OPENCODE_CONFIG_CONTENT") {
					merged[k] = v
				}
			}
			merged["OPENCODE_CONFIG_CONTENT"] = openCodeReadOnlyConfigJSON
			extra = merged
			sandbox = "opencode-perm-policy"
		} else if _, hasCustom := extra["OPENCODE_CONFIG_CONTENT"]; !hasCustom {
			if _, hasHost := os.LookupEnv("OPENCODE_CONFIG_CONTENT"); !hasHost {
				merged := make(map[string]string, len(extra)+1)
				for k, v := range extra {
					merged[k] = v
				}
				merged["OPENCODE_CONFIG_CONTENT"] = openCodeReadOnlyConfigJSON
				extra = merged
				sandbox = "opencode-perm-policy"
			}
		}
	}
	return filterProfileEnv(profile, extra, strict), sandbox
}

func isOpenCodeProfile(profile AgentProfile) bool {
	s := strings.ToLower(profile.ID + " " + profile.Command)
	return strings.Contains(s, "opencode")
}

// buildACPMCPServers 仅在 Agent 明确声明 mcpCapabilities.http 时映射临时 HTTP MCP 端点。
func buildACPMCPServers(caps acp.AgentCapabilities, endpoints []MCPServerEndpoint) []acp.McpServer {
	if len(endpoints) == 0 || !caps.McpCapabilities.Http {
		return []acp.McpServer{}
	}
	out := make([]acp.McpServer, 0, len(endpoints))
	for _, ep := range endpoints {
		if strings.TrimSpace(ep.URL) == "" {
			continue
		}
		name := strings.TrimSpace(ep.Name)
		if name == "" {
			name = "dfs-flow"
		}
		headers := make([]acp.HttpHeader, 0, len(ep.Headers))
		for k, v := range ep.Headers {
			if strings.TrimSpace(k) != "" {
				headers = append(headers, acp.HttpHeader{Name: k, Value: v})
			}
		}
		out = append(out, acp.McpServer{
			Http: &acp.McpServerHttpInline{
				Type:    "http",
				Name:    name,
				Url:     ep.URL,
				Headers: headers,
			},
		})
	}
	return out
}

func mcpServersSignature(endpoints []MCPServerEndpoint) string {
	if len(endpoints) == 0 {
		return ""
	}
	parts := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		parts = append(parts, ep.Name+"="+ep.URL)
	}
	slices.Sort(parts)
	return strings.Join(parts, ";")
}

type acpSessionSetupResult struct {
	sessionID     acp.SessionId
	configOptions []acp.SessionConfigOption
	modes         *acp.SessionModeState
	resumed       bool
}

// openOrResumeACPSession 在 Agent 支持且传入 ResumeID 时优先尝试 Resume/Load，失败后透明回退至 NewSession。
func openOrResumeACPSession(
	ctx context.Context,
	conn *acp.ClientSideConnection,
	caps acp.AgentCapabilities,
	absWork string,
	resumeID string,
	mcpServers []acp.McpServer,
) (acpSessionSetupResult, error) {
	rid := strings.TrimSpace(resumeID)
	if rid != "" {
		if caps.SessionCapabilities.Resume != nil {
			resp, err := conn.ResumeSession(ctx, acp.ResumeSessionRequest{
				SessionId:  acp.SessionId(rid),
				Cwd:        absWork,
				McpServers: mcpServers,
			})
			if err == nil {
				return acpSessionSetupResult{
					sessionID:     acp.SessionId(rid),
					configOptions: resp.ConfigOptions,
					modes:         resp.Modes,
					resumed:       true,
				}, nil
			}
		} else if caps.LoadSession {
			resp, err := conn.LoadSession(ctx, acp.LoadSessionRequest{
				SessionId:  acp.SessionId(rid),
				Cwd:        absWork,
				McpServers: mcpServers,
			})
			if err == nil {
				return acpSessionSetupResult{
					sessionID:     acp.SessionId(rid),
					configOptions: resp.ConfigOptions,
					modes:         resp.Modes,
					resumed:       true,
				}, nil
			}
		}
	}
	resp, err := conn.NewSession(ctx, acp.NewSessionRequest{
		Cwd:        absWork,
		McpServers: mcpServers,
	})
	if err != nil {
		return acpSessionSetupResult{}, err
	}
	return acpSessionSetupResult{
		sessionID:     resp.SessionId,
		configOptions: resp.ConfigOptions,
		modes:         resp.Modes,
	}, nil
}

// applyACPReadOnlyMode 在 PermReadOnly 下优先保留工具级权限策略（避免内建 Plan Mode
// 死锁宿主 MCP 派工工具 dispatch_tributary 或派生不可见的探索子代理），仅在无 env 策略
// 且无 MCP 挂载时才回退切换至 plan / ask / architect 等只读模式。
func applyACPReadOnlyMode(
	ctx context.Context,
	conn *acp.ClientSideConnection,
	setup acpSessionSetupResult,
	caps acp.AgentCapabilities,
	envSandbox string,
	mcpAttached bool,
) *RuntimeContainmentInfo {
	info := &RuntimeContainmentInfo{
		Sandbox:         envSandbox,
		ResumeSupported: caps.SessionCapabilities.Resume != nil || caps.LoadSession,
		MCPAttached:     mcpAttached,
	}

	if envSandbox != "" {
		info.Mode = "tool-policy"
		return info
	}
	if mcpAttached {
		info.Mode = "acp-policy"
		info.Sandbox = "acp-request-permission"
		return info
	}

	if sel, targetVal, ok := findReadOnlyConfigOption(setup.configOptions); ok {
		if string(sel.CurrentValue) == targetVal {
			info.Mode = targetVal
			if info.Sandbox == "" {
				info.Sandbox = "acp-" + targetVal
			}
			return info
		}
		_, err := conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
			ValueId: &acp.SetSessionConfigOptionValueId{
				SessionId: setup.sessionID,
				ConfigId:  sel.Id,
				Value:     acp.SessionConfigValueId(targetVal),
			},
		})
		if err != nil {
			info.Warnings = append(info.Warnings, fmt.Sprintf("切换只读模式 %s 失败: %v", targetVal, err))
			info.Mode = string(sel.CurrentValue)
			return info
		}
		info.Mode = targetVal
		if info.Sandbox == "" {
			info.Sandbox = "acp-" + targetVal
		}
		return info
	}

	if targetMode, curMode, ok := findReadOnlyLegacyMode(setup.modes); ok {
		if curMode == targetMode {
			info.Mode = targetMode
			if info.Sandbox == "" {
				info.Sandbox = "acp-" + targetMode
			}
			return info
		}
		_, err := conn.SetSessionMode(ctx, acp.SetSessionModeRequest{
			SessionId: setup.sessionID,
			ModeId:    acp.SessionModeId(targetMode),
		})
		if err != nil {
			info.Warnings = append(info.Warnings, fmt.Sprintf("切换只读模式 %s 失败: %v", targetMode, err))
			info.Mode = curMode
			return info
		}
		info.Mode = targetMode
		if info.Sandbox == "" {
			info.Sandbox = "acp-" + targetMode
		}
		return info
	}

	if info.Sandbox == "" {
		info.Warnings = append(info.Warnings, "当前 ACP Agent 未声明只读/plan 模式，仅依赖协议权限与脏区守卫")
	}
	return info
}

func findReadOnlyConfigOption(opts []acp.SessionConfigOption) (*acp.SessionConfigOptionSelect, string, bool) {
	for _, opt := range opts {
		if opt.Select == nil {
			continue
		}
		sel := opt.Select
		isMode := string(sel.Id) == "mode"
		if !isMode && sel.Category != nil && string(*sel.Category) == "mode" {
			isMode = true
		}
		if !isMode {
			continue
		}
		values := collectSelectValues(sel.Options)
		for _, want := range readOnlyModePriority {
			for _, got := range values {
				if strings.EqualFold(got, want) {
					return sel, got, true
				}
			}
		}
	}
	return nil, "", false
}

func collectSelectValues(options acp.SessionConfigSelectOptions) []string {
	var out []string
	if options.Ungrouped != nil {
		for _, item := range *options.Ungrouped {
			out = append(out, string(item.Value))
		}
	}
	if options.Grouped != nil {
		for _, grp := range *options.Grouped {
			for _, item := range grp.Options {
				out = append(out, string(item.Value))
			}
		}
	}
	return out
}

func findReadOnlyLegacyMode(modes *acp.SessionModeState) (target, current string, ok bool) {
	if modes == nil || len(modes.AvailableModes) == 0 {
		return "", "", false
	}
	current = string(modes.CurrentModeId)
	for _, want := range readOnlyModePriority {
		for _, m := range modes.AvailableModes {
			if strings.EqualFold(string(m.Id), want) {
				return string(m.Id), current, true
			}
		}
	}
	return "", current, false
}

func cloneContainmentInfo(src *RuntimeContainmentInfo) *RuntimeContainmentInfo {
	if src == nil {
		return nil
	}
	cp := *src
	if len(src.Warnings) > 0 {
		cp.Warnings = slices.Clone(src.Warnings)
	}
	return &cp
}
