package controller

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ProjectSessionBackend 收窄项目、会话、支流与权威快照相关 L2 端口。
type ProjectSessionBackend interface {
	ListProjects(ctx context.Context, repoFilter string) (app.ListProjectsResult, error)
	AddProject(ctx context.Context, repoPath string) (app.ProjectInfo, error)
	RemoveProject(repoPath string) (app.WorkbenchSettings, error)
	InspectProject(ctx context.Context, repoPath string) (app.ProjectInfo, error)
	GetSettings() (app.WorkbenchSettings, error)
	ProbeAgents(ctx context.Context) []app.AgentAvailability
	CreateSession(ctx context.Context, req app.CreateSessionRequest) (app.SessionView, error)
	ListSessions(repoFilter string) (app.ListSessionsResult, error)
	InspectSession(sessionID string) (app.SessionView, error)
	UpdateSessionMeta(req app.UpdateSessionMetaRequest) (app.SessionView, error)
	ExportSessionMarkdown(req app.ExportSessionMarkdownRequest) (app.ExportSessionMarkdownResult, error)
	SearchSessions(ctx context.Context, req app.SearchSessionsRequest) (app.SearchSessionsResult, error)
	ForkSession(ctx context.Context, req app.ForkSessionRequest) (app.ForkSessionResult, error)
	ListRemoteACPSessions(ctx context.Context, req app.ListRemoteACPSessionsRequest) (app.ListRemoteACPSessionsResult, error)
	ListExternalSessions(ctx context.Context, req app.ListExternalSessionsRequest) (app.ListExternalSessionsResult, error)
	AttachRemoteACPSession(ctx context.Context, req app.AttachRemoteACPSessionRequest) (app.SessionView, error)
	SendSessionMessage(ctx context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error)
	CancelSessionTurn(sessionID string) bool
	DeleteSession(ctx context.Context, sessionID string) error
	CloseSessions(ctx context.Context)
	StartTributary(ctx context.Context, req app.StartTributaryRequest) (app.StartTributaryResult, error)
	InspectTributary(sessionID, tribID string) (app.TributaryView, error)
	SendTributaryMessage(ctx context.Context, req app.SendTributaryMessageRequest) (app.SendTributaryMessageResult, error)
	CancelTributaryTurn(sessionID, tribID string) bool
	RunTributaryVerify(ctx context.Context, req app.RunTributaryVerifyRequest) (app.RunTributaryVerifyResult, error)
	AbsorbTributaryToMain(sessionID, tribID string) (app.AbsorbTributaryResult, error)
	UpdateBranchProposalStatus(sessionID, messageID, proposalID, status, tribID string) (app.SessionView, error)
	GetSessionSnapshot(ctx context.Context, sessionID string) (workflow.SessionSnapshot, error)
	SubscribeStateEvents(sessionID string) (<-chan workflow.StateDeltaEvent, func())
	OpenWorktreeTerminal(ctx context.Context, req app.OpenTerminalRequest) (app.TerminalLaunchResult, error)
}

// InspectorBackend 收窄右栏检查器（Diff、Git Graph、文件与扩展目录）相关 L2 端口。
type InspectorBackend interface {
	ReadWorkingTreeDiff(ctx context.Context, req app.WorkingTreeDiffRequest) (app.WorkingTreeDiffResult, error)
	DiscardWorkingTreeFile(ctx context.Context, req app.DiscardWorkingTreeFileRequest) error
	StageWorkingTreeFile(ctx context.Context, req app.WorkingTreeFileActionRequest) error
	UnstageWorkingTreeFile(ctx context.Context, req app.WorkingTreeFileActionRequest) error
	ApplyWorkingTreePatch(ctx context.Context, req app.WorkingTreePatchRequest) error
	InspectRepoPRStatus(ctx context.Context, repo string) (app.RepoPRStatus, error)
	BuildSanitizedPRDraft(ctx context.Context, repo string) (string, error)
	StageAllWorkingTree(ctx context.Context, repo string) error
	UnstageAllWorkingTree(ctx context.Context, repo string) error
	CommitStagedChanges(ctx context.Context, req app.CommitWorkingTreeRequest) (app.CommitWorkingTreeResult, error)
	ListBranches(ctx context.Context, repo string) (app.ListBranchesResult, error)
	SwitchBranch(ctx context.Context, req app.SwitchBranchRequest) (app.ListBranchesResult, error)
	CreateBranch(ctx context.Context, req app.CreateBranchRequest) (app.ListBranchesResult, error)
	ListStashes(ctx context.Context, repo string) (app.ListStashesResult, error)
	PushStash(ctx context.Context, req app.PushStashRequest) (app.ListStashesResult, error)
	ApplyStash(ctx context.Context, req app.StashActionRequest) (app.ListStashesResult, error)
	PopStash(ctx context.Context, req app.StashActionRequest) (app.ListStashesResult, error)
	DropStash(ctx context.Context, req app.StashActionRequest) (app.ListStashesResult, error)
	ListRepoWorktrees(ctx context.Context, repo string) (app.ListRepoWorktreesResult, error)
	RemoveRepoWorktree(ctx context.Context, req app.RemoveRepoWorktreeRequest) (app.ListRepoWorktreesResult, error)
	PruneRepoWorktrees(ctx context.Context, repo string) (app.PruneRepoWorktreesResult, error)
	ReadRepoDiff(ctx context.Context, req app.RepoDiffRequest) (app.DiffView, error)
	ReadRepoGitGraph(ctx context.Context, repo string, limit int) (app.GitGraphView, error)
	ReadCommitDetail(ctx context.Context, repo, sha string) (app.CommitDetail, error)
	ListWorkspaceFiles(req app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error)
	ReadWorkspaceFile(req app.ReadFileRequest) (app.FileContentView, error)
	WriteWorkspaceFile(req app.WriteFileRequest) (app.FileContentView, error)
	ListExtensions() app.ExtensionCatalog
}

