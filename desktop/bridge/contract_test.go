package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

func writeBridgeLock(t *testing.T, outDir string, pid int, host, lockID string) []byte {
	t.Helper()
	payload := map[string]any{
		"pid":        pid,
		"host":       host,
		"lock_id":    lockID,
		"source":     "cli",
		"operation":  "step",
		"started_at": "2026-12-18T03:30:00Z",
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "run.lock"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return raw
}

func currentHostForBridgeTest(t *testing.T) string {
	t.Helper()
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		t.Fatalf("os.Hostname failed: host=%q err=%v", host, err)
	}
	return strings.TrimSpace(host)
}

func TestWorkbenchServiceReadLogDiffAndUnlockContract(t *testing.T) {
	installBridgeFakeCodex(t, "ok")
	repo, outDir, task := makeDesktopFixture(t)
	wb, events, eventsMu := newContractService(t)

	initRes := wb.Init(app.InitRequest{Repo: repo, OutDir: outDir, Task: &task})
	if initRes.Error != nil || initRes.View == nil {
		t.Fatalf("init failed: %+v", initRes)
	}
	if res := wb.RunPlan(app.PlanRequest{RunDir: outDir}); res.Error != nil || res.View == nil {
		t.Fatalf("plan failed: %+v", res)
	}
	if planLatest := wb.ReadPlanArtifact(outDir, 0); planLatest.Error != nil || planLatest.Chunk == nil || strings.TrimSpace(planLatest.Chunk.Content) == "" {
		t.Fatalf("ReadPlanArtifact(0) failed: %+v", planLatest)
	}
	if planRev1 := wb.ReadPlanArtifact(outDir, 1); planRev1.Error != nil || planRev1.Chunk == nil || strings.TrimSpace(planRev1.Chunk.Content) == "" {
		t.Fatalf("ReadPlanArtifact(1) failed: %+v", planRev1)
	}
	if planBad := wb.ReadPlanArtifact(outDir, 99); planBad.Error == nil || planBad.Error.SuggestedAction == "" {
		t.Fatalf("ReadPlanArtifact(99) expected error with suggested_action, got: %+v", planBad)
	}
	if res := wb.ConfirmPlan(app.ConfirmPlanRequest{RunDir: outDir}); res.Error != nil || res.View == nil {
		t.Fatalf("confirm plan failed: %+v", res)
	}
	stepRes := wb.ExecuteStep(app.StepRequest{RunDir: outDir})
	if stepRes.Error != nil || stepRes.View == nil || stepRes.View.Candidate == "" {
		t.Fatalf("step failed: %+v", stepRes)
	}

	// ReadLog 支持 diagnostic 与 tail。
	diagPayload := strings.Repeat("D", 96) + "TAIL-END"
	diagPath := filepath.Join(outDir, "codex-cli-1.local.log")
	if err := os.WriteFile(diagPath, []byte(diagPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	logRes := wb.ReadLog(app.LogRequest{RunDir: outDir, Attempt: 0, Stream: "diagnostic", Tail: 8})
	if logRes.Error != nil || logRes.Chunk == nil || logRes.Chunk.Content != "TAIL-END" {
		t.Fatalf("ReadLog diagnostic/tail failed: %+v", logRes)
	}

	// ReadCandidateDiff 对比 base..最新候选。
	diffRes := wb.ReadCandidateDiff(app.DiffRequest{RunDir: outDir})
	if diffRes.Error != nil || diffRes.Diff == nil || diffRes.Diff.ToSHA != stepRes.View.Candidate {
		t.Fatalf("ReadCandidateDiff failed: %+v", diffRes)
	}

	host := currentHostForBridgeTest(t)
	const deadPID = 1 << 30
	writeBridgeLock(t, outDir, deadPID, host, "stale-bridge-lock")

	inspected := wb.Inspect(outDir)
	if inspected.Error != nil || inspected.View == nil || inspected.View.Lock.Status != app.LockStale || !inspected.View.Actions.CanUnlockStale {
		t.Fatalf("expected stale lock view from bridge: %+v", inspected)
	}

	eventsMu.Lock()
	beforeUnlock := len(*events)
	eventsMu.Unlock()

	unlockRes := wb.Unlock(app.UnlockRequest{RunDir: outDir, Source: "cli"})
	if unlockRes.Error != nil || unlockRes.Unlock == nil || !unlockRes.Unlock.Unlocked {
		t.Fatalf("stale unlock through bridge failed: %+v", unlockRes)
	}

	eventsMu.Lock()
	afterUnlock := len(*events)
	eventsMu.Unlock()
	if afterUnlock != beforeUnlock+1 {
		t.Fatalf("expected one update event after unlock, got %d -> %d", beforeUnlock, afterUnlock)
	}
	_ = time.Second
}

func TestBridgeToAppErrorSuggestedActionAutoFill(t *testing.T) {
	fallback := toAppError("executor", errors.New("executor boom"))
	if fallback == nil || fallback.Code != "executor" || fallback.SuggestedAction != app.ActionInspectLogs {
		t.Fatalf("unexpected fallback error: %+v", fallback)
	}
	if got := toAppError("input", errors.New("bad input")); got == nil || got.SuggestedAction != app.ActionFixInput {
		t.Fatalf("input fallback must map fix_input: %+v", got)
	}
	wb := NewWorkbenchService(app.NewService())
	if previewErr := wb.PreviewSpecFile(""); previewErr.Error == nil || previewErr.Error.SuggestedAction != app.ActionFixInput {
		t.Fatalf("direct bridge error must include mapped suggested_action: %+v", previewErr)
	}
}

func TestWorkbenchServiceCatalogAndDefaultDirContract(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))

	repo, _, task := makeDesktopFixture(t)
	wb, _, _ := newContractService(t)

	customParent := filepath.Join(base, "custom-runs")
	upd := wb.UpdateSettings(app.UpdateSettingsRequest{DefaultRunsDir: &customParent})
	if upd.Error != nil || upd.Settings == nil || upd.Settings.EffectiveDefaultRunsDir != customParent {
		t.Fatalf("UpdateSettings failed: %+v", upd)
	}
	gotSettings := wb.GetSettings()
	if gotSettings.Error != nil || gotSettings.Settings == nil || gotSettings.Settings.DefaultRunsDir != customParent {
		t.Fatalf("GetSettings failed: %+v", gotSettings)
	}

	sugg := wb.SuggestRunDir(app.SuggestRunDirRequest{Repo: repo})
	if sugg.Error != nil || sugg.Suggestion == nil || !strings.HasPrefix(strings.ToLower(sugg.Suggestion.RunDir), strings.ToLower(customParent)) {
		t.Fatalf("SuggestRunDir failed: %+v", sugg)
	}

	// Init 省略 OutDir，自动落入默认目录并加入运行列表。
	initRes := wb.Init(app.InitRequest{Repo: repo, Task: &task})
	if initRes.Error != nil || initRes.View == nil {
		t.Fatalf("Init without OutDir failed: %+v", initRes)
	}

	listed := wb.ListRuns(app.ListRunsRequest{Repo: repo})
	if listed.Error != nil || listed.Result == nil || len(listed.Result.Runs) != 1 || len(listed.Result.Projects) != 1 {
		t.Fatalf("ListRuns unexpected result: %+v", listed)
	}
	if listed.Result.Runs[0].Source != "both" {
		t.Fatalf("expected source=both, got %q", listed.Result.Runs[0].Source)
	}

	// ForgetRun 仅移出索引，不删除磁盘目录。
	if fg := wb.ForgetRun(initRes.View.RunDir); fg.Error != nil {
		t.Fatalf("ForgetRun failed: %+v", fg)
	}
	if _, err := os.Stat(initRes.View.RunDir); err != nil {
		t.Fatalf("ForgetRun must not delete disk dir: %v", err)
	}
}

