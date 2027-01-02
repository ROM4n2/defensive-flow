package app

import (
	"errors"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func validateExternalMCPServers(list []workflow.ExternalMCPServer) error {
	seen := make(map[string]bool, len(list))
	for _, srv := range list {
		if err := workflow.ValidateExternalMCPServer(srv); err != nil {
			return appErr("input", "外部 MCP 配置无效", err.Error(), srv.Name, false)
		}
		key := strings.ToLower(strings.TrimSpace(srv.Name))
		if seen[key] {
			return appErr("input", "外部 MCP 服务器名称重复", srv.Name, "", false)
		}
		seen[key] = true
	}
	return nil
}

// resolveSessionExternalMCPs 返回适用于指定仓库的已启用外部 MCP 透传端点（不改动外部 Agent 全局配置）。
func (s *Service) resolveSessionExternalMCPs(repo string) []executor.MCPServerEndpoint {
	if s == nil || s.indexStore == nil {
		return nil
	}
	idx, err := s.indexStore.Load()
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.RecordDiagEvent(DiagLogEntry{
				Source:  "mcp",
				Level:   "warn",
				Op:      "resolve_external_mcps",
				OK:      false,
				Code:    "evidence",
				Message: "读取外部 MCP 配置失败，已跳过外部透传",
				Detail:  err.Error(),
				Meta:    map[string]string{"repo": repo},
			})
		}
		return nil
	}
	if len(idx.ExternalMCPServers) == 0 {
		return nil
	}
	repoKey := normalizeCatalogPath(repo)
	var out []executor.MCPServerEndpoint
	for _, srv := range idx.ExternalMCPServers {
		if !srv.IsEnabled() {
			continue
		}
		if scope := strings.TrimSpace(srv.RepoScope); scope != "" {
			if repoKey == "" || normalizeCatalogPath(scope) != repoKey {
				continue
			}
		}
		ep := executor.MCPServerEndpoint{
			Name:      strings.TrimSpace(srv.Name),
			Transport: strings.ToLower(strings.TrimSpace(srv.Transport)),
			URL:       strings.TrimSpace(srv.URL),
			Command:   strings.TrimSpace(srv.Command),
			Args:      slices.Clone(srv.Args),
		}
		if srv.Headers != nil {
			ep.Headers = maps.Clone(srv.Headers)
		}
		if srv.Env != nil {
			ep.Env = maps.Clone(srv.Env)
		}
		out = append(out, ep)
	}
	return out
}
