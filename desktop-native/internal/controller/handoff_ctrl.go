package controller

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// PickEnvelopeFile 通过原生文件对话框选择离线交接信封 JSON 文件路径。
func (c *WorkbenchController) PickEnvelopeFile(title string) (string, error) {
	c.mu.Lock()
	pick := c.cb.PickEnvelopeFile
	c.mu.Unlock()
	if pick == nil {
		return "", nil
	}
	p, err := pick(title)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return "", ae
	}
	return strings.TrimSpace(p), nil
}

// ExportHandoff 从指定支流导出脱敏交接信封。
func (c *WorkbenchController) ExportHandoff(req app.ExportHandoffRequest) (app.ExportHandoffResult, error) {
	res, err := c.svc.ExportHandoffEnvelope(c.ctx, req)
	if err != nil {
		ae := toAppError("internal", err)
		c.emitErr(ae)
		return app.ExportHandoffResult{}, ae
	}
	return res, nil
}

// PreviewHandoff 严格只读预览并核验交接信封。
func (c *WorkbenchController) PreviewHandoff(req app.PreviewHandoffRequest) (app.PreviewHandoffResult, error) {
	res, err := c.svc.PreviewHandoffEnvelope(c.ctx, req)
	if err != nil {
		ae := toAppError("internal", err)
		c.emitErr(ae)
		return app.PreviewHandoffResult{}, ae
	}
	return res, nil
}

// AcceptHandoff 显式透传摘要与人工确认绑定；纳入 StepTracker 管理并在接纳后出错时仍回推视图与只读快照。
func (c *WorkbenchController) AcceptHandoff(req app.AcceptHandoffRequest) (app.AcceptHandoffResult, error) {
	if c.isClosed() {
		return app.AcceptHandoffResult{}, toAppError("executor", context.Canceled)
	}
	key := TributaryKey(req.SessionID, req.TributaryID)
	ctx, _, done, ok := c.steps.Start(key)
	if !ok {
		if c.isClosed() {
			return app.AcceptHandoffResult{}, toAppError("executor", context.Canceled)
		}
		ae := app.NormalizeAppError(&app.AppError{
			Code:      "run_locked",
			Message:   "当前支流正在执行中，请稍候或先中止",
			Retryable: true,
		})
		c.emitErr(ae)
		return app.AcceptHandoffResult{}, ae
	}
	defer done()

	c.ensureStateSubscription(req.SessionID)
	forward := req
	forward.ExpectedContentSHA256 = req.ExpectedContentSHA256
	forward.ConfirmedByUser = req.ConfirmedByUser
	res, err := c.svc.AcceptHandoffEnvelope(ctx, forward)
	if res.View != nil && res.View.Tributary.ID != "" {
		c.emitTributaryUpdated(*res.View)
		_, _ = c.LoadSessionSnapshot(req.SessionID)
	}
	if err != nil {
		ae := toAppError("internal", err)
		c.emitErr(ae)
		return res, ae
	}
	if res.View == nil || res.View.Tributary.ID == "" {
		_, _ = c.LoadSessionSnapshot(req.SessionID)
	}
	return res, nil
}

// ListHandoffs 只读返回支流交接信封列表与接纳账本。
func (c *WorkbenchController) ListHandoffs(sessionID, tribID string) (app.ListHandoffsResult, error) {
	res, err := c.svc.ListHandoffEnvelopes(sessionID, tribID)
	if err != nil {
		ae := toAppError("internal", err)
		c.emitErr(ae)
		return app.ListHandoffsResult{}, ae
	}
	return res, nil
}

// RevokeHandoff 撤销一条已接纳的交接绑定并只读刷新权威快照。
func (c *WorkbenchController) RevokeHandoff(req app.RevokeHandoffRequest) (workflow.HandoffLedger, error) {
	c.ensureStateSubscription(req.SessionID)
	ledger, err := c.svc.RevokeHandoffAcceptance(c.ctx, req)
	if err != nil {
		ae := toAppError("internal", err)
		c.emitErr(ae)
		return workflow.HandoffLedger{}, ae
	}
	_, _ = c.LoadSessionSnapshot(req.SessionID)
	return ledger, nil
}
