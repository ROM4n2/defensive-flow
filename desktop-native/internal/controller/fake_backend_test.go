package controller

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (f *fakeBackend) ReadWorkingTreeDiff(ctx context.Context, req app.WorkingTreeDiffRequest) (app.WorkingTreeDiffResult, error) {
	if f.wtDiffFn != nil {
		return f.wtDiffFn(ctx, req)
	}
	return app.WorkingTreeDiffResult{Repo: req.Repo}, nil
}

func (f *fakeBackend) ExportSessionMarkdown(req app.ExportSessionMarkdownRequest) (app.ExportSessionMarkdownResult, error) {
	return app.ExportSessionMarkdownResult{
		Filename: "dfs-flow-fake.md",
		Title:    "fake",
		Format:   req.Format,
		Markdown: "# fake\n",
	}, nil
}

func (f *fakeBackend) DiscardWorkingTreeFile(ctx context.Context, req app.DiscardWorkingTreeFileRequest) error {
	if f.discardFn != nil {
		return f.discardFn(ctx, req)
	}
	return nil
}

func (f *fakeBackend) ReadRepoDiff(context.Context, app.RepoDiffRequest) (app.DiffView, error) {
	return app.DiffView{}, nil
}

func (f *fakeBackend) ReadRepoGitGraph(context.Context, string, int) (app.GitGraphView, error) {
	return app.GitGraphView{}, nil
}

func (f *fakeBackend) ReadCommitDetail(context.Context, string, string) (app.CommitDetail, error) {
	return app.CommitDetail{}, nil
}

func (f *fakeBackend) ListWorkspaceFiles(app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error) {
	return app.WorkspaceFilesResult{}, nil
}

func (f *fakeBackend) ReadWorkspaceFile(app.ReadFileRequest) (app.FileContentView, error) {
	return app.FileContentView{}, nil
}

func (f *fakeBackend) WriteWorkspaceFile(app.WriteFileRequest) (app.FileContentView, error) {
	return app.FileContentView{}, nil
}

func (f *fakeBackend) ListExtensions() app.ExtensionCatalog {
	if f.extFn != nil {
		return f.extFn()
	}
	return app.ExtensionCatalog{}
}

func (f *fakeBackend) InspectAcceptance(app.InspectAcceptanceRequest) (app.AcceptanceView, error) {
	return app.AcceptanceView{}, nil
}

func (f *fakeBackend) ConfirmAcceptanceSpec(app.ConfirmAcceptanceSpecRequest) (app.AcceptanceView, error) {
	return app.AcceptanceView{}, nil
}

func (f *fakeBackend) ConfirmManualCriterion(app.ConfirmManualCriterionRequest) (app.AcceptanceView, error) {
	return app.AcceptanceView{}, nil
}

func (f *fakeBackend) ReadAcceptanceCriterionLog(app.ReadAcceptanceCriterionLogRequest) (app.AcceptanceCriterionLogView, error) {
	return app.AcceptanceCriterionLogView{}, nil
}

func (f *fakeBackend) VerifyTributaryAcceptance(ctx context.Context, req app.VerifyTributaryAcceptanceRequest) (app.AcceptanceView, error) {
	if f.verifyAcceptFn != nil {
		return f.verifyAcceptFn(ctx, req)
	}
	return app.AcceptanceView{}, nil
}

func (f *fakeBackend) InspectGuardState(string, string) (app.GuardStateView, error) {
	return app.GuardStateView{}, nil
}

func (f *fakeBackend) RevokeCapability(context.Context, app.RevokeCapabilityRequest) (app.GuardStateView, error) {
	return app.GuardStateView{}, nil
}

func (f *fakeBackend) ResolveGuardApproval(ctx context.Context, req app.ResolveGuardApprovalRequest) (app.GuardStateView, error) {
	if f.resolveGuardFn != nil {
		return f.resolveGuardFn(ctx, req)
	}
	return app.GuardStateView{}, nil
}

func (f *fakeBackend) RunTributaryReview(context.Context, app.RunTributaryReviewRequest) (app.RunTributaryReviewResult, error) {
	return app.RunTributaryReviewResult{}, nil
}

func (f *fakeBackend) ExportHandoffEnvelope(context.Context, app.ExportHandoffRequest) (app.ExportHandoffResult, error) {
	return app.ExportHandoffResult{}, nil
}

func (f *fakeBackend) PreviewHandoffEnvelope(context.Context, app.PreviewHandoffRequest) (app.PreviewHandoffResult, error) {
	return app.PreviewHandoffResult{}, nil
}

