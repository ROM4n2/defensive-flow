package bridge

import (
	"context"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// AgentsCatalogResponse 封装内置/自定义 Agent 目录、探测状态与默认角色绑定。
type AgentsCatalogResponse struct {
	Result *app.AgentsCatalogResult `json:"result,omitempty"`
	Error  *app.AppError            `json:"error,omitempty"`
}

// DialogueResponse 封装运行目录的角色对话历史。
type DialogueResponse struct {
	Dialogue *app.DialogueView `json:"dialogue,omitempty"`
	Error    *app.AppError     `json:"error,omitempty"`
}

// RoleMessageResponse 封装向只读角色发送消息后的最新视图与回复。
type RoleMessageResponse struct {
	Result *app.RoleMessageResult `json:"result,omitempty"`
	Error  *app.AppError          `json:"error,omitempty"`
}

// WorkspaceFilesResponse 封装只读仓库文件树查询结果。
type WorkspaceFilesResponse struct {
	Result *app.WorkspaceFilesResult `json:"result,omitempty"`
	Error  *app.AppError             `json:"error,omitempty"`
}

// FileContentResponse 封装仓库或运行目录单个文件的只读预览内容。
type FileContentResponse struct {
	File  *app.FileContentView `json:"file,omitempty"`
	Error *app.AppError        `json:"error,omitempty"`
}

// RunArtifactsResponse 封装运行摘要与可预览产物清单。
type RunArtifactsResponse struct {
	Result *app.RunArtifactsResult `json:"result,omitempty"`
	Error  *app.AppError           `json:"error,omitempty"`
}

// StreamEventsResponse 封装分页回放的结构化执行事件流。
type StreamEventsResponse struct {
	Stream *app.StreamEventsView `json:"stream,omitempty"`
	Error  *app.AppError         `json:"error,omitempty"`
}

// GitGraphResponse 封装基于只读 git log 的提交拓扑与状态叠加视图。
type GitGraphResponse struct {
	Graph *app.GitGraphView `json:"graph,omitempty"`
	Error *app.AppError     `json:"error,omitempty"`
}

// TerminalCapabilitiesResponse 封装当前终端适配器能力描述。
type TerminalCapabilitiesResponse struct {
	Capabilities *app.TerminalCapabilities `json:"capabilities,omitempty"`
	Error        *app.AppError             `json:"error,omitempty"`
}

// TerminalLaunchResponse 封装外部终端启动结果。
type TerminalLaunchResponse struct {
	Launch *app.TerminalLaunchResult `json:"launch,omitempty"`
	Error  *app.AppError             `json:"error,omitempty"`
}

// DiagLogResponse 封装应用级诊断日志预览视图。
type DiagLogResponse struct {
	Log   *app.DiagLogView `json:"log,omitempty"`
	Error *app.AppError    `json:"error,omitempty"`
}

// DiagLogExportResponse 封装诊断日志快照导出结果。
type DiagLogExportResponse struct {
	Export *app.DiagLogExportResult `json:"export,omitempty"`
	Error  *app.AppError            `json:"error,omitempty"`
}

// DiagLogAckResponse 返回前端诊断事件上报结果。
type DiagLogAckResponse struct {
	Recorded bool `json:"recorded"`
}

func (s *WorkbenchService) traceCall(op string, start time.Time, meta map[string]string, appErr *app.AppError) {
	entry := app.DiagLogEntry{
		Source:     "bridge",
		Op:         op,
		DurationMs: time.Since(start).Milliseconds(),
		OK:         appErr == nil,
		Level:      "info",
		Meta:       meta,
	}
	if appErr != nil {
		entry.Level = "error"
		entry.Code = appErr.Code
		entry.Message = appErr.Message
		entry.Detail = appErr.Detail
	}
	s.svc.RecordDiagEvent(entry)
}

// RecordClientLog 记录前端上报的未捕获异常或调用故障。
func (s *WorkbenchService) RecordClientLog(entry app.DiagLogEntry) DiagLogAckResponse {
	if entry.Source == "" {
		entry.Source = "frontend"
	}
	s.svc.RecordDiagEvent(entry)
	return DiagLogAckResponse{Recorded: true}
}

// ReadDiagLog 只读返回最近的应用级诊断日志。
func (s *WorkbenchService) ReadDiagLog(limit int) DiagLogResponse {
	view, err := s.svc.ReadDiagLog(app.DiagLogReadRequest{Limit: limit})
	if err != nil {
		return DiagLogResponse{Error: toAppError("evidence", err)}
	}
	return DiagLogResponse{Log: &view}
}

// ExportDiagLog 导出应用级诊断日志快照到指定或默认路径。
func (s *WorkbenchService) ExportDiagLog(destPath string) DiagLogExportResponse {
	res, err := s.svc.ExportDiagLog(destPath)
	if err != nil {
		return DiagLogExportResponse{Error: toAppError("evidence", err)}
	}
	return DiagLogExportResponse{Export: &res}
}

// ListAgents 返回内置与自定义 Agent 探测列表及默认角色绑定。
func (s *WorkbenchService) ListAgents() AgentsCatalogResponse {
	res, err := s.svc.ListAgents(context.Background())
	if err != nil {
		return AgentsCatalogResponse{Error: toAppError("evidence", err)}
	}
	return AgentsCatalogResponse{Result: &res}
}

// SaveCustomAgent 新增或更新自定义 CLI/ACP Agent 配置。
func (s *WorkbenchService) SaveCustomAgent(prof app.AgentProfile) AgentsCatalogResponse {
	start := time.Now()
	res, err := s.svc.SaveCustomAgent(context.Background(), prof)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("SaveCustomAgent", start, map[string]string{"id": prof.ID}, ae)
		return AgentsCatalogResponse{Error: ae}
	}
	s.traceCall("SaveCustomAgent", start, map[string]string{"id": prof.ID}, nil)
	return AgentsCatalogResponse{Result: &res}
}

