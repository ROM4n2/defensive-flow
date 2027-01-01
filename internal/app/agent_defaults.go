package app

import (
	"context"
	"slices"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func pickPreferredAvailableProfile(probed []executor.AgentAvailability, role workflow.Role) string {
	byID := make(map[string]executor.AgentAvailability, len(probed))
	for _, item := range probed {
		byID[item.Profile.ID] = item
	}
	for _, id := range executor.PreferredDefaultProfileIDs() {
		if item, ok := byID[id]; ok && item.Available && item.Profile.SupportsRole(role) {
			return id
		}
	}
	for _, item := range probed {
		if item.Available && item.Profile.SupportsRole(role) {
			return item.Profile.ID
		}
	}
	return ""
}

// selectSmartDefaultRoles 在未显式配置默认角色时，按 ACP 优先顺序挑选本机可用的 Profile。
// 若本机未检测到任何可用 Profile，则回退到 DefaultRoleBindings()。
func selectSmartDefaultRoles(probed []executor.AgentAvailability) workflow.RoleBindings {
	fallback := DefaultRoleBindings()
	planner := pickPreferredAvailableProfile(probed, workflow.RolePlanner)
	builder := pickPreferredAvailableProfile(probed, workflow.RoleBuilder)
	reviewer := pickPreferredAvailableProfile(probed, workflow.RoleReviewer)
	if planner == "" {
		planner = fallback.Planner
	}
	if builder == "" {
		builder = fallback.Builder
	}
	if reviewer == "" {
		reviewer = fallback.Reviewer
	}
	return workflow.RoleBindings{
		Planner:  planner,
		Builder:  builder,
		Reviewer: reviewer,
	}
}

func (s *Service) hasExplicitAgentConfig() bool {
	if s.agentStore == nil {
		return false
	}
	cfgPath := s.agentStore.Path()
	if cfgPath == "" {
		return false
	}
	_, err := readRegularFile(cfgPath)
	return err == nil
}

func (s *Service) resolveSmartDefaultRoles(probed []executor.AgentAvailability) workflow.RoleBindings {
	if probed == nil && s.profiles != nil {
		probed = s.profiles.ProbeDetailed(context.Background(), executor.ProbeOptions{
			Runner: s.proc,
			Now:    s.now,
		})
	}
	return selectSmartDefaultRoles(probed)
}

func isAvailableACP(entry AgentEntry) bool {
	return entry.Available && entry.Profile.Protocol == executor.ProtocolACP
}

func sortPreferredAgents(entries []AgentEntry) {
	priority := make(map[string]int)
	for i, id := range executor.PreferredDefaultProfileIDs() {
		priority[id] = i
	}
	slices.SortStableFunc(entries, func(a, b AgentEntry) int {
		pa, oka := priority[a.Profile.ID]
		pb, okb := priority[b.Profile.ID]
		if a.Available != b.Available {
			if a.Available {
				return -1
			}
			return 1
		}
		if isAvailableACP(a) != isAvailableACP(b) {
			if isAvailableACP(a) {
				return -1
			}
			return 1
		}
		if oka && okb && pa != pb {
			return pa - pb
		}
		if oka != okb {
			if oka {
				return -1
			}
			return 1
		}
		if a.Profile.ID < b.Profile.ID {
			return -1
		}
		if a.Profile.ID > b.Profile.ID {
			return 1
		}
		return 0
	})
}