func (f *fakeBackend) ListHandoffEnvelopes(string, string) (app.ListHandoffsResult, error) {
	return app.ListHandoffsResult{}, nil
}

func (f *fakeBackend) RevokeHandoffAcceptance(context.Context, app.RevokeHandoffRequest) (workflow.HandoffLedger, error) {
	return workflow.HandoffLedger{}, nil
}

func (f *fakeBackend) AcceptHandoffEnvelope(ctx context.Context, req app.AcceptHandoffRequest) (app.AcceptHandoffResult, error) {
	if f.acceptHandoffFn != nil {
		return f.acceptHandoffFn(ctx, req)
	}
	return app.AcceptHandoffResult{}, nil
}

func (f *fakeBackend) ReconcileTributaryAttempt(context.Context, string, string) (app.ReconcileTributaryResult, error) {
	return app.ReconcileTributaryResult{}, nil
}

func (f *fakeBackend) ClaimRecoveredCandidate(ctx context.Context, req app.ClaimRecoveredCandidateRequest) (app.ReconcileTributaryResult, error) {
	if f.claimFn != nil {
		return f.claimFn(ctx, req)
	}
	return app.ReconcileTributaryResult{}, nil
}

func (f *fakeBackend) AbandonUnconfirmedAttempt(ctx context.Context, req app.AbandonUnconfirmedAttemptRequest) (app.ReconcileTributaryResult, error) {
	if f.abandonFn != nil {
		return f.abandonFn(ctx, req)
	}
	return app.ReconcileTributaryResult{}, nil
}

func (f *fakeBackend) CheckSystemicIssueDuplicates(context.Context, app.CheckSystemicIssueDuplicatesRequest) (app.CheckSystemicIssueDuplicatesResult, error) {
	return app.CheckSystemicIssueDuplicatesResult{}, nil
}

func (f *fakeBackend) ListAgents(ctx context.Context) (app.AgentsCatalogResult, error) {
	if f.listAgentsFn != nil {
		return f.listAgentsFn(ctx)
	}
	return app.AgentsCatalogResult{}, nil
}

func (f *fakeBackend) RefreshAgents(ctx context.Context) (app.AgentsCatalogResult, error) {
	if f.refreshAgentsFn != nil {
		return f.refreshAgentsFn(ctx)
	}
	return app.AgentsCatalogResult{}, nil
}

func (f *fakeBackend) SaveCustomAgent(ctx context.Context, prof app.AgentProfile) (app.AgentsCatalogResult, error) {
	if f.saveAgentFn != nil {
		return f.saveAgentFn(ctx, prof)
	}
	return app.AgentsCatalogResult{}, nil
}

func (f *fakeBackend) DeleteCustomAgent(ctx context.Context, id string) (app.AgentsCatalogResult, error) {
	if f.delAgentFn != nil {
		return f.delAgentFn(ctx, id)
	}
	return app.AgentsCatalogResult{}, nil
}

func (f *fakeBackend) DeleteCustomAgentWithFallback(ctx context.Context, id, fallbackID string) (app.AgentsCatalogResult, error) {
	if f.delAgentFallbackFn != nil {
		return f.delAgentFallbackFn(ctx, id, fallbackID)
	}
	return app.AgentsCatalogResult{}, nil
}

func (f *fakeBackend) TestAgentConnection(ctx context.Context, profileID string) (app.AgentEntry, error) {
	if f.testAgentFn != nil {
		return f.testAgentFn(ctx, profileID)
	}
	return app.AgentEntry{}, nil
}

func (f *fakeBackend) UpdateDefaultRoles(ctx context.Context, roles workflow.RoleBindings) (app.AgentsCatalogResult, error) {
	if f.rolesFn != nil {
		return f.rolesFn(ctx, roles)
	}
	return app.AgentsCatalogResult{}, nil
}

func (f *fakeBackend) UpdateSettings(req app.UpdateSettingsRequest) (app.WorkbenchSettings, error) {
	if f.updateSettingsFn != nil {
		return f.updateSettingsFn(req)
	}
	return f.settings, nil
}

func (f *fakeBackend) RecordDiagEvent(entry app.DiagLogEntry) {
	if f.recordDiagFn != nil {
		f.recordDiagFn(entry)
	}
}

func (f *fakeBackend) ReadDiagLog(req app.DiagLogReadRequest) (app.DiagLogView, error) {
	if f.readDiagFn != nil {
		return f.readDiagFn(req)
	}
	return app.DiagLogView{}, nil
}