// DeleteCustomAgent 删除自定义 Agent 配置。
func (s *WorkbenchService) DeleteCustomAgent(id string) AgentsCatalogResponse {
	start := time.Now()
	res, err := s.svc.DeleteCustomAgent(context.Background(), id)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("DeleteCustomAgent", start, map[string]string{"id": id}, ae)
		return AgentsCatalogResponse{Error: ae}
	}
	s.traceCall("DeleteCustomAgent", start, map[string]string{"id": id}, nil)
	return AgentsCatalogResponse{Result: &res}
}

// UpdateDefaultRoles 校验并持久化默认角色绑定。
func (s *WorkbenchService) UpdateDefaultRoles(roles workflow.RoleBindings) AgentsCatalogResponse {
	start := time.Now()
	res, err := s.svc.UpdateDefaultRoles(context.Background(), roles)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("UpdateDefaultRoles", start, nil, ae)
		return AgentsCatalogResponse{Error: ae}
	}
	s.traceCall("UpdateDefaultRoles", start, nil, nil)
	return AgentsCatalogResponse{Result: &res}
}

// ReadDialogue 只读读取指定运行目录的角色对话记录。
func (s *WorkbenchService) ReadDialogue(runDir string) DialogueResponse {
	dv, err := s.svc.ReadDialogue(runDir)
	if err != nil {
		return DialogueResponse{Error: toAppError("evidence", err)}
	}
	return DialogueResponse{Dialogue: &dv}
}

