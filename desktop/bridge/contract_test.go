package bridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type bridgeEvent struct {
	name    string
	payload any
}

func newContractService(t *testing.T) (*WorkbenchService, *[]bridgeEvent, *sync.Mutex) {
	t.Helper()
	var (
		mu     sync.Mutex
		events []bridgeEvent
	)
	wb := NewWorkbenchService(app.NewService())
	wb.SetEmitter(func(name string, payload any) {
		mu.Lock()
		events = append(events, bridgeEvent{name: name, payload: payload})
		mu.Unlock()
	})
	return wb, &events, &mu
}

type fakeTerminalPort struct {
	opened []string
}

func (f *fakeTerminalPort) Capabilities() app.TerminalCapabilities {
	return app.TerminalCapabilities{
		Mode:                      "external",
		SupportsInteractiveAttach: false,
		Available:                 true,
		Label:                     "Fake Terminal",
	}
}

func (f *fakeTerminalPort) OpenWorktree(_ context.Context, dir string) (app.TerminalLaunchResult, error) {
	f.opened = append(f.opened, dir)
	return app.TerminalLaunchResult{Mode: "external", TargetDir: dir, Launcher: "fake"}, nil
}

func TestBridgeToAppErrorSuggestedActionAutoFill(t *testing.T) {
	fallback := toAppError("executor", errors.New("executor boom"))
	if fallback == nil || fallback.Code != "executor" || fallback.SuggestedAction != app.ActionInspectLogs {
		t.Fatalf("unexpected fallback error: %+v", fallback)
	}
	if got := toAppError("input", errors.New("bad input")); got == nil || got.SuggestedAction != app.ActionFixInput {
		t.Fatalf("input fallback must map fix_input: %+v", got)
	}
}

func TestWorkbenchServiceProjectsSettingsExtensionsAndFilesContract(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))

	repo, _, _ := makeDesktopFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/proj\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "docs", "api.md"), []byte("# API\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ft := &fakeTerminalPort{}
	wb := NewWorkbenchService(app.NewServiceWithDeps(app.Dependencies{Terminal: ft}))

	// 1. Settings update & round-trip.
	confirm := app.BranchDispatchConfirm
	upd := wb.UpdateSettings(app.UpdateSettingsRequest{BranchDispatchMode: &confirm})
	if upd.Error != nil || upd.Settings == nil || upd.Settings.BranchDispatchMode != app.BranchDispatchConfirm {
		t.Fatalf("UpdateSettings failed: %+v", upd)
	}
	gotSettings := wb.GetSettings()
	if gotSettings.Error != nil || gotSettings.Settings == nil || gotSettings.Settings.BranchDispatchMode != app.BranchDispatchConfirm {
		t.Fatalf("GetSettings failed: %+v", gotSettings)
	}

	// 2. AddProject / ListProjects / InspectProject / RemoveProject.
	proj := wb.AddProject(repo)
	if proj.Error != nil || proj.Project == nil || !proj.Project.Registered || proj.Project.Profile.Stack != "go" {
		t.Fatalf("AddProject failed: %+v", proj)
	}
	listed := wb.ListProjects("")
	if listed.Error != nil || listed.Result == nil || len(listed.Result.Projects) != 1 || !listed.Result.Projects[0].Registered {
		t.Fatalf("ListProjects failed: %+v", listed)
	}
	insp := wb.InspectProject(repo)
	if insp.Error != nil || insp.Project == nil || !insp.Project.Registered {
		t.Fatalf("InspectProject failed: %+v", insp)
	}

	// 3. Extensions registry exposes converged 3 tabs.
	ext := wb.ListExtensions()
	if ext.Error != nil || ext.Catalog == nil || len(ext.Catalog.Panels) != 3 || len(ext.Catalog.Commands) == 0 {
		t.Fatalf("ListExtensions failed: %+v", ext)
	}

	// 4. Git graph + CommitDetail.
	gv := wb.ReadRepoGitGraph(repo, 20)
	if gv.Error != nil || gv.Graph == nil || len(gv.Graph.Nodes) == 0 {
		t.Fatalf("ReadRepoGitGraph failed: %+v", gv)
	}
	det := wb.ReadCommitDetail(repo, gv.Graph.HeadSHA)
	if det.Error != nil || det.Detail == nil || det.Detail.SHA == "" {
		t.Fatalf("ReadCommitDetail failed: %+v", det)
	}

	// 5. Files list / read / write / traversal rejection.
	files := wb.ListWorkspaceFiles(app.WorkspaceFilesRequest{Repo: repo, Shallow: true})
	if files.Error != nil || files.Result == nil || len(files.Result.Entries) == 0 {
		t.Fatalf("ListWorkspaceFiles failed: %+v", files)
	}
	code := wb.ReadWorkspaceFile(app.ReadFileRequest{Repo: repo, Path: "docs/api.md"})
	if code.Error != nil || code.File == nil || code.File.Kind != "markdown" {
		t.Fatalf("ReadWorkspaceFile failed: %+v", code)
	}
	written := wb.WriteWorkspaceFile(app.WriteFileRequest{Repo: repo, Path: "docs/api.md", Content: "# API v2\n"})
	if written.Error != nil || written.File == nil || written.File.Content != "# API v2\n" {
		t.Fatalf("WriteWorkspaceFile failed: %+v", written)
	}
	if bad := wb.ReadWorkspaceFile(app.ReadFileRequest{Repo: repo, Path: "../escape.txt"}); bad.Error == nil {
		t.Fatal("expected traversal rejection")
	}

	// 6. Terminal capabilities & launch.
	caps := wb.GetTerminalCapabilities()
	if caps.Error != nil || caps.Capabilities == nil || !caps.Capabilities.Available {
		t.Fatalf("GetTerminalCapabilities failed: %+v", caps)
	}
	launch := wb.OpenWorktreeTerminal(app.OpenTerminalRequest{Repo: repo})
	if launch.Error != nil || launch.Launch == nil || launch.Launch.Launcher != "fake" || len(ft.opened) != 1 {
		t.Fatalf("OpenWorktreeTerminal failed: %+v", launch)
	}

	// 7. RemoveProject keeps repo directory on disk.
	if rm := wb.RemoveProject(repo); rm.Error != nil {
		t.Fatalf("RemoveProject failed: %+v", rm)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatalf("RemoveProject must not delete repo: %v", err)
	}
}

