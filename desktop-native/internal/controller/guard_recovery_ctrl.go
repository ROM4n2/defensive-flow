package controller

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// InspectGuardState 返回只读的支流守卫状态、生效撤权表与最近裁决记录。
func (c *WorkbenchController) InspectGuardState(sessionID, tribID string) (app.GuardStateView, error) {
	view, err := c.svc.InspectGuardState(sessionID, tribID)
	if err != nil {
		ae := toAppError("internal", err)
		c.emitErr(ae)
		return app.GuardStateView{}, ae
	}
	return view, nil
}

// ResolveGuardApproval 提交对单条 pending guard_approval 的人工决议并只读刷新权威快照。
func (c *WorkbenchController) ResolveGuardApproval(req app.ResolveGuardApprovalRequest) (app.GuardStateView, error) {
	c.ensureStateSubscription(req.SessionID)
	view, err := c.svc.ResolveGuardApproval(c.ctx, app.ResolveGuardApprovalRequest{
		SessionID:     req.SessionID,
		TributaryID:   req.TributaryID,
		ActionID:      req.ActionID,
		AttemptID:     req.AttemptID,
		PolicyVersion: req.PolicyVersion,
		Allow:         req.Allow,
		Reason:        req.Reason,
	})
	if err != nil {
		ae := toAppError("internal", err)
		c.emitErr(ae)
		return app.GuardStateView{}, ae
	}
	_, _ = c.LoadSessionSnapshot(req.SessionID)
	return view, nil
}

// RevokeCapability 持久化撤销支流指定能力并只读刷新权威快照。
func (c *WorkbenchController) RevokeCapability(req app.RevokeCapabilityRequest) (app.GuardStateView, error) {
	c.ensureStateSubscription(req.SessionID)
	view, err := c.svc.RevokeCapability(c.ctx, req)
	if err != nil {
		ae := toAppError("internal", err)
		c.emitErr(ae)
		return app.GuardStateView{}, ae
	}
	_, _ = c.LoadSessionSnapshot(req.SessionID)
	return view, nil
}

// RunTributaryReview 在独立干净检出上运行强制只读 Reviewer（纳入 StepTracker）。
func (c *WorkbenchController) RunTributaryReview(req app.RunTributaryReviewRequest) (app.RunTributaryReviewResult, error) {
	if c.isClosed() {
		return app.RunTributaryReviewResult{}, toAppError("executor", context.Canceled)
	}
	key := TributaryKey(req.SessionID, req.TributaryID) + ":review"
	ctx, _, done, ok := c.steps.Start(key)
	if !ok {
		if c.isClosed() {
			return app.RunTributaryReviewResult{}, toAppError("executor", context.Canceled)
		}
		ae := app.NormalizeAppError(&app.AppError{
			Code:      "run_locked",
			Message:   "当前支流只读评审正在执行中，请勿重复触发",
			Retryable: true,
		})
		c.emitErr(ae)
		return app.RunTributaryReviewResult{}, ae
	}
	defer done()

	c.ensureStateSubscription(req.SessionID)
	res, err := c.svc.RunTributaryReview(ctx, req)
	if err != nil {
		ae := toAppError("internal", err)
		c.emitErr(ae)
		return app.RunTributaryReviewResult{}, ae
	}
	_, _ = c.LoadSessionSnapshot(req.SessionID)
	return res, nil
}

// ReconcileTributaryAttempt 按确定性规则幂等核对检查点现场，零自动重派并刷新只读快照。
func (c *WorkbenchController) ReconcileTributaryAttempt(sessionID, tribID string) (app.ReconcileTributaryResult, error) {
	c.ensureStateSubscription(sessionID)
	res, err := c.svc.ReconcileTributaryAttempt(c.ctx, sessionID, tribID)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.ReconcileTributaryResult{}, ae
	}
	if res.View.Tributary.ID != "" {
		c.emitTributaryUpdated(res.View)
	}
	_, _ = c.LoadSessionSnapshot(sessionID)
	return res, nil
}

// ClaimRecoveredCandidate 人工认领干净候选提交并刷新只读快照，零自动重派。
func (c *WorkbenchController) ClaimRecoveredCandidate(req app.ClaimRecoveredCandidateRequest) (app.ReconcileTributaryResult, error) {
	c.ensureStateSubscription(req.SessionID)
	res, err := c.svc.ClaimRecoveredCandidate(c.ctx, app.ClaimRecoveredCandidateRequest{
		SessionID:   req.SessionID,
		TributaryID: req.TributaryID,
		AttemptID:   req.AttemptID,
		Note:        req.Note,
	})
	if err != nil {
		ae := toAppError("drift", err)
		c.emitErr(ae)
		return app.ReconcileTributaryResult{}, ae
	}
	if res.View.Tributary.ID != "" {
		c.emitTributaryUpdated(res.View)
	}
	_, _ = c.LoadSessionSnapshot(req.SessionID)
	return res, nil
}

// AbandonUnconfirmedAttempt 显式放弃待确认/中断尝试（保留现场）并刷新只读快照，零自动重派。
func (c *WorkbenchController) AbandonUnconfirmedAttempt(req app.AbandonUnconfirmedAttemptRequest) (app.ReconcileTributaryResult, error) {
	c.ensureStateSubscription(req.SessionID)
	res, err := c.svc.AbandonUnconfirmedAttempt(c.ctx, app.AbandonUnconfirmedAttemptRequest{
		SessionID:   req.SessionID,
		TributaryID: req.TributaryID,
		AttemptID:   req.AttemptID,
		Reason:      req.Reason,
	})
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.ReconcileTributaryResult{}, ae
	}
	if res.View.Tributary.ID != "" {
		c.emitTributaryUpdated(res.View)
	}
	_, _ = c.LoadSessionSnapshot(req.SessionID)
	return res, nil
}