// SendRoleMessage 向只读角色发送对话或统一按意见修订方案，登记到 active 集合以支持 CancelStep。
func (s *WorkbenchService) SendRoleMessage(req app.RoleMessageRequest) RoleMessageResponse {
	start := time.Now()
	key, err := normalizeRunKey(req.RunDir)
	if err != nil {
		ae := newBridgeError("input", "运行目录路径无效", err.Error(), false)
		s.traceCall("SendRoleMessage", start, map[string]string{"run_dir": req.RunDir, "role": string(req.Role)}, ae)
		return RoleMessageResponse{Error: ae}
	}
	req.Source = "desktop"

	ctx, cancel := context.WithCancelCause(context.Background())
	entry := &activeStep{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	if _, busy := s.active[key]; busy {
		s.mu.Unlock()
		cancel(nil)
		ae := newBridgeError("run_locked", "当前桌面窗口已有运行中的步骤，请等待完成或先中止", key, true)
		s.traceCall("SendRoleMessage", start, map[string]string{"run_dir": key, "role": string(req.Role)}, ae)
		return RoleMessageResponse{Error: ae}
	}
	s.active[key] = entry
	s.mu.Unlock()
	defer func() {
		cancel(nil)
		s.mu.Lock()
		delete(s.active, key)
		s.mu.Unlock()
		close(entry.done)
	}()

	req.OnStream = func(ev app.StreamEvent) {
		s.emitEvent(eventWorkbenchStream, ev)
	}
	res, sendErr := s.svc.SendRoleMessage(ctx, req, func(ev app.ProgressEvent) {
		s.emitEvent(eventWorkbenchProgress, ev)
	})
	if sendErr != nil {
		ae := toAppError("executor", sendErr)
		s.traceCall("SendRoleMessage", start, map[string]string{"run_dir": key, "role": string(req.Role)}, ae)
		return RoleMessageResponse{Error: ae}
	}
	s.traceCall("SendRoleMessage", start, map[string]string{"run_dir": key, "role": string(req.Role)}, nil)
	s.emitEvent(eventWorkbenchUpdated, res.View)
	return RoleMessageResponse{Result: &res}
}

// ListWorkspaceFiles 只读列出目标仓库下的目录与文件。
func (s *WorkbenchService) ListWorkspaceFiles(req app.WorkspaceFilesRequest) WorkspaceFilesResponse {
	res, err := s.svc.ListWorkspaceFiles(req)
	if err != nil {
		return WorkspaceFilesResponse{Error: toAppError("input", err)}
	}
	return WorkspaceFilesResponse{Result: &res}
}

// ReadWorkspaceFile 只读读取仓库或运行目录中的单个文件预览内容。
func (s *WorkbenchService) ReadWorkspaceFile(req app.ReadFileRequest) FileContentResponse {
	res, err := s.svc.ReadWorkspaceFile(req)
	if err != nil {
		return FileContentResponse{Error: toAppError("input", err)}
	}
	return FileContentResponse{File: &res}
}

// ListRunArtifacts 返回运行摘要与可预览产物清单。
func (s *WorkbenchService) ListRunArtifacts(runDir string) RunArtifactsResponse {
	res, err := s.svc.ListRunArtifacts(runDir)
	if err != nil {
		return RunArtifactsResponse{Error: toAppError("evidence", err)}
	}
	return RunArtifactsResponse{Result: &res}
}

// ReadStreamEvents 只读分页回放运行目录中的结构化执行事件流。
func (s *WorkbenchService) ReadStreamEvents(runDir string, offset int64, limit int) StreamEventsResponse {
	res, err := s.svc.ReadStreamEvents(runDir, offset, limit)
	if err != nil {
		return StreamEventsResponse{Error: toAppError("evidence", err)}
	}
	return StreamEventsResponse{Stream: &res}
}

// ReadGitGraph 返回仓库纯 Git Graph 提交拓扑与运行候选叠加视图。
func (s *WorkbenchService) ReadGitGraph(runDir string, limit int) GitGraphResponse {
	res, err := s.svc.ReadGitGraph(context.Background(), runDir, limit)
	if err != nil {
		return GitGraphResponse{Error: toAppError("git", err)}
	}
	return GitGraphResponse{Graph: &res}
}

// GetTerminalCapabilities 返回当前终端适配器能力描述。
func (s *WorkbenchService) GetTerminalCapabilities() TerminalCapabilitiesResponse {
	caps := s.svc.GetTerminalCapabilities()
	return TerminalCapabilitiesResponse{Capabilities: &caps}
}

// OpenWorktreeTerminal 通过可插拔终端端口打开隔离工作树或源仓库外部终端。
func (s *WorkbenchService) OpenWorktreeTerminal(req app.OpenTerminalRequest) TerminalLaunchResponse {
	start := time.Now()
	res, err := s.svc.OpenWorktreeTerminal(context.Background(), req)
	if err != nil {
		ae := toAppError("environment", err)
		s.traceCall("OpenWorktreeTerminal", start, map[string]string{"run_dir": req.RunDir, "target": req.Target}, ae)
		return TerminalLaunchResponse{Error: ae}
	}
	s.traceCall("OpenWorktreeTerminal", start, map[string]string{"run_dir": req.RunDir, "target": req.Target}, nil)
	return TerminalLaunchResponse{Launch: &res}
}

// ProjectResponse 封装本地项目探测与注册结果。
type ProjectResponse struct {
	Project *app.ProjectInfo `json:"project,omitempty"`
	Error   *app.AppError    `json:"error,omitempty"`
}

// ExtensionsResponse 封装工作台声明式扩展贡献清单。
type ExtensionsResponse struct {
	Catalog *app.ExtensionCatalog `json:"catalog,omitempty"`
	Error   *app.AppError         `json:"error,omitempty"`
}

// AddProject 注册本地 Git 仓库为常驻项目（即使无运行任务也显示在左侧栏）。
func (s *WorkbenchService) AddProject(repoPath string) ProjectResponse {
	start := time.Now()
	info, err := s.svc.AddProject(context.Background(), repoPath)
	if err != nil {
		ae := toAppError("git", err)
		s.traceCall("AddProject", start, map[string]string{"repo": repoPath}, ae)
		return ProjectResponse{Error: ae}
	}
	s.traceCall("AddProject", start, map[string]string{"repo": info.Repo, "stack": info.Profile.Stack}, nil)
	return ProjectResponse{Project: &info}
}

// RemoveProject 仅将项目从注册表移出，不删除本地仓库或历史运行目录。
func (s *WorkbenchService) RemoveProject(repoPath string) SettingsResponse {
	start := time.Now()
	settings, err := s.svc.RemoveProject(repoPath)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("RemoveProject", start, map[string]string{"repo": repoPath}, ae)
		return SettingsResponse{Error: ae}
	}
	s.traceCall("RemoveProject", start, map[string]string{"repo": repoPath}, nil)
	return SettingsResponse{Settings: &settings}
}