func (f *fakeBackend) ExportDiagLog(destPath string) (app.DiagLogExportResult, error) {
	if f.exportDiagFn != nil {
		return f.exportDiagFn(destPath)
	}
	return app.DiagLogExportResult{}, nil
}

func (f *fakeBackend) WarmSessionControls(context.Context, string, string, string) (workflow.SessionControlsSnapshot, error) {
	return workflow.SessionControlsSnapshot{}, nil
}

func (f *fakeBackend) GetSessionControls(string, string) workflow.SessionControlsSnapshot {
	return workflow.SessionControlsSnapshot{}
}

func (f *fakeBackend) SetSessionConfigOption(context.Context, string, string, string, string) (workflow.SessionControlsSnapshot, error) {
	return workflow.SessionControlsSnapshot{}, nil
}

func (f *fakeBackend) SetSessionMode(context.Context, string, string, string) (workflow.SessionControlsSnapshot, error) {
	return workflow.SessionControlsSnapshot{}, nil
}

func (f *fakeBackend) SubscribeSessionControls(string, string) (<-chan workflow.SessionControlsSnapshot, func()) {
	ch := make(chan workflow.SessionControlsSnapshot)
	close(ch)
	return ch, func() {}
}

func (f *fakeBackend) ListPendingPermissions(string) []workflow.PermissionPrompt { return nil }

func (f *fakeBackend) RespondPermission(string, string, bool) error { return nil }

func (f *fakeBackend) SubscribePermissionPrompts(string) (<-chan []workflow.PermissionPrompt, func()) {
	ch := make(chan []workflow.PermissionPrompt)
	close(ch)
	return ch, func() {}
}

func (f *fakeBackend) ListAllPendingPermissions() []workflow.PermissionPrompt { return nil }

func (f *fakeBackend) SubscribeAllPermissionPrompts() (<-chan []workflow.PermissionPrompt, func()) {
	ch := make(chan []workflow.PermissionPrompt)
	close(ch)
	return ch, func() {}
}
func (f *fakeBackend) SpeechAvailability(string, string) workflow.SpeechStatus {
	return workflow.SpeechStatus{}
}
func (f *fakeBackend) StartVoiceRecording(context.Context, string, string, func(float32)) (string, error) {
	return "rec-fake", nil
}
func (f *fakeBackend) StopVoiceRecordingAndTranscribe(context.Context, string) (workflow.SpeechTranscribeResult, error) {
	return workflow.SpeechTranscribeResult{}, nil
}
func (f *fakeBackend) CancelVoiceRecording(string) {}
func (f *fakeBackend) ListSpeechModels() []workflow.SpeechModelInfo {
	return nil
}
func (f *fakeBackend) DownloadSpeechModel(context.Context, string, func(workflow.SpeechDownloadProgress)) (workflow.SpeechModelInfo, error) {
	return workflow.SpeechModelInfo{}, nil
}
func (f *fakeBackend) DeleteSpeechModel(string) error { return nil }

func (f *fakeBackend) UpdateSessionMeta(app.UpdateSessionMetaRequest) (app.SessionView, error) {
	return app.SessionView{}, nil
}
func (f *fakeBackend) StageWorkingTreeFile(context.Context, app.WorkingTreeFileActionRequest) error {
	return nil
}
func (f *fakeBackend) UnstageWorkingTreeFile(context.Context, app.WorkingTreeFileActionRequest) error {
	return nil
}
func (f *fakeBackend) ApplyWorkingTreePatch(context.Context, app.WorkingTreePatchRequest) error {
	return nil
}
func (f *fakeBackend) InspectRepoPRStatus(context.Context, string) (app.RepoPRStatus, error) {
	return app.RepoPRStatus{}, nil
}
func (f *fakeBackend) BuildSanitizedPRDraft(context.Context, string) (string, error) {
	return "", nil
}
func (f *fakeBackend) StageAllWorkingTree(context.Context, string) error   { return nil }
func (f *fakeBackend) UnstageAllWorkingTree(context.Context, string) error { return nil }
func (f *fakeBackend) CommitStagedChanges(context.Context, app.CommitWorkingTreeRequest) (app.CommitWorkingTreeResult, error) {
	return app.CommitWorkingTreeResult{}, nil
}
func (f *fakeBackend) StartInteractiveCommand(context.Context, app.StartInteractiveCommandRequest) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
