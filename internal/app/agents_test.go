package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestAgentManagementCRUDRolesAndPersistence(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)

	svc := NewService()
	cat, err := svc.ListAgents(t.Context())
	if err != nil {
		t.Fatalf("ListAgents failed: %v", err)
	}
	if !cat.AutoDetectedRoles {
		t.Fatalf("expected AutoDetectedRoles=true when agents.json does not exist, got %+v", cat)
	}
	if cat.DefaultRoles.Planner == "" || cat.DefaultRoles.Builder == "" {
		t.Fatalf("unexpected empty auto default roles: %+v", cat.DefaultRoles)
	}
	if len(cat.Agents) < 7 {
		t.Fatalf("expected builtin agents including codebuddy/copilot/claude-acp, got %d", len(cat.Agents))
	}

	// 内置 Agent 禁止覆盖或删除。
	builtinOverride := AgentProfile{
		ID:       "claude-cli",
		Label:    "Hacked",
		Protocol: executor.ProtocolCLI,
		Driver:   "claude",
		Command:  "claude",
		Roles:    []workflow.Role{workflow.RolePlanner},
	}
	if _, err := svc.SaveCustomAgent(t.Context(), builtinOverride); err == nil {
		t.Fatal("expected overriding builtin agent to fail")
	}
	if _, err := svc.DeleteCustomAgent(t.Context(), "claude-cli"); err == nil {
		t.Fatal("expected deleting builtin agent to fail")
	}

	// 新增自定义 ACP Agent。
	customACP := AgentProfile{
		ID:       "custom-acp",
		Label:    "Custom ACP",
		Protocol: executor.ProtocolACP,
		Driver:   "acp",
		Command:  os.Args[0],
		Args:     []string{"acp"},
		Roles:    []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer},
	}
	cat, err = svc.SaveCustomAgent(t.Context(), customACP)
	if err != nil {
		t.Fatalf("SaveCustomAgent failed: %v", err)
	}
	idx := slices.IndexFunc(cat.Agents, func(e AgentEntry) bool { return e.Profile.ID == "custom-acp" })
	if idx < 0 || cat.Agents[idx].Builtin || !cat.Agents[idx].Available {
		t.Fatalf("expected available non-builtin custom-acp entry, got %+v", cat.Agents)
	}

	// 绑定到默认角色后禁止删除。
	cat, err = svc.UpdateDefaultRoles(t.Context(), workflow.RoleBindings{
		Planner:  "custom-acp",
		Builder:  "codex-cli",
		Reviewer: "",
	})
	if err != nil {
		t.Fatalf("UpdateDefaultRoles failed: %v", err)
	}
	if cat.DefaultRoles.Planner != "custom-acp" || cat.DefaultRoles.Reviewer != "" {
		t.Fatalf("unexpected updated roles: %+v", cat.DefaultRoles)
	}
	if _, err := svc.DeleteCustomAgent(t.Context(), "custom-acp"); err == nil {
		t.Fatal("expected deleting bound custom agent to fail")
	}

	// 新建 Service 实例能自动从 agents.json 水合自定义 Agent 与默认角色。
	reloaded := NewService()
	cat2, err := reloaded.ListAgents(t.Context())
	if err != nil {
		t.Fatalf("reloaded ListAgents failed: %v", err)
	}
	if cat2.DefaultRoles.Planner != "custom-acp" {
		t.Fatalf("expected persisted planner=custom-acp, got %+v", cat2.DefaultRoles)
	}
	if !slices.ContainsFunc(cat2.Agents, func(e AgentEntry) bool { return e.Profile.ID == "custom-acp" }) {
		t.Fatalf("expected custom-acp hydrated after reload: %+v", cat2.Agents)
	}

	// 解绑后可更新与删除。
	customACP.Label = "Custom ACP Updated"
	if _, err := reloaded.SaveCustomAgent(t.Context(), customACP); err != nil {
		t.Fatalf("update custom agent failed: %v", err)
	}
	if _, err := reloaded.UpdateDefaultRoles(t.Context(), DefaultRoleBindings()); err != nil {
		t.Fatalf("reset roles failed: %v", err)
	}
	cat3, err := reloaded.DeleteCustomAgent(t.Context(), "custom-acp")
	if err != nil {
		t.Fatalf("DeleteCustomAgent failed: %v", err)
	}
	if slices.ContainsFunc(cat3.Agents, func(e AgentEntry) bool { return e.Profile.ID == "custom-acp" }) {
		t.Fatalf("expected custom-acp deleted, got %+v", cat3.Agents)
	}
}

func TestAgentConfigCorruptJSONRefused(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, agentConfigFileName), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)

	svc := NewService()
	if _, err := svc.ListAgents(t.Context()); err == nil {
		t.Fatal("expected corrupt agents.json error")
	}
	if _, err := svc.UpdateDefaultRoles(t.Context(), DefaultRoleBindings()); err == nil {
		t.Fatal("expected UpdateDefaultRoles to refuse overwriting corrupt agents.json")
	}
}