// DeliveryBackend 收窄独立验收、守卫审批、只读评审、异常恢复与跨 Agent 交接相关 L2 端口。
type DeliveryBackend interface {
	InspectAcceptance(req app.InspectAcceptanceRequest) (app.AcceptanceView, error)
	ConfirmAcceptanceSpec(req app.ConfirmAcceptanceSpecRequest) (app.AcceptanceView, error)
	ConfirmManualCriterion(req app.ConfirmManualCriterionRequest) (app.AcceptanceView, error)
	ReadAcceptanceCriterionLog(req app.ReadAcceptanceCriterionLogRequest) (app.AcceptanceCriterionLogView, error)
	VerifyTributaryAcceptance(ctx context.Context, req app.VerifyTributaryAcceptanceRequest) (app.AcceptanceView, error)
	InspectGuardState(sessionID, tribID string) (app.GuardStateView, error)
	RevokeCapability(ctx context.Context, req app.RevokeCapabilityRequest) (app.GuardStateView, error)
	ResolveGuardApproval(ctx context.Context, req app.ResolveGuardApprovalRequest) (app.GuardStateView, error)
	RunTributaryReview(ctx context.Context, req app.RunTributaryReviewRequest) (app.RunTributaryReviewResult, error)
	ExportHandoffEnvelope(ctx context.Context, req app.ExportHandoffRequest) (app.ExportHandoffResult, error)
	PreviewHandoffEnvelope(ctx context.Context, req app.PreviewHandoffRequest) (app.PreviewHandoffResult, error)
	ListHandoffEnvelopes(sessionID, tribID string) (app.ListHandoffsResult, error)
	RevokeHandoffAcceptance(ctx context.Context, req app.RevokeHandoffRequest) (workflow.HandoffLedger, error)
	AcceptHandoffEnvelope(ctx context.Context, req app.AcceptHandoffRequest) (app.AcceptHandoffResult, error)
	ReconcileTributaryAttempt(ctx context.Context, sessionID, tribID string) (app.ReconcileTributaryResult, error)
	ClaimRecoveredCandidate(ctx context.Context, req app.ClaimRecoveredCandidateRequest) (app.ReconcileTributaryResult, error)
	AbandonUnconfirmedAttempt(ctx context.Context, req app.AbandonUnconfirmedAttemptRequest) (app.ReconcileTributaryResult, error)
	CheckSystemicIssueDuplicates(ctx context.Context, req app.CheckSystemicIssueDuplicatesRequest) (app.CheckSystemicIssueDuplicatesResult, error)
}

