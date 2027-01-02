package main

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (f *wireFakeBackend) ReadWorkingTreeDiff(_ context.Context, req app.WorkingTreeDiffRequest) (app.WorkingTreeDiffResult, error) {
	return app.WorkingTreeDiffResult{Repo: req.Repo}, nil
}

func (f *wireFakeBackend) ExportSessionMarkdown(req app.ExportSessionMarkdownRequest) (app.ExportSessionMarkdownResult, error) {
	return app.ExportSessionMarkdownResult{
		Filename: "dfs-flow-wire.md",
		Title:    "wire",
		Format:   req.Format,
		Markdown: "# wire\n",
	}, nil
}

func (f *wireFakeBackend) DiscardWorkingTreeFile(context.Context, app.DiscardWorkingTreeFileRequest) error {
	return nil
}

func (f *wireFakeBackend) ReadRepoDiff(context.Context, app.RepoDiffRequest) (app.DiffView, error) {
	return app.DiffView{}, nil
}

func (f *wireFakeBackend) ReadRepoGitGraph(_ context.Context, repo string, _ int) (app.GitGraphView, error) {
	return app.GitGraphView{Repo: repo}, nil
}

func (f *wireFakeBackend) ReadCommitDetail(context.Context, string, string) (app.CommitDetail, error) {
	return app.CommitDetail{}, nil
}

func (f *wireFakeBackend) ListWorkspaceFiles(app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error) {
	return app.WorkspaceFilesResult{}, nil
}

func (f *wireFakeBackend) ReadWorkspaceFile(app.ReadFileRequest) (app.FileContentView, error) {
	return app.FileContentView{}, nil
}

func (f *wireFakeBackend) WriteWorkspaceFile(app.WriteFileRequest) (app.FileContentView, error) {
	return app.FileContentView{}, nil
}

func (f *wireFakeBackend) ListExtensions() app.ExtensionCatalog { return app.ExtensionCatalog{} }

func (f *wireFakeBackend) InspectAcceptance(app.InspectAcceptanceRequest) (app.AcceptanceView, error) {
	return app.AcceptanceView{}, nil
}

func (f *wireFakeBackend) ConfirmAcceptanceSpec(app.ConfirmAcceptanceSpecRequest) (app.AcceptanceView, error) {
	return app.AcceptanceView{}, nil
}

func (f *wireFakeBackend) ConfirmManualCriterion(app.ConfirmManualCriterionRequest) (app.AcceptanceView, error) {
	return app.AcceptanceView{}, nil
}

func (f *wireFakeBackend) ReadAcceptanceCriterionLog(app.ReadAcceptanceCriterionLogRequest) (app.AcceptanceCriterionLogView, error) {
	return app.AcceptanceCriterionLogView{}, nil
}

func (f *wireFakeBackend) VerifyTributaryAcceptance(context.Context, app.VerifyTributaryAcceptanceRequest) (app.AcceptanceView, error) {
	return app.AcceptanceView{}, nil
}

func (f *wireFakeBackend) InspectGuardState(string, string) (app.GuardStateView, error) {
	return app.GuardStateView{}, nil
}

func (f *wireFakeBackend) RevokeCapability(context.Context, app.RevokeCapabilityRequest) (app.GuardStateView, error) {
	return app.GuardStateView{}, nil
}

func (f *wireFakeBackend) ResolveGuardApproval(context.Context, app.ResolveGuardApprovalRequest) (app.GuardStateView, error) {
	return app.GuardStateView{}, nil
}

func (f *wireFakeBackend) RunTributaryReview(context.Context, app.RunTributaryReviewRequest) (app.RunTributaryReviewResult, error) {
	return app.RunTributaryReviewResult{}, nil
}

func (f *wireFakeBackend) ExportHandoffEnvelope(context.Context, app.ExportHandoffRequest) (app.ExportHandoffResult, error) {
	return app.ExportHandoffResult{}, nil
}