func TestWorkbenchServiceInteractiveContracts(t *testing.T) {
	installBridgeFakeCodex(t, "ok")
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))

	repo, outDir, task := makeDesktopFixture(t)
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "docs", "api.md"), []byte("# API\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 1x1 PNG
	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0xf0,
		0x1f, 0x00, 0x05, 0x00, 0x01, 0xff, 0x89, 0x99, 0x3d, 0x1d, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45,
		0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	}
	if err := os.WriteFile(filepath.Join(repo, "docs", "shot.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	wb, _, _ := newContractService(t)

	// Agent CRUD + default roles.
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

	// Dialogue chat + RevisePlan.
	if res := wb.Init(app.InitRequest{Repo: repo, OutDir: outDir, Task: &task}); res.Error != nil {
		t.Fatalf("Init failed: %+v", res)
	}
	if res := wb.RunPlan(app.PlanRequest{RunDir: outDir}); res.Error != nil {
		t.Fatalf("RunPlan failed: %+v", res)
	}
	chat := wb.SendRoleMessage(app.RoleMessageRequest{RunDir: outDir, Role: workflow.RolePlanner, Message: "为什么这么拆？"})
	if chat.Error != nil || chat.Result == nil || chat.Result.Reply.Kind != "chat" {
		t.Fatalf("SendRoleMessage chat failed: %+v", chat)
	}
	rev := wb.SendRoleMessage(app.RoleMessageRequest{RunDir: outDir, Role: workflow.RolePlanner, Message: "补充测试项", RevisePlan: true})
	if rev.Error != nil || rev.Result == nil || rev.Result.Reply.PlanRevision != 2 {
		t.Fatalf("SendRoleMessage revise failed: %+v", rev)
	}
	dv := wb.ReadDialogue(outDir)
	if dv.Error != nil || dv.Dialogue == nil || len(dv.Dialogue.Messages) != 4 {
		t.Fatalf("ReadDialogue unexpected: %+v", dv)
	}

	// Workspace files + code/image preview + traversal rejection + artifacts summary.
	files := wb.ListWorkspaceFiles(app.WorkspaceFilesRequest{RunDir: outDir})
	if files.Error != nil || files.Result == nil || len(files.Result.Entries) == 0 {
		t.Fatalf("ListWorkspaceFiles failed: %+v", files)
	}
	code := wb.ReadWorkspaceFile(app.ReadFileRequest{Scope: "repo", RunDir: outDir, Path: "docs/api.md"})
	if code.Error != nil || code.File == nil || code.File.Kind != "markdown" {
		t.Fatalf("ReadWorkspaceFile markdown failed: %+v", code)
	}
	img := wb.ReadWorkspaceFile(app.ReadFileRequest{Scope: "repo", RunDir: outDir, Path: "docs/shot.png"})
	if img.Error != nil || img.File == nil || img.File.Kind != "image" || img.File.DataBase64 == "" {
		t.Fatalf("ReadWorkspaceFile image failed: %+v", img)
	}
	if bad := wb.ReadWorkspaceFile(app.ReadFileRequest{Scope: "repo", RunDir: outDir, Path: "../escape.txt"}); bad.Error == nil {
		t.Fatalf("expected traversal rejection, got %+v", bad)
	}
	arts := wb.ListRunArtifacts(outDir)
	if arts.Error != nil || arts.Result == nil || arts.Result.Summary.PlanRevision != 2 {
		t.Fatalf("ListRunArtifacts failed: %+v", arts)
	}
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

func TestWorkbenchServiceStreamGraphAndTerminalContracts(t *testing.T) {
	installBridgeFakeCodex(t, "ok")
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))

	repo, outDir, task := makeDesktopFixture(t)
	ft := &fakeTerminalPort{}
	wb := NewWorkbenchService(app.NewServiceWithDeps(app.Dependencies{Terminal: ft}))
	var streamCount int
	var mu sync.Mutex
	wb.SetEmitter(func(name string, _ any) {
		if name == eventWorkbenchStream {
			mu.Lock()
			streamCount++
			mu.Unlock()
		}
	})

	if res := wb.Init(app.InitRequest{Repo: repo, OutDir: outDir, Task: &task}); res.Error != nil {
		t.Fatalf("Init failed: %+v", res)
	}
	if res := wb.RunPlan(app.PlanRequest{RunDir: outDir}); res.Error != nil {
		t.Fatalf("RunPlan failed: %+v", res)
	}
	mu.Lock()
	gotStream := streamCount
	mu.Unlock()
	if gotStream == 0 {
		t.Fatal("expected workbench:stream events emitted during RunPlan")
	}

	evRes := wb.ReadStreamEvents(outDir, 0, 50)
	if evRes.Error != nil || evRes.Stream == nil || len(evRes.Stream.Events) == 0 {
		t.Fatalf("ReadStreamEvents failed: %+v", evRes)
	}

	gv := wb.ReadGitGraph(outDir, 20)
	if gv.Error != nil || gv.Graph == nil || len(gv.Graph.Nodes) == 0 || gv.Graph.BaseSHA != task.BaseSHA {
		t.Fatalf("ReadGitGraph failed: %+v", gv)
	}

	caps := wb.GetTerminalCapabilities()
	if caps.Error != nil || caps.Capabilities == nil || !caps.Capabilities.Available {
		t.Fatalf("GetTerminalCapabilities failed: %+v", caps)
	}
	launch := wb.OpenWorktreeTerminal(app.OpenTerminalRequest{RunDir: outDir, Target: "repo"})
	if launch.Error != nil || launch.Launch == nil || launch.Launch.Launcher != "fake" || len(ft.opened) != 1 {
		t.Fatalf("OpenWorktreeTerminal failed: %+v", launch)
	}
}

