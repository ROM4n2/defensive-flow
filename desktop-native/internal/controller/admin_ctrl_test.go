package controller

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestTokenizeArgsBoundaries(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
	}{
		{"", nil},
		{"   \t\n  ", nil},
		{"acp --pure", []string{"acp", "--pure"}},
		{`--dir "dir with spaces/agent" --flag 'a b'`, []string{"--dir", "dir with spaces/agent", "--flag", "a b"}},
		{`--empty "" ''`, []string{"--empty", "", ""}},
		{`  "unterminated arg`, []string{"unterminated arg"}},
	}
	for _, tc := range cases {
		got := TokenizeArgs(tc.raw)
		if !slices.Equal(got, tc.want) {
			t.Fatalf("TokenizeArgs(%q) = %#v, want %#v", tc.raw, got, tc.want)
		}
	}
}

func TestAdminAgentsControllerErrorsDoNotPolluteCatalog(t *testing.T) {
	fb := newFakeBackend()
	var lastErr *app.AppError
	var catalogHits int
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{
		OnError:         func(ae *app.AppError) { lastErr = ae },
		OnAgentsCatalog: func(app.AgentsCatalogResult) { catalogHits++ },
	})
	defer ctrl.Close()

	fb.saveAgentFn = func(context.Context, app.AgentProfile) (app.AgentsCatalogResult, error) {
		return app.AgentsCatalogResult{}, errors.New("builtin protected")
	}
	fb.delAgentFn = func(context.Context, string) (app.AgentsCatalogResult, error) {
		return app.AgentsCatalogResult{}, errors.New("bound by role")
	}
	fb.rolesFn = func(context.Context, workflow.RoleBindings) (app.AgentsCatalogResult, error) {
		return app.AgentsCatalogResult{}, errors.New("invalid role")
	}

	if _, err := ctrl.SaveCustomAgent(app.AgentProfile{ID: "claude-cli"}); err == nil || lastErr == nil || lastErr.Code != "input" {
		t.Fatalf("expected input error from SaveCustomAgent, err=%v lastErr=%+v", err, lastErr)
	}
	if _, err := ctrl.DeleteCustomAgent("custom-a"); err == nil || lastErr == nil || lastErr.Code != "input" {
		t.Fatalf("expected input error from DeleteCustomAgent, err=%v lastErr=%+v", err, lastErr)
	}
	if _, err := ctrl.UpdateDefaultRoles(workflow.RoleBindings{}); err == nil || lastErr == nil || lastErr.Code != "input" {
		t.Fatalf("expected input error from UpdateDefaultRoles, err=%v lastErr=%+v", err, lastErr)
	}
	if catalogHits != 0 {
		t.Fatalf("rejected mutations must not emit catalog snapshot, hits=%d", catalogHits)
	}

	fb.listAgentsFn = func(context.Context) (app.AgentsCatalogResult, error) {
		return app.AgentsCatalogResult{
			Agents: []app.AgentEntry{{Profile: app.AgentProfile{ID: "codex-cli"}, Builtin: true, Available: true}},
		}, nil
	}
	fb.refreshAgentsFn = fb.listAgentsFn
	if res, err := ctrl.ListAgents(); err != nil || len(res.Agents) != 1 {
		t.Fatalf("ListAgents failed: %+v err=%v", res, err)
	}
	if res, err := ctrl.RefreshAgents(); err != nil || len(res.Agents) != 1 {
		t.Fatalf("RefreshAgents failed: %+v err=%v", res, err)
	}
	if catalogHits != 2 {
		t.Fatalf("expected 2 catalog emissions, got %d", catalogHits)
	}

	fb.delAgentFallbackFn = func(_ context.Context, id, fallbackID string) (app.AgentsCatalogResult, error) {
		if id != "custom-a" || fallbackID != "codex-cli" {
			return app.AgentsCatalogResult{}, errors.New("bad fallback")
		}
		return app.AgentsCatalogResult{DefaultRoles: workflow.RoleBindings{Planner: fallbackID, Builder: fallbackID}}, nil
	}
	fb.testAgentFn = func(_ context.Context, profileID string) (app.AgentEntry, error) {
		return app.AgentEntry{
			Profile:    app.AgentProfile{ID: profileID},
			Available:  true,
			Diagnostic: &app.AgentDiagnostic{State: app.ReadinessProbedReady, Version: "v1.2.3"},
		}, nil
	}
	if res, err := ctrl.DeleteCustomAgentWithFallback("custom-a", "codex-cli"); err != nil || res.DefaultRoles.Planner != "codex-cli" {
		t.Fatalf("DeleteCustomAgentWithFallback failed: %+v err=%v", res, err)
	}
	if entry, err := ctrl.TestAgentConnection("codex-cli"); err != nil || entry.Diagnostic == nil || entry.Diagnostic.Version != "v1.2.3" {
		t.Fatalf("TestAgentConnection failed: %+v err=%v", entry, err)
	}
	if catalogHits != 3 {
		t.Fatalf("expected 3 catalog emissions, got %d", catalogHits)
	}
}