// InspectProject 只读探测项目仓库 Git 状态与技术栈推荐验证命令。
func (s *WorkbenchService) InspectProject(repoPath string) ProjectResponse {
	start := time.Now()
	info, err := s.svc.InspectProject(context.Background(), repoPath)
	if err != nil {
		ae := toAppError("git", err)
		s.traceCall("InspectProject", start, map[string]string{"repo": repoPath}, ae)
		return ProjectResponse{Error: ae}
	}
	s.traceCall("InspectProject", start, map[string]string{"repo": info.Repo}, nil)
	return ProjectResponse{Project: &info}
}

// InitDraft 零表单创建草稿态任务并静默托管输出目录。
func (s *WorkbenchService) InitDraft(req app.InitDraftRequest) RunResponse {
	start := time.Now()
	req.Source = "desktop"
	view, err := s.svc.InitDraft(context.Background(), req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("InitDraft", start, map[string]string{"repo": req.Repo}, ae)
		return RunResponse{Error: ae}
	}
	s.traceCall("InitDraft", start, map[string]string{"repo": view.Repo, "run_dir": view.RunDir}, nil)
	s.emitEvent(eventWorkbenchUpdated, view)
	return RunResponse{View: &view}
}

// UpdateDraft 在任务契约未冻结前更新 draft.json。
func (s *WorkbenchService) UpdateDraft(req app.UpdateDraftRequest) RunResponse {
	start := time.Now()
	req.Source = "desktop"
	view, err := s.svc.UpdateDraft(context.Background(), req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("UpdateDraft", start, map[string]string{"run_dir": req.RunDir}, ae)
		return RunResponse{Error: ae}
	}
	s.traceCall("UpdateDraft", start, map[string]string{"run_dir": view.RunDir}, nil)
	s.emitEvent(eventWorkbenchUpdated, view)
	return RunResponse{View: &view}
}

// ListExtensions 返回工作台声明式扩展清单（面板与命令贡献点）。
func (s *WorkbenchService) ListExtensions() ExtensionsResponse {
	cat := s.svc.ListExtensions()
	return ExtensionsResponse{Catalog: &cat}
}

// ReadRepoGitGraph 直接读取项目仓库的只读 Git Graph（无需先创建运行任务）。
func (s *WorkbenchService) ReadRepoGitGraph(repo string, limit int) GitGraphResponse {
	start := time.Now()
	gv, err := s.svc.ReadRepoGitGraph(context.Background(), repo, limit)
	if err != nil {
		ae := toAppError("git", err)
		s.traceCall("ReadRepoGitGraph", start, map[string]string{"repo": repo}, ae)
		return GitGraphResponse{Error: ae}
	}
	s.traceCall("ReadRepoGitGraph", start, map[string]string{"repo": gv.Repo}, nil)
	return GitGraphResponse{Graph: &gv}
}

// CommitDetailResponse 封装单个提交完整正文、变更文件统计与 diff。
type CommitDetailResponse struct {
	Detail *app.CommitDetail `json:"detail,omitempty"`
	Error  *app.AppError     `json:"error,omitempty"`
}

// ReadCommitDetail 只读读取单个提交的完整正文、改动文件与 unified diff。
func (s *WorkbenchService) ReadCommitDetail(repo, runDir, sha string) CommitDetailResponse {
	start := time.Now()
	detail, err := s.svc.ReadCommitDetail(context.Background(), repo, runDir, sha)
	if err != nil {
		ae := toAppError("git", err)
		s.traceCall("ReadCommitDetail", start, map[string]string{"repo": repo, "sha": sha}, ae)
		return CommitDetailResponse{Error: ae}
	}
	s.traceCall("ReadCommitDetail", start, map[string]string{"sha": detail.ShortSHA}, nil)
	return CommitDetailResponse{Detail: &detail}
}

