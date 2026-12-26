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