func (f *wireFakeBackend) PreviewHandoffEnvelope(context.Context, app.PreviewHandoffRequest) (app.PreviewHandoffResult, error) {
	return app.PreviewHandoffResult{}, nil
}

func (f *wireFakeBackend) ListHandoffEnvelopes(string, string) (app.ListHandoffsResult, error) {
	return app.ListHandoffsResult{}, nil
}

func (f *wireFakeBackend) RevokeHandoffAcceptance(context.Context, app.RevokeHandoffRequest) (workflow.HandoffLedger, error) {
	return workflow.HandoffLedger{}, nil
}

func (f *wireFakeBackend) AcceptHandoffEnvelope(context.Context, app.AcceptHandoffRequest) (app.AcceptHandoffResult, error) {
	return app.AcceptHandoffResult{}, nil
}

func (f *wireFakeBackend) ReconcileTributaryAttempt(context.Context, string, string) (app.ReconcileTributaryResult, error) {
	return app.ReconcileTributaryResult{}, nil
}

func (f *wireFakeBackend) ClaimRecoveredCandidate(context.Context, app.ClaimRecoveredCandidateRequest) (app.ReconcileTributaryResult, error) {
	return app.ReconcileTributaryResult{}, nil
}

func (f *wireFakeBackend) AbandonUnconfirmedAttempt(context.Context, app.AbandonUnconfirmedAttemptRequest) (app.ReconcileTributaryResult, error) {
	return app.ReconcileTributaryResult{}, nil
}

func (f *wireFakeBackend) CheckSystemicIssueDuplicates(context.Context, app.CheckSystemicIssueDuplicatesRequest) (app.CheckSystemicIssueDuplicatesResult, error) {
	return app.CheckSystemicIssueDuplicatesResult{}, nil
}

func (f *wireFakeBackend) ListAgents(context.Context) (app.AgentsCatalogResult, error) {
	return app.AgentsCatalogResult{}, nil
}

func (f *wireFakeBackend) RefreshAgents(context.Context) (app.AgentsCatalogResult, error) {
	return app.AgentsCatalogResult{}, nil
}

func (f *wireFakeBackend) SaveCustomAgent(context.Context, app.AgentProfile) (app.AgentsCatalogResult, error) {
	return app.AgentsCatalogResult{}, nil
}

func (f *wireFakeBackend) DeleteCustomAgent(context.Context, string) (app.AgentsCatalogResult, error) {
	return app.AgentsCatalogResult{}, nil
}

func (f *wireFakeBackend) DeleteCustomAgentWithFallback(context.Context, string, string) (app.AgentsCatalogResult, error) {
	return app.AgentsCatalogResult{}, nil
}

func (f *wireFakeBackend) TestAgentConnection(context.Context, string) (app.AgentEntry, error) {
	return app.AgentEntry{}, nil
}

func (f *wireFakeBackend) UpdateDefaultRoles(context.Context, workflow.RoleBindings) (app.AgentsCatalogResult, error) {
	return app.AgentsCatalogResult{}, nil
}

func (f *wireFakeBackend) UpdateSettings(app.UpdateSettingsRequest) (app.WorkbenchSettings, error) {
	return app.WorkbenchSettings{}, nil
}

func (f *wireFakeBackend) RecordDiagEvent(app.DiagLogEntry) {}

func (f *wireFakeBackend) ReadDiagLog(app.DiagLogReadRequest) (app.DiagLogView, error) {
	return app.DiagLogView{}, nil
}

func (f *wireFakeBackend) ExportDiagLog(string) (app.DiagLogExportResult, error) {
	return app.DiagLogExportResult{}, nil
}

func (f *wireFakeBackend) WarmSessionControls(context.Context, string, string, string) (workflow.SessionControlsSnapshot, error) {
	return workflow.SessionControlsSnapshot{}, nil
}

func (f *wireFakeBackend) GetSessionControls(string, string) workflow.SessionControlsSnapshot {
	return workflow.SessionControlsSnapshot{}
}