// DeleteRun 删除运行任务（deleteDisk=true 删除运行目录，false 则加入 hidden_runs 不再复活）。
func (s *WorkbenchService) DeleteRun(runDir string, deleteDisk bool) SettingsResponse {
	start := time.Now()
	settings, err := s.svc.DeleteRun(context.Background(), runDir, deleteDisk)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("DeleteRun", start, map[string]string{"run_dir": runDir}, ae)
		return SettingsResponse{Error: ae}
	}
	s.traceCall("DeleteRun", start, map[string]string{"run_dir": runDir}, nil)
	return SettingsResponse{Settings: &settings}
}

// WriteWorkspaceFile 安全写回仓库内文本文件（如 Markdown）。
func (s *WorkbenchService) WriteWorkspaceFile(req app.WriteFileRequest) FileContentResponse {
	start := time.Now()
	file, err := s.svc.WriteWorkspaceFile(req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("WriteWorkspaceFile", start, map[string]string{"repo": req.Repo, "path": req.Path}, ae)
		return FileContentResponse{Error: ae}
	}
	s.traceCall("WriteWorkspaceFile", start, map[string]string{"path": req.Path}, nil)
	return FileContentResponse{File: &file}
}

// WorkingTreeDiffResponse 封装主工作区未提交改动 Diff 结果。
type WorkingTreeDiffResponse struct {
	Diff  *app.WorkingTreeDiffResult `json:"diff,omitempty"`
	Error *app.AppError              `json:"error,omitempty"`
}

// ReadWorkingTreeDiff 只读返回指定仓库主工作区相对 HEAD 的全部未提交改动。
func (s *WorkbenchService) ReadWorkingTreeDiff(req app.WorkingTreeDiffRequest) WorkingTreeDiffResponse {
	start := time.Now()
	diff, err := s.svc.ReadWorkingTreeDiff(context.Background(), req)
	if err != nil {
		ae := toAppError("git", err)
		s.traceCall("ReadWorkingTreeDiff", start, map[string]string{"repo": req.Repo}, ae)
		return WorkingTreeDiffResponse{Error: ae}
	}
	s.traceCall("ReadWorkingTreeDiff", start, map[string]string{"repo": diff.Repo}, nil)
	return WorkingTreeDiffResponse{Diff: &diff}
}

// DiscardWorkingTreeFile 安全放弃单个未提交文件改动，并返回刷新后的工作区 Diff。
func (s *WorkbenchService) DiscardWorkingTreeFile(req app.DiscardWorkingTreeFileRequest) WorkingTreeDiffResponse {
	start := time.Now()
	if err := s.svc.DiscardWorkingTreeFile(context.Background(), req); err != nil {
		ae := toAppError("git", err)
		s.traceCall("DiscardWorkingTreeFile", start, map[string]string{"repo": req.Repo, "path": req.Path}, ae)
		return WorkingTreeDiffResponse{Error: ae}
	}
	diff, err := s.svc.ReadWorkingTreeDiff(context.Background(), app.WorkingTreeDiffRequest{Repo: req.Repo})
	if err != nil {
		ae := toAppError("git", err)
		s.traceCall("DiscardWorkingTreeFile", start, map[string]string{"repo": req.Repo, "path": req.Path}, ae)
		return WorkingTreeDiffResponse{Error: ae}
	}
	s.traceCall("DiscardWorkingTreeFile", start, map[string]string{"repo": diff.Repo, "path": req.Path}, nil)
	return WorkingTreeDiffResponse{Diff: &diff}
}

// ReadRepoDiff 只读对比指定仓库中任意两个已提交 SHA（支流、main/HEAD 或历史提交）。
func (s *WorkbenchService) ReadRepoDiff(req app.RepoDiffRequest) DiffResponse {
	start := time.Now()
	diff, err := s.svc.ReadRepoDiff(context.Background(), req)
	if err != nil {
		ae := toAppError("git", err)
		s.traceCall("ReadRepoDiff", start, map[string]string{"repo": req.Repo, "from": req.FromSHA, "to": req.ToSHA}, ae)
		return DiffResponse{Error: ae}
	}
	s.traceCall("ReadRepoDiff", start, map[string]string{"repo": diff.RunDir, "from": diff.FromSHA, "to": diff.ToSHA}, nil)
	return DiffResponse{Diff: &diff}
}
