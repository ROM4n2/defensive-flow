package bridge

import (
	"context"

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
	res, err := s.svc.SaveCustomAgent(context.Background(), prof)
	if err != nil {
		return AgentsCatalogResponse{Error: toAppError("input", err)}
	}
	return AgentsCatalogResponse{Result: &res}
}

// DeleteCustomAgent 删除自定义 Agent 配置。
func (s *WorkbenchService) DeleteCustomAgent(id string) AgentsCatalogResponse {
	res, err := s.svc.DeleteCustomAgent(context.Background(), id)
	if err != nil {
		return AgentsCatalogResponse{Error: toAppError("input", err)}
	}
	return AgentsCatalogResponse{Result: &res}
}

// UpdateDefaultRoles 校验并持久化默认角色绑定。
func (s *WorkbenchService) UpdateDefaultRoles(roles workflow.RoleBindings) AgentsCatalogResponse {
	res, err := s.svc.UpdateDefaultRoles(context.Background(), roles)
	if err != nil {
		return AgentsCatalogResponse{Error: toAppError("input", err)}
	}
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
	key, err := normalizeRunKey(req.RunDir)
	if err != nil {
		return RoleMessageResponse{Error: newBridgeError("input", "运行目录路径无效", err.Error(), false)}
	}
	req.Source = "desktop"

	ctx, cancel := context.WithCancelCause(context.Background())
	entry := &activeStep{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	if _, busy := s.active[key]; busy {
		s.mu.Unlock()
		cancel(nil)
		return RoleMessageResponse{Error: newBridgeError("run_locked", "当前桌面窗口已有运行中的步骤，请等待完成或先中止", key, true)}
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
		return RoleMessageResponse{Error: toAppError("executor", sendErr)}
	}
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
	res, err := s.svc.OpenWorktreeTerminal(context.Background(), req)
	if err != nil {
		return TerminalLaunchResponse{Error: toAppError("environment", err)}
	}
	return TerminalLaunchResponse{Launch: &res}
}