func TestWorkbenchServiceSuggestThenInitContract(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))

	repo, _, task := makeDesktopFixture(t)
	wb, _, _ := newContractService(t)

	sugg := wb.SuggestRunDir(app.SuggestRunDirRequest{Repo: repo})
	if sugg.Error != nil || sugg.Suggestion == nil || sugg.Suggestion.RunDir == "" {
		t.Fatalf("SuggestRunDir failed: %+v", sugg)
	}
	initRes := wb.Init(app.InitRequest{Repo: repo, OutDir: sugg.Suggestion.RunDir, Task: &task})
	if initRes.Error != nil || initRes.View == nil {
		t.Fatalf("Init with SuggestRunDir.RunDir (%q) failed: %+v", sugg.Suggestion.RunDir, initRes)
	}
}

func TestWorkbenchServiceDiagLogContract(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))

	wb, _, _ := newContractService(t)

	// 触发一次失败的 Init（缺少 repo），确认桥接层自动落盘诊断日志。
	failed := wb.Init(app.InitRequest{})
	if failed.Error == nil {
		t.Fatalf("expected Init without repo to fail")
	}
	ack := wb.RecordClientLog(app.DiagLogEntry{
		Source:  "frontend",
		Op:      "window.error",
		OK:      false,
		Message: "simulated frontend failure",
	})
	if !ack.Recorded {
		t.Fatalf("expected RecordClientLog to return recorded=true")
	}

	readRes := wb.ReadDiagLog(50)
	if readRes.Error != nil || readRes.Log == nil {
		t.Fatalf("ReadDiagLog failed: %+v", readRes)
	}
	if readRes.Log.ErrorCount < 2 || len(readRes.Log.Entries) < 2 {
		t.Fatalf("expected at least 2 error entries, got %+v", readRes.Log)
	}

	var sawInit, sawFrontend bool
	for _, entry := range readRes.Log.Entries {
		if entry.Source == "bridge" && entry.Op == "Init" && !entry.OK && entry.Code == "input" {
			sawInit = true
		}
		if entry.Source == "frontend" && entry.Op == "window.error" && !entry.OK {
			sawFrontend = true
		}
	}
	if !sawInit || !sawFrontend {
		t.Fatalf("expected both bridge Init error and frontend error, got %+v", readRes.Log.Entries)
	}

	expRes := wb.ExportDiagLog("")
	if expRes.Error != nil || expRes.Export == nil || expRes.Export.EntryCount < 2 {
		t.Fatalf("ExportDiagLog failed: %+v", expRes)
	}
	if _, err := os.Stat(expRes.Export.ExportPath); err != nil {
		t.Fatalf("expected exported diag file to exist: %v", err)
	}
}

