package main

import (
	"encoding/json"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func seedSelfTestState(st *views.UIState) error {
	var sv app.SessionView
	raw := `{
		"session":{"id":"sess-selftest","repo":"D:/sample/dfs-flow","repo_name":"dfs-flow","title":"Wave M1 自检","profile_id":"claude-code"},
		"runtime_status":{"turns":1,"containment":{"mode":"tool-policy","sandbox":"read-only","mcp_attached":true}},
		"tributaries":[{
			"id":"t-1","session_id":"sess-selftest","title":"核心控制器","worker_profile":"codex-cli","status":"running",
			"worktree_path":"D:/sample/wt-t1","worktree_branch":"dfs-flow/t-1",
			"acceptance":{"has_spec":true,"has_evidence":true,"counts":{"passed":2,"failed":0}}
		}],
		"messages":[
			{"id":"m1","sender":"user","content":"开始原生桌面自检"},
			{"id":"m2","sender":"assistant","profile_id":"claude-code","content":"**自检正常**：主河道与流式 Markdown 已挂载。","thinking":"验证组件树","tools":[{"kind":"tool_call","title":"probe","status":"ok"}]},
			{"id":"m3","sender":"assistant","profile_id":"claude-code","confluence":{"tributary_id":"t-1","title":"检查器自检","worker_profile":"codex-cli","tier":"L2","commit_sha":"abcdef1234567890","acceptance":{"has_spec":true,"has_evidence":true,"label":"规约 v1 · 2/2 通过","all_required_passed":true}}}
		]
	}`
	if err := json.Unmarshal([]byte(raw), &sv); err != nil {
		return err
	}
	var agents []app.AgentAvailability
	if err := json.Unmarshal([]byte(`[
		{"profile":{"id":"claude-code","roles":["planner"]},"available":true},
		{"profile":{"id":"codex-cli","roles":["builder"]},"available":true}
	]`), &agents); err != nil {
		return err
	}
	st.Projects.Set([]app.ProjectGroup{{Repo: sv.Session.Repo, RepoName: sv.Session.RepoName, Registered: true}})
	st.Sessions.Set([]app.SessionSummary{{ID: sv.Session.ID, Repo: sv.Session.Repo, RepoName: sv.Session.RepoName, Title: sv.Session.Title, ProfileID: sv.Session.ProfileID, UpdatedAt: time.Now()}})
	st.Agents.Set(agents)
	st.SelectedProfile.Set("claude-code")
	st.WorkerProfile.Set("codex-cli")
	st.ActiveSession.Set(&sv)
	st.Snapshot.Set(workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: sv.Session.ID,
		StateVersion: 1, MainPhase: workflow.PhaseIdle,
		Tributaries: []workflow.TributarySnapshot{}, PendingActions: []workflow.PendingAction{},
	})
	st.SetLaneStream("sess-selftest:main", controller.LaneStreamState{
		SessionID: sv.Session.ID, LaneID: "main", MessageID: "live-st", ProfileID: "claude-code",
		Text: "流式 **中文** 自检\n```go\npackage main",
	})
	st.Inspector.Collapsed.Set(false)
	st.Inspector.SetTabID("diff")
	st.Inspector.DiffSourceMode.Set("working")
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
		Repo:  sv.Session.Repo,
		Files: []app.WorkingTreeFile{{Path: "main.go", Status: "M", Additions: 1}},
		Patch: "diff --git a/main.go b/main.go\n--- a/main.go\n+++ b/main.go\n@@ -1 +1,2 @@\n package main\n+// self-test\n",
	})
	st.Admin.SyncAgentsCatalog(app.AgentsCatalogResult{
		DefaultRoles: workflow.RoleBindings{Planner: "claude-cli", Builder: "codex-cli", Reviewer: "claude-cli"},
		Agents: []app.AgentEntry{
			{
				Profile:   app.AgentProfile{ID: "codex-cli", Label: "Codex CLI", Protocol: "cli", Driver: "codex", Command: "codex", Roles: []workflow.Role{workflow.RoleBuilder}},
				Builtin:   true,
				Available: true,
				Diagnostic: &app.AgentDiagnostic{
					State:        app.ReadinessProbedReady,
					Version:      "codex-cli 0.42.0",
					Protocol:     "cli",
					ConfigSource: app.AgentConfigSourceBuiltin,
				},
			},
			{
				Profile:   app.AgentProfile{ID: "agy-acp", Label: "AGY ACP", Protocol: "acp", Driver: "acp", Command: "agy", Roles: []workflow.Role{workflow.RolePlanner}},
				Builtin:   true,
				Available: true,
				Diagnostic: &app.AgentDiagnostic{
					State:        app.ReadinessFoundUnverified,
					Protocol:     "acp",
					ConfigSource: app.AgentConfigSourceBuiltin,
				},
			},
		},
	})
	st.Admin.Extensions.Set(app.DefaultWorkbenchExtensionRegistry().Catalog())
	st.SyncSettings(app.WorkbenchSettings{BranchDispatchMode: app.BranchDispatchAuto, ThemeMode: app.ThemeLight})
	return nil
}
