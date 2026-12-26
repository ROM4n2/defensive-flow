package controller

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (c *WorkbenchController) refreshAfterAcceptanceMutation(sessionID, tribID string) {
	if tv, err := c.svc.InspectTributary(sessionID, tribID); err == nil {
		c.emitTributaryUpdated(tv)
	}
	if sv, err := c.svc.InspectSession(sessionID); err == nil {
		c.emitSessionUpdated(sv)
	}
	_, _ = c.LoadSessionSnapshot(sessionID)
}

// InspectAcceptance 读取支流当前或指定历史版本的验收规约与证据视图。
func (c *WorkbenchController) InspectAcceptance(req app.InspectAcceptanceRequest) (app.AcceptanceView, error) {
	view, err := c.svc.InspectAcceptance(req)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.AcceptanceView{}, ae
	}
	return view, nil
}

// ConfirmAcceptanceSpec 确认并排他落盘新版本只读验收规约，随后刷新支流、会话与权威快照。
func (c *WorkbenchController) ConfirmAcceptanceSpec(req app.ConfirmAcceptanceSpecRequest) (app.AcceptanceView, error) {
	view, err := c.svc.ConfirmAcceptanceSpec(req)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.AcceptanceView{}, ae
	}
	c.refreshAfterAcceptanceMutation(req.SessionID, req.TributaryID)
	return view, nil
}

// VerifyTributaryAcceptance 在独立只读分离检出上逐条验收当前候选（纳入 StepTracker）。
func (c *WorkbenchController) VerifyTributaryAcceptance(req app.VerifyTributaryAcceptanceRequest) (app.AcceptanceView, error) {
	if c.isClosed() {
		return app.AcceptanceView{}, toAppError("executor", context.Canceled)
	}
	key := TributaryKey(req.SessionID, req.TributaryID) + ":acceptance"
	ctx, _, done, ok := c.steps.Start(key)
	if !ok {
		if c.isClosed() {
			return app.AcceptanceView{}, toAppError("executor", context.Canceled)
		}
		ae := app.NormalizeAppError(&app.AppError{
			Code:      "run_locked",
			Message:   "当前支流独立验收正在执行中，请勿重复触发",
			Retryable: true,
		})
		c.emitErr(ae)
		return app.AcceptanceView{}, ae
	}
	defer done()

	view, err := c.svc.VerifyTributaryAcceptance(ctx, req)
	if err != nil {
		ae := toAppError("verify", err)
		c.emitErr(ae)
		return app.AcceptanceView{}, ae
	}
	c.refreshAfterAcceptanceMutation(req.SessionID, req.TributaryID)
	return view, nil
}

// ConfirmManualCriterion 人工确认当前候选与规约版本下的一条 manual 条件，随后刷新视图与快照。
func (c *WorkbenchController) ConfirmManualCriterion(req app.ConfirmManualCriterionRequest) (app.AcceptanceView, error) {
	view, err := c.svc.ConfirmManualCriterion(req)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.AcceptanceView{}, ae
	}
	c.refreshAfterAcceptanceMutation(req.SessionID, req.TributaryID)
	return view, nil
}

// ReadAcceptanceCriterionLog 按需读取单条验收条件的有界 stdout/stderr 与证据详情。
func (c *WorkbenchController) ReadAcceptanceCriterionLog(req app.ReadAcceptanceCriterionLogRequest) (app.AcceptanceCriterionLogView, error) {
	logView, err := c.svc.ReadAcceptanceCriterionLog(req)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.AcceptanceCriterionLogView{}, ae
	}
	return logView, nil
}