func TestRefreshAgentsBypassesCache(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)

	reg := executor.NewProfileRegistry(
		executor.AgentProfile{ID: "agy-acp", Label: "AGY", Protocol: executor.ProtocolACP, Driver: "acp", Command: os.Args[0], Roles: []workflow.Role{workflow.RolePlanner}},
	)
	svc := NewServiceWithDeps(Dependencies{Profiles: reg})

	first, err := svc.ListAgents(t.Context())
	if err != nil || len(first.Agents) != 1 || first.Agents[0].Diagnostic == nil {
		t.Fatalf("expected diagnostic in ListAgents, got %+v err=%v", first, err)
	}
	if first.Agents[0].Diagnostic.State != ReadinessFoundUnverified {
		t.Fatalf("expected found_unverified, got %+v", first.Agents[0].Diagnostic)
	}

	refreshed, err := svc.RefreshAgents(t.Context())
	if err != nil || len(refreshed.Agents) != 1 || refreshed.Agents[0].Diagnostic == nil {
		t.Fatalf("expected diagnostic in RefreshAgents, got %+v err=%v", refreshed, err)
	}
	if refreshed.Agents[0].Diagnostic.Metrics.CacheHit {
		t.Fatalf("RefreshAgents must not return cache hit: %+v", refreshed.Agents[0].Diagnostic.Metrics)
	}
}

func TestSmartDefaultRolesAutoDetectAndExplicitPersistence(t *testing.T) {
	allRoles := []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer}

	t.Run("prefers available ACP over CLI without explicit config", func(t *testing.T) {
		cfgDir := filepath.Join(t.TempDir(), "cfg")
		t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)

		reg := executor.NewProfileRegistry(
			executor.AgentProfile{ID: "claude-cli", Label: "Claude CLI", Protocol: executor.ProtocolCLI, Driver: "claude", Command: os.Args[0], Roles: allRoles},
			executor.AgentProfile{ID: "copilot-acp", Label: "Copilot ACP", Protocol: executor.ProtocolACP, Driver: "acp", Command: os.Args[0], Args: []string{"--acp"}, Roles: allRoles},
			executor.AgentProfile{ID: "codebuddy-acp", Label: "CodeBuddy ACP", Protocol: executor.ProtocolACP, Driver: "acp", Command: os.Args[0], Args: []string{"--acp"}, Roles: allRoles},
		)
		svc := NewServiceWithDeps(Dependencies{Profiles: reg})

		cat, err := svc.ListAgents(t.Context())
		if err != nil {
			t.Fatalf("ListAgents failed: %v", err)
		}
		if !cat.AutoDetectedRoles {
			t.Fatalf("expected AutoDetectedRoles=true")
		}
		if cat.DefaultRoles.Planner != "codebuddy-acp" || cat.DefaultRoles.Builder != "codebuddy-acp" {
			t.Fatalf("expected codebuddy-acp selected ahead of copilot-acp and claude-cli, got %+v", cat.DefaultRoles)
		}
		if got := svc.resolveDefaultRoles(nil); got.Planner != "codebuddy-acp" {
			t.Fatalf("resolveDefaultRoles expected codebuddy-acp, got %+v", got)
		}

		// 显式保存后严格保留用户选择，AutoDetectedRoles=false。
		saved, err := svc.UpdateDefaultRoles(t.Context(), workflow.RoleBindings{
			Planner:  "copilot-acp",
			Builder:  "claude-cli",
			Reviewer: "",
		})
		if err != nil {
			t.Fatalf("UpdateDefaultRoles failed: %v", err)
		}
		if saved.AutoDetectedRoles {
			t.Fatalf("expected AutoDetectedRoles=false after explicit save")
		}
		if saved.DefaultRoles.Planner != "copilot-acp" || saved.DefaultRoles.Builder != "claude-cli" || saved.DefaultRoles.Reviewer != "" {
			t.Fatalf("unexpected saved roles: %+v", saved.DefaultRoles)
		}
		if got := svc.resolveDefaultRoles(nil); got.Planner != "copilot-acp" || got.Builder != "claude-cli" {
			t.Fatalf("resolveDefaultRoles must honor explicit config, got %+v", got)
		}
	})

	t.Run("falls back to DefaultRoleBindings when nothing available", func(t *testing.T) {
		cfgDir := filepath.Join(t.TempDir(), "cfg")
		t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)

		reg := executor.NewProfileRegistry(
			executor.AgentProfile{ID: "codebuddy-acp", Label: "CodeBuddy ACP", Protocol: executor.ProtocolACP, Driver: "acp", Command: "definitely-missing-codebuddy-bin-xyz", Roles: allRoles},
		)
		svc := NewServiceWithDeps(Dependencies{Profiles: reg})

		cat, err := svc.ListAgents(t.Context())
		if err != nil {
			t.Fatalf("ListAgents failed: %v", err)
		}
		if !cat.AutoDetectedRoles {
			t.Fatalf("expected AutoDetectedRoles=true")
		}
		if cat.DefaultRoles != DefaultRoleBindings() {
			t.Fatalf("expected fallback %+v, got %+v", DefaultRoleBindings(), cat.DefaultRoles)
		}
	})
}
