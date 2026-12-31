package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	// MCPTransportStdio 表示本地子进程 stdio MCP 传输（所有 ACP Agent 基线必选支持）。
	MCPTransportStdio = "stdio"
	// MCPTransportHTTP 表示远程或本地 Streamable HTTP MCP 传输。
	MCPTransportHTTP = "http"
	// MCPTransportSSE 表示 SSE MCP 传输。
	MCPTransportSSE = "sse"
)

// ExternalMCPServer 描述按项目或全局透传给 ACP 会话的外部 MCP 服务器配置（零外部 Agent 全局配置污染）。
type ExternalMCPServer struct {
	Name      string            `json:"name"`
	Transport string            `json:"transport"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Enabled   *bool             `json:"enabled,omitempty"`
	RepoScope string            `json:"repo_scope,omitempty"`
}

// IsEnabled 返回该外部 MCP 配置是否启用（未显式设置时默认启用）。
func (s ExternalMCPServer) IsEnabled() bool {
	return s.Enabled == nil || *s.Enabled
}

// ValidateExternalMCPServer 校验单条外部 MCP 配置字段合法性与保留名称限制。
func ValidateExternalMCPServer(s ExternalMCPServer) error {
	name := strings.TrimSpace(s.Name)
	if name == "" {
		return fmt.Errorf("external mcp server name must not be empty")
	}
	if strings.EqualFold(name, "dfs-flow") {
		return fmt.Errorf("external mcp server name %q is reserved", name)
	}
	transport := strings.ToLower(strings.TrimSpace(s.Transport))
	switch transport {
	case MCPTransportStdio:
		if strings.TrimSpace(s.Command) == "" {
			return fmt.Errorf("external mcp server %q: stdio command must not be empty", name)
		}
	case MCPTransportHTTP, MCPTransportSSE:
		rawURL := strings.TrimSpace(s.URL)
		if rawURL == "" {
			return fmt.Errorf("external mcp server %q: %s url must not be empty", name, transport)
		}
		if !isValidHTTPURL(rawURL) {
			return fmt.Errorf("external mcp server %q: url must be a valid http(s) URL", name)
		}
	default:
		return fmt.Errorf("external mcp server %q: invalid transport %q (want stdio, http, or sse)", name, s.Transport)
	}
	return nil
}

func isValidHTTPURL(raw string) bool {
	if strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	var rest string
	switch {
	case strings.HasPrefix(raw, "http://"):
		rest = raw[len("http://"):]
	case strings.HasPrefix(raw, "https://"):
		rest = raw[len("https://"):]
	default:
		return false
	}
	if rest == "" {
		return false
	}
	host := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host = rest[:i]
	}
	return strings.TrimSpace(host) != ""
}

// CloneExternalMCPServers 返回外部 MCP 配置切片的深拷贝。
func CloneExternalMCPServers(in []ExternalMCPServer) []ExternalMCPServer {
	if len(in) == 0 {
		return nil
	}
	out := make([]ExternalMCPServer, len(in))
	for i, s := range in {
		cp := s
		cp.Args = slices.Clone(s.Args)
		if s.Env != nil {
			cp.Env = maps.Clone(s.Env)
		}
		if s.Headers != nil {
			cp.Headers = maps.Clone(s.Headers)
		}
		if s.Enabled != nil {
			b := *s.Enabled
			cp.Enabled = &b
		}
		out[i] = cp
	}
	return out
}