// AdminBackend 收窄 Agent 管理、工作台设置与诊断日志相关 L2 端口。
type AdminBackend interface {
	ListAgents(ctx context.Context) (app.AgentsCatalogResult, error)
	RefreshAgents(ctx context.Context) (app.AgentsCatalogResult, error)
	SaveCustomAgent(ctx context.Context, prof app.AgentProfile) (app.AgentsCatalogResult, error)
	DeleteCustomAgent(ctx context.Context, id string) (app.AgentsCatalogResult, error)
	DeleteCustomAgentWithFallback(ctx context.Context, id, fallbackID string) (app.AgentsCatalogResult, error)
	TestAgentConnection(ctx context.Context, profileID string) (app.AgentEntry, error)
	UpdateDefaultRoles(ctx context.Context, roles workflow.RoleBindings) (app.AgentsCatalogResult, error)
	UpdateSettings(req app.UpdateSettingsRequest) (app.WorkbenchSettings, error)
	RecordDiagEvent(entry app.DiagLogEntry)
	ReadDiagLog(req app.DiagLogReadRequest) (app.DiagLogView, error)
	ExportDiagLog(destPath string) (app.DiagLogExportResult, error)
}

// SessionControlsBackend 收窄会话原生控制能力（预连接、斜杠命令、模型/思考等级/模式切换与用量）端口。
type SessionControlsBackend interface {
	WarmSessionControls(ctx context.Context, sessionID, laneID, profileOverride string) (workflow.SessionControlsSnapshot, error)
	GetSessionControls(sessionID, laneID string) workflow.SessionControlsSnapshot
	SetSessionConfigOption(ctx context.Context, sessionID, laneID, configID, value string) (workflow.SessionControlsSnapshot, error)
	SetSessionMode(ctx context.Context, sessionID, laneID, modeID string) (workflow.SessionControlsSnapshot, error)
	SubscribeSessionControls(sessionID, laneID string) (<-chan workflow.SessionControlsSnapshot, func())
	ListPendingPermissions(sessionID string) []workflow.PermissionPrompt
	RespondPermission(reqID, optionID string, cancelled bool) error
	SubscribePermissionPrompts(sessionID string) (<-chan []workflow.PermissionPrompt, func())
	ListAllPendingPermissions() []workflow.PermissionPrompt
	SubscribeAllPermissionPrompts() (<-chan []workflow.PermissionPrompt, func())
}

// SpeechBackend 收窄语音听写可用性、录音控制、转写与本地模型管理端口。
type SpeechBackend interface {
	SpeechAvailability(sessionID, laneID string) workflow.SpeechStatus
	StartVoiceRecording(ctx context.Context, sessionID, laneID string, onLevel func(float32)) (string, error)
	StopVoiceRecordingAndTranscribe(ctx context.Context, recID string) (workflow.SpeechTranscribeResult, error)
	CancelVoiceRecording(recID string)
	ListSpeechModels() []workflow.SpeechModelInfo
	DownloadSpeechModel(ctx context.Context, modelID string, onProgress func(workflow.SpeechDownloadProgress)) (workflow.SpeechModelInfo, error)
	DeleteSpeechModel(modelID string) error
}

// DFSToolchainBackend 收窄可选 dfs-cli 回执观测、受限执行与 .dfs.toml 初始化端口（零硬依赖，绝不替代 A1 验收）。
type DFSToolchainBackend interface {
	InspectDFSStatus(ctx context.Context, repo string) (app.DFSRepoStatus, error)
	RunDFSCommand(ctx context.Context, req app.RunDFSCommandRequest) (app.DFSCommandResult, error)
	PreviewDFSToml(ctx context.Context, repo string) (app.PreviewDFSTomlResult, error)
	WriteDFSToml(ctx context.Context, req app.WriteDFSTomlRequest) (app.DFSRepoStatus, error)
}

// InteractiveTerminalBackend 收窄受控交互式 ConPTY 终端接管与解绑端口（FLOW-C2 / #16）。
type InteractiveTerminalBackend interface {
	StartInteractiveCommand(ctx context.Context, req app.StartInteractiveCommandRequest) (workflow.InteractiveTerminalSnapshot, error)
	ListInteractiveTerminals() []workflow.InteractiveTerminalSnapshot
	InspectInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error)
	TakeOverInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error)
	HandBackInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error)
	CancelInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error)
	AttachInteractiveViewer(id string) (app.InteractiveViewerConn, workflow.InteractiveTerminalSnapshot, error)
	SubscribeInteractiveTerminal(id string) (<-chan workflow.InteractiveTerminalSnapshot, func(), error)
}

// Backend 组合控制器依赖的全部 L2 app.Service 端口，严禁穿透 L1 叶子包。
type Backend interface {
	ProjectSessionBackend
	InspectorBackend
	DeliveryBackend
	AdminBackend
	SessionControlsBackend
	SpeechBackend
	DFSToolchainBackend
	InteractiveTerminalBackend
	QuotaBackend
	SideChatBackend
}

var _ Backend = (*app.Service)(nil)
