package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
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

	t.Run("sets AutoDetectedACP accurately for ACP vs CLI fallback", func(t *testing.T) {
		cfgDirACP := filepath.Join(t.TempDir(), "cfg-acp")
		t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDirACP)
		regACP := executor.NewProfileRegistry(
			executor.AgentProfile{ID: "agy-acp", Label: "AGY", Protocol: executor.ProtocolACP, Driver: "acp", Command: os.Args[0], Roles: allRoles},
		)
		catACP, err := NewServiceWithDeps(Dependencies{Profiles: regACP}).ListAgents(t.Context())
		if err != nil {
			t.Fatalf("ListAgents ACP failed: %v", err)
		}
		if !catACP.AutoDetectedRoles || !catACP.AutoDetectedACP {
			t.Fatalf("expected AutoDetectedRoles=true and AutoDetectedACP=true, got %+v", catACP)
		}

		cfgDirCLI := filepath.Join(t.TempDir(), "cfg-cli")
		t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDirCLI)
		regCLI := executor.NewProfileRegistry(
			executor.AgentProfile{ID: "claude-cli", Label: "Claude CLI", Protocol: executor.ProtocolCLI, Driver: "claude", Command: os.Args[0], Roles: allRoles},
			executor.AgentProfile{ID: "agy-acp", Label: "AGY", Protocol: executor.ProtocolACP, Driver: "acp", Command: "definitely-missing-agy-xyz", Roles: allRoles},
		)
		catCLI, err := NewServiceWithDeps(Dependencies{Profiles: regCLI}).ListAgents(t.Context())
		if err != nil {
			t.Fatalf("ListAgents CLI failed: %v", err)
		}
		if !catCLI.AutoDetectedRoles || catCLI.AutoDetectedACP {
			t.Fatalf("expected AutoDetectedRoles=true and AutoDetectedACP=false on CLI fallback, got %+v", catCLI)
		}
	})
}

func TestDeleteCustomAgentWithFallbackAndTestConnection(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)
	allRoles := []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer}

	runner := &fakeAgentTestRunner{stdout: "custom-acp 2.0.1\n"}
	svc := NewServiceWithDeps(Dependencies{Proc: runner})

	custom := AgentProfile{
		ID:       "custom-bind",
		Label:    "Custom Bind",
		Protocol: executor.ProtocolACP,
		Driver:   "acp",
		Command:  os.Args[0],
		Args:     []string{"acp"},
		Roles:    allRoles,
	}
	if _, err := svc.SaveCustomAgent(t.Context(), custom); err != nil {
		t.Fatalf("SaveCustomAgent failed: %v", err)
	}
	if _, err := svc.UpdateDefaultRoles(t.Context(), workflow.RoleBindings{
		Planner:  "custom-bind",
		Builder:  "custom-bind",
		Reviewer: "custom-bind",
	}); err != nil {
		t.Fatalf("UpdateDefaultRoles failed: %v", err)
	}

	// 不传 fallbackID 或传自身必须拒绝且返回中文提示。
	if _, err := svc.DeleteCustomAgentWithFallback(t.Context(), "custom-bind", ""); err == nil || !strings.Contains(err.Error(), "仍被默认角色绑定引用") {
		t.Fatalf("expected bound delete rejection, got %v", err)
	}
	if _, err := svc.DeleteCustomAgentWithFallback(t.Context(), "custom-bind", "custom-bind"); err == nil || !strings.Contains(err.Error(), "回退 Agent 不能与要删除的 Agent 相同") {
		t.Fatalf("expected self fallback rejection, got %v", err)
	}

	// 单条测试连接应调用受控 runner 且仅传 --version，返回已就绪状态与版本号。
	runner.reset()
	entry, err := svc.TestAgentConnection(t.Context(), "custom-bind")
	if err != nil {
		t.Fatalf("TestAgentConnection failed: %v", err)
	}
	if !entry.Available || entry.Diagnostic == nil || entry.Diagnostic.State != ReadinessProbedReady || entry.Diagnostic.Version != "custom-acp 2.0.1" {
		t.Fatalf("unexpected TestAgentConnection result: %+v", entry)
	}
	calls, lastArgs := runner.snapshot()
	if calls != 1 || !slices.Equal(lastArgs, []string{"--version"}) {
		t.Fatalf("expected exactly 1 bounded [--version] probe call, got calls=%d args=%v", calls, lastArgs)
	}

	// 传入有效 fallbackID 后原子改绑并删除。
	after, err := svc.DeleteCustomAgentWithFallback(t.Context(), "custom-bind", "codex-cli")
	if err != nil {
		t.Fatalf("DeleteCustomAgentWithFallback failed: %v", err)
	}
	if after.DefaultRoles.Planner != "codex-cli" || after.DefaultRoles.Builder != "codex-cli" || after.DefaultRoles.Reviewer != "codex-cli" {
		t.Fatalf("expected roles rebound to codex-cli, got %+v", after.DefaultRoles)
	}
	if slices.ContainsFunc(after.Agents, func(e AgentEntry) bool { return e.Profile.ID == "custom-bind" }) {
		t.Fatalf("expected custom-bind removed, got %+v", after.Agents)
	}
}

type fakeAgentTestRunner struct {
	mu       sync.Mutex
	calls    int
	lastArgs []string
	stdout   string
}

func (f *fakeAgentTestRunner) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = 0
	f.lastArgs = nil
}

func (f *fakeAgentTestRunner) snapshot() (int, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls, slices.Clone(f.lastArgs)
}

func (f *fakeAgentTestRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	f.mu.Lock()
	f.calls++
	f.lastArgs = slices.Clone(spec.Args)
	out := f.stdout
	f.mu.Unlock()
	if spec.Stdout != nil {
		_, _ = spec.Stdout.Write([]byte(out))
	}
	return proc.Result{Exited: true, ExitCode: 0}, nil
}