func (f *wireFakeBackend) SetSessionConfigOption(context.Context, string, string, string, string) (workflow.SessionControlsSnapshot, error) {
	return workflow.SessionControlsSnapshot{}, nil
}

func (f *wireFakeBackend) SetSessionMode(context.Context, string, string, string) (workflow.SessionControlsSnapshot, error) {
	return workflow.SessionControlsSnapshot{}, nil
}

func (f *wireFakeBackend) SubscribeSessionControls(string, string) (<-chan workflow.SessionControlsSnapshot, func()) {
	ch := make(chan workflow.SessionControlsSnapshot)
	close(ch)
	return ch, func() {}
}

func (f *wireFakeBackend) ListPendingPermissions(string) []workflow.PermissionPrompt { return nil }

func (f *wireFakeBackend) RespondPermission(string, string, bool) error { return nil }

func (f *wireFakeBackend) SubscribePermissionPrompts(string) (<-chan []workflow.PermissionPrompt, func()) {
	ch := make(chan []workflow.PermissionPrompt)
	close(ch)
	return ch, func() {}
}

func (f *wireFakeBackend) ListAllPendingPermissions() []workflow.PermissionPrompt { return nil }

func (f *wireFakeBackend) SubscribeAllPermissionPrompts() (<-chan []workflow.PermissionPrompt, func()) {
	ch := make(chan []workflow.PermissionPrompt)
	close(ch)
	return ch, func() {}
}
func (f *wireFakeBackend) SpeechAvailability(string, string) workflow.SpeechStatus {
	return workflow.SpeechStatus{}
}
func (f *wireFakeBackend) StartVoiceRecording(context.Context, string, string, func(float32)) (string, error) {
	return "rec-fake", nil
}
func (f *wireFakeBackend) StopVoiceRecordingAndTranscribe(context.Context, string) (workflow.SpeechTranscribeResult, error) {
	return workflow.SpeechTranscribeResult{}, nil
}
func (f *wireFakeBackend) CancelVoiceRecording(string) {}
func (f *wireFakeBackend) ListSpeechModels() []workflow.SpeechModelInfo {
	return nil
}
func (f *wireFakeBackend) DownloadSpeechModel(context.Context, string, func(workflow.SpeechDownloadProgress)) (workflow.SpeechModelInfo, error) {
	return workflow.SpeechModelInfo{}, nil
}
func (f *wireFakeBackend) DeleteSpeechModel(string) error { return nil }

func (f *wireFakeBackend) UpdateSessionMeta(app.UpdateSessionMetaRequest) (app.SessionView, error) {
	return app.SessionView{}, nil
}
func (f *wireFakeBackend) StageWorkingTreeFile(context.Context, app.WorkingTreeFileActionRequest) error {
	return nil
}
func (f *wireFakeBackend) UnstageWorkingTreeFile(context.Context, app.WorkingTreeFileActionRequest) error {
	return nil
}
func (f *wireFakeBackend) ApplyWorkingTreePatch(context.Context, app.WorkingTreePatchRequest) error {
	return nil
}
func (f *wireFakeBackend) InspectRepoPRStatus(context.Context, string) (app.RepoPRStatus, error) {
	return app.RepoPRStatus{}, nil
}
func (f *wireFakeBackend) BuildSanitizedPRDraft(context.Context, string) (string, error) {
	return "", nil
}
func (f *wireFakeBackend) StageAllWorkingTree(context.Context, string) error   { return nil }
func (f *wireFakeBackend) UnstageAllWorkingTree(context.Context, string) error { return nil }
func (f *wireFakeBackend) CommitStagedChanges(context.Context, app.CommitWorkingTreeRequest) (app.CommitWorkingTreeResult, error) {
	return app.CommitWorkingTreeResult{}, nil
}
func (f *wireFakeBackend) StartInteractiveCommand(context.Context, app.StartInteractiveCommandRequest) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