func TestWorkbenchServiceProjectFirstDraftFlowContract(t *testing.T) {
	installBridgeFakeCodex(t, "ok")
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))

	repo, _, _ := makeDesktopFixture(t)
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.com/proj\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wb, _, _ := newContractService(t)

	// 1. AddProject 注册空项目并探测技术栈。
	proj := wb.AddProject(repo)
	if proj.Error != nil || proj.Project == nil || !proj.Project.Registered || proj.Project.Profile.Stack != "go" {
		t.Fatalf("AddProject failed: %+v", proj)
	}
	listed := wb.ListRuns(app.ListRunsRequest{})
	if listed.Error != nil || listed.Result == nil || len(listed.Result.Projects) != 1 || !listed.Result.Projects[0].Registered {
		t.Fatalf("expected registered empty project in ListRuns: %+v", listed)
	}

	// 2. 项目级 Git Graph 无需先建任务。
	gv := wb.ReadRepoGitGraph(repo, 20)
	if gv.Error != nil || gv.Graph == nil || len(gv.Graph.Nodes) == 0 {
		t.Fatalf("ReadRepoGitGraph failed: %+v", gv)
	}

	// 3. InitDraft 零表单开启草稿态（使用测试桩注册的 codex-cli）。
	roles := workflow.RoleBindings{Planner: "codex-cli", Builder: "codex-cli", Reviewer: "codex-cli"}
	draftRes := wb.InitDraft(app.InitDraftRequest{Repo: repo, Brief: "实现项目首页", Roles: &roles})
	if draftRes.Error != nil || draftRes.View == nil || draftRes.View.ContractFrozen {
		t.Fatalf("InitDraft failed: %+v", draftRes)
	}
	if _, err := os.Stat(filepath.Join(draftRes.View.RunDir, "task.json")); !os.IsNotExist(err) {
		t.Fatalf("draft must not write task.json before freeze, err=%v", err)
	}

	// 4. 规划后内联补全验收标准并冻结契约。
	if planRes := wb.RunPlan(app.PlanRequest{RunDir: draftRes.View.RunDir}); planRes.Error != nil || planRes.View == nil {
		t.Fatalf("RunPlan on draft failed: %+v", planRes)
	}
	confirmRes := wb.ConfirmPlan(app.ConfirmPlanRequest{
		RunDir:     draftRes.View.RunDir,
		Brief:      "实现项目首页",
		Acceptance: "全部测试通过",
		Verify:     &workflow.VerifySpec{Kind: workflow.VerifyKindCommand, Command: []string{"go", "test", "./..."}},
	})
	if confirmRes.Error != nil || confirmRes.View == nil || !confirmRes.View.ContractFrozen || confirmRes.View.Stage != workflow.Build {
		t.Fatalf("ConfirmPlan freeze failed: %+v", confirmRes)
	}

	// 5. 扩展注册表返回核心面板与命令。
	ext := wb.ListExtensions()
	if ext.Error != nil || ext.Catalog == nil || len(ext.Catalog.Panels) == 0 || len(ext.Catalog.Commands) == 0 {
		t.Fatalf("ListExtensions failed: %+v", ext)
	}

	// 6. RemoveProject 不删除磁盘仓库。
	if rm := wb.RemoveProject(repo); rm.Error != nil {
		t.Fatalf("RemoveProject failed: %+v", rm)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatalf("RemoveProject must not delete repo: %v", err)
	}

	// 7. ReadCommitDetail 与 DeleteRun 契约验证。
	if det := wb.ReadCommitDetail(repo, "", gv.Graph.HeadSHA); det.Error != nil || det.Detail == nil || det.Detail.SHA == "" {
		t.Fatalf("ReadCommitDetail failed: %+v", det)
	}
	if del := wb.DeleteRun(draftRes.View.RunDir, true); del.Error != nil {
		t.Fatalf("DeleteRun failed: %+v", del)
	}
	if _, err := os.Stat(draftRes.View.RunDir); !os.IsNotExist(err) {
		t.Fatalf("expected deleted run dir removed from disk, got err=%v", err)
	}
}
