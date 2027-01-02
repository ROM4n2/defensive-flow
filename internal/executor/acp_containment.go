package executor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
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

// buildACPMCPServers 按 ACP 能力协商映射 stdio（基线必选）、http 与 sse 端点，并返回被跳过端点的脱敏告警。
func buildACPMCPServers(caps acp.AgentCapabilities, endpoints []MCPServerEndpoint) ([]acp.McpServer, []string) {
	if len(endpoints) == 0 {
		return []acp.McpServer{}, nil
	}
	out := make([]acp.McpServer, 0, len(endpoints))
	var warnings []string
	for _, ep := range endpoints {
		name := strings.TrimSpace(ep.Name)
		if name == "" {
			name = "dfs-flow"
		}
		transport := strings.ToLower(strings.TrimSpace(ep.Transport))
		if transport == "" {
			if strings.TrimSpace(ep.Command) != "" {
				transport = "stdio"
			} else {
				transport = "http"
			}
		}
		switch transport {
		case "stdio":
			cmd := strings.TrimSpace(ep.Command)
			if cmd == "" {
				warnings = append(warnings, fmt.Sprintf("已跳过 MCP %q（stdio 缺少 command）", name))
				continue
			}
			resolved := cmd
			if !filepath.IsAbs(cmd) {
				p, err := proc.CachedLookPath(cmd)
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("已跳过 MCP %q（stdio 命令 %q 未找到: %v）", name, cmd, err))
					continue
				}
				resolved = p
			}
			args := make([]string, len(ep.Args))
			copy(args, ep.Args)
			envVars := sortedACPEnvVars(ep.Env)
			out = append(out, acp.McpServer{
				Stdio: &acp.McpServerStdio{
					Name:    name,
					Command: resolved,
					Args:    args,
					Env:     envVars,
				},
			})
		case "sse":
			if strings.TrimSpace(ep.URL) == "" {
				warnings = append(warnings, fmt.Sprintf("已跳过 MCP %q（sse 缺少 url）", name))
				continue
			}
			if !caps.McpCapabilities.Sse {
				warnings = append(warnings, fmt.Sprintf("已跳过 MCP %q（目标 ACP Agent 未声明 mcpCapabilities.sse）", name))
				continue
			}
			out = append(out, acp.McpServer{
				Sse: &acp.McpServerSseInline{
					Type:    "sse",
					Name:    name,
					Url:     strings.TrimSpace(ep.URL),
					Headers: sortedACPHeaders(ep.Headers),
				},
			})
		default:
			if strings.TrimSpace(ep.URL) == "" {
				warnings = append(warnings, fmt.Sprintf("已跳过 MCP %q（%s 缺少 url）", name, transport))
				continue
			}
			if !caps.McpCapabilities.Http {
				warnings = append(warnings, fmt.Sprintf("已跳过 MCP %q（目标 ACP Agent 未声明 mcpCapabilities.http）", name))
				continue
			}
			out = append(out, acp.McpServer{
				Http: &acp.McpServerHttpInline{
					Type:    "http",
					Name:    name,
					Url:     strings.TrimSpace(ep.URL),
					Headers: sortedACPHeaders(ep.Headers),
				},
			})
		}
	}
	return out, warnings
}

func sortedACPHeaders(headers map[string]string) []acp.HttpHeader {
	out := make([]acp.HttpHeader, 0, len(headers))
	keys := make([]string, 0, len(headers))
	for k := range headers {
		if strings.TrimSpace(k) != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, acp.HttpHeader{Name: k, Value: headers[k]})
	}
	return out
}

func sortedACPEnvVars(env map[string]string) []acp.EnvVariable {
	out := make([]acp.EnvVariable, 0, len(env))
	keys := make([]string, 0, len(env))
	for k := range env {
		if strings.TrimSpace(k) != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, acp.EnvVariable{Name: k, Value: env[k]})
	}
	return out
}

func mcpServersSignature(endpoints []MCPServerEndpoint) string {
	if len(endpoints) == 0 {
		return ""
	}
	parts := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		t := strings.ToLower(strings.TrimSpace(ep.Transport))
		if t == "" {
			if strings.TrimSpace(ep.Command) != "" {
				t = "stdio"
			} else {
				t = "http"
			}
		}
		target := strings.TrimSpace(ep.URL)
		if t == "stdio" {
			target = strings.TrimSpace(ep.Command) + "|" + strings.Join(ep.Args, "\x00")
		}
		hKeys := make([]string, 0, len(ep.Headers))
		for k := range ep.Headers {
			hKeys = append(hKeys, k)
		}
		slices.Sort(hKeys)
		var hBuf strings.Builder
		for _, k := range hKeys {
			hBuf.WriteString(k + ":" + ep.Headers[k] + ",")
		}
		eKeys := make([]string, 0, len(ep.Env))
		for k := range ep.Env {
			eKeys = append(eKeys, k)
		}
		slices.Sort(eKeys)
		var eBuf strings.Builder
		for _, k := range eKeys {
			eBuf.WriteString(k + "=" + ep.Env[k] + ",")
		}
		parts = append(parts, t+"|"+ep.Name+"|"+target+"|h="+hBuf.String()+"|e="+eBuf.String())
	}
	slices.Sort(parts)
	return strings.Join(parts, ";")
}

type acpSessionSetupResult struct {
	sessionID     acp.SessionId
	configOptions []acp.SessionConfigOption
	modes         *acp.SessionModeState
	resumed       bool
	resumeWarning string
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
	resumeWarning := ""
	if rid != "" {
		attempted := false
		if caps.SessionCapabilities.Resume != nil {
			attempted = true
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
			resumeWarning = fmt.Sprintf("未能通过 session/resume 恢复外部会话 %s（%v）", rid, err)
		}
		if caps.LoadSession {
			attempted = true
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
			resumeWarning = fmt.Sprintf("未能通过 session/load 恢复外部会话 %s（%v）", rid, err)
		}
		if !attempted {
			resumeWarning = fmt.Sprintf("目标 ACP Agent 未声明 session/resume 或 session/load 能力，已为 %s 回退新建会话", rid)
		} else {
			resumeWarning += "，已回退新建会话"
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
		resumeWarning: resumeWarning,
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