func TestWorkbenchServiceAgentsAndDiagLogContract(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	wb := NewWorkbenchService(app.NewService())

	// Agents CRUD + default roles.
	cat := wb.ListAgents()
	if cat.Error != nil || cat.Result == nil || len(cat.Result.Agents) < 4 {
		t.Fatalf("ListAgents failed: %+v", cat)
	}
	custom := app.AgentProfile{
		ID:       "bridge-acp",
		Label:    "Bridge ACP",
		Protocol: "acp",
		Driver:   "acp",
		Command:  os.Args[0],
		Args:     []string{"acp"},
		Roles:    []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer},
	}
	if saved := wb.SaveCustomAgent(custom); saved.Error != nil || saved.Result == nil {
		t.Fatalf("SaveCustomAgent failed: %+v", saved)
	}
	if upd := wb.UpdateDefaultRoles(workflow.RoleBindings{Planner: "bridge-acp", Builder: "codex-cli", Reviewer: "claude-cli"}); upd.Error != nil {
		t.Fatalf("UpdateDefaultRoles failed: %+v", upd)
	}
	if upd := wb.UpdateDefaultRoles(app.DefaultRoleBindings()); upd.Error != nil {
		t.Fatalf("reset UpdateDefaultRoles failed: %+v", upd)
	}
	if del := wb.DeleteCustomAgent("bridge-acp"); del.Error != nil {
		t.Fatalf("DeleteCustomAgent failed: %+v", del)
	}

	// DiagLog captures bridge errors and frontend reports, then exports.
	if failed := wb.InspectRepo(filepath.Join(base, "missing-repo")); failed.Error == nil {
		t.Fatal("expected InspectRepo(missing-repo) to fail")
	}
	ack := wb.RecordClientLog(app.DiagLogEntry{
		Source:  "frontend",
		Op:      "window.error",
		OK:      false,
		Message: "simulated frontend failure",
	})
	if !ack.Recorded {
		t.Fatal("expected RecordClientLog recorded=true")
	}
	readRes := wb.ReadDiagLog(50)
	if readRes.Error != nil || readRes.Log == nil || readRes.Log.ErrorCount < 2 {
		t.Fatalf("ReadDiagLog failed: %+v", readRes)
	}
	expRes := wb.ExportDiagLog("")
	if expRes.Error != nil || expRes.Export == nil || expRes.Export.EntryCount < 2 {
		t.Fatalf("ExportDiagLog failed: %+v", expRes)
	}
	if _, err := os.Stat(expRes.Export.ExportPath); err != nil {
		t.Fatalf("expected exported diag file to exist: %v", err)
	}
}