func TestSettingsAndDiagControllerContracts(t *testing.T) {
	fb := newFakeBackend()
	var lastErr *app.AppError
	var savedSettings app.WorkbenchSettings
	var recorded app.DiagLogEntry
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{
		OnError:    func(ae *app.AppError) { lastErr = ae },
		OnSettings: func(s app.WorkbenchSettings) { savedSettings = s },
	})
	defer ctrl.Close()

	fb.updateSettingsFn = func(req app.UpdateSettingsRequest) (app.WorkbenchSettings, error) {
		if req.BranchDispatchMode != nil && *req.BranchDispatchMode == "bad" {
			return app.WorkbenchSettings{}, errors.New("invalid mode")
		}
		return app.WorkbenchSettings{BranchDispatchMode: app.BranchDispatchAuto}, nil
	}
	fb.readDiagFn = func(req app.DiagLogReadRequest) (app.DiagLogView, error) {
		return app.DiagLogView{LogPath: "diag.jsonl", ErrorCount: 1, Entries: []app.DiagLogEntry{{Op: "op1"}}}, nil
	}
	fb.exportDiagFn = func(dest string) (app.DiagLogExportResult, error) {
		return app.DiagLogExportResult{ExportPath: dest, EntryCount: 1}, nil
	}
	fb.recordDiagFn = func(entry app.DiagLogEntry) { recorded = entry }

	bad := "bad"
	if _, err := ctrl.UpdateSettings(app.UpdateSettingsRequest{BranchDispatchMode: &bad}); err == nil || lastErr == nil || lastErr.Code != "input" {
		t.Fatalf("expected input error for bad mode, err=%v lastErr=%+v", err, lastErr)
	}
	auto := app.BranchDispatchAuto
	if got, err := ctrl.UpdateSettings(app.UpdateSettingsRequest{BranchDispatchMode: &auto}); err != nil || got.BranchDispatchMode != app.BranchDispatchAuto || savedSettings.BranchDispatchMode != app.BranchDispatchAuto {
		t.Fatalf("UpdateSettings failed: got=%+v cb=%+v err=%v", got, savedSettings, err)
	}
	if got, err := ctrl.GetSettings(); err != nil || got.BranchDispatchMode != app.BranchDispatchConfirm {
		t.Fatalf("GetSettings failed: got=%+v err=%v", got, err)
	}
	if view, err := ctrl.ReadDiagLog(50); err != nil || view.ErrorCount != 1 {
		t.Fatalf("ReadDiagLog failed: %+v err=%v", view, err)
	}
	if exp, err := ctrl.ExportDiagLog("out.jsonl"); err != nil || exp.ExportPath != "out.jsonl" {
		t.Fatalf("ExportDiagLog failed: %+v err=%v", exp, err)
	}
	ctrl.RecordClientDiag("ui.panic_boundary", "render_error", "boom", "stack")
	if recorded.Source != "desktop-native" || recorded.Op != "ui.panic_boundary" || recorded.Code != "render_error" || recorded.OK {
		t.Fatalf("unexpected recorded diag entry: %+v", recorded)
	}
}

func TestFilterPaletteItemsWhenAndQuery(t *testing.T) {
	cmds := []app.CommandContribution{
		{ID: "project.add", Title: "添加本地项目", Category: "项目", When: "always"},
		{ID: "session.new", Title: "新建协调者对话", Category: "会话", When: "hasProject"},
		{ID: "session.abort", Title: "中止当前会话", Category: "会话", When: "hasSession"},
	}
	projs := []app.ProjectGroup{
		{Repo: "D:/repo/dfs-flow", RepoName: "dfs-flow"},
		{Repo: "D:/Work/alpha", RepoName: "alpha"},
	}
	items := BuildPaletteItems(cmds, projs)

	// No project, no session: only always commands + projects.
	got := FilterPaletteItems(items, "", false, false)
	if len(got) != 3 {
		t.Fatalf("expected 3 items without project/session, got %d: %+v", len(got), got)
	}
	// With project, no session: session.new visible, session.abort hidden.
	got = FilterPaletteItems(items, "", true, false)
	if len(got) != 4 {
		t.Fatalf("expected 4 items with project only, got %d", len(got))
	}
	// Case-insensitive match by id, category, title, and project path.
	if q := FilterPaletteItems(items, "PROJECT.ADD", true, true); len(q) != 1 || q[0].ID != "project.add" {
		t.Fatalf("id match failed: %+v", q)
	}
	if q := FilterPaletteItems(items, "d:/work/ALPHA", false, false); len(q) != 1 || q[0].Repo != "D:/Work/alpha" {
		t.Fatalf("project path match failed: %+v", q)
	}
	if q := FilterPaletteItems(items, "会话", true, true); len(q) != 2 {
		t.Fatalf("category match failed: %+v", q)
	}
}
