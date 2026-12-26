package controller

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// CreateSession 在指定仓库下创建协调者会话并建立权威快照订阅。
func (c *WorkbenchController) CreateSession(req app.CreateSessionRequest) (app.SessionView, error) {
	view, err := c.svc.CreateSession(c.ctx, req)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.SessionView{}, ae
	}
	c.ensureStateSubscription(view.Session.ID)
	c.emitSessionUpdated(view)
	return view, nil
}

// InspectSession 读取会话详情并确保订阅其 state_version 增量事件流。
func (c *WorkbenchController) InspectSession(sessionID string) (app.SessionView, error) {
	view, err := c.svc.InspectSession(sessionID)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.SessionView{}, ae
	}
	c.ensureStateSubscription(view.Session.ID)
	c.emitSessionUpdated(view)
	return view, nil
}

// SendSessionMessage 向主河道协调者发送一轮消息，按泳道聚合流式增量并支持自动派工。
func (c *WorkbenchController) SendSessionMessage(req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
	if c.isClosed() {
		return app.SendSessionMessageResult{}, toAppError("executor", context.Canceled)
	}
	key := MainKey(req.SessionID)
	ctx, _, done, ok := c.steps.Start(key)
	if !ok {
		if c.isClosed() {
			return app.SendSessionMessageResult{}, toAppError("executor", context.Canceled)
		}
		ae := app.NormalizeAppError(&app.AppError{
			Code:      "run_locked",
			Message:   "当前会话正在回复中，请稍候或先中止本轮",
			Retryable: true,
		})
		c.emitErr(ae)
		return app.SendSessionMessageResult{}, ae
	}
	defer done()

	req.OnDelta = c.applyLaneDelta
	res, err := c.svc.SendSessionMessage(ctx, req)
	if res.View.Session.ID != "" {
		c.emitSessionUpdated(res.View)
	}
	if err != nil {
		ae := toAppError("executor", err)
		c.emitErr(ae)
		return res, ae
	}
	c.autoDispatchProposals(req.SessionID, res.Message.ID, res.Message.BranchProposals)
	return res, nil
}

// CancelSessionTurn 取消指定会话主河道当前正在执行的轮次。
func (c *WorkbenchController) CancelSessionTurn(sessionID string) bool {
	cancelled := c.steps.Cancel(MainKey(sessionID))
	return c.svc.CancelSessionTurn(sessionID) || cancelled
}

// DeleteSession 中止主河道及全部支流轮次、解除状态订阅并删除本地会话目录。
func (c *WorkbenchController) DeleteSession(sessionID string) error {
	sid := strings.TrimSpace(sessionID)
	_ = c.CancelSessionTurn(sid)
	c.steps.CancelByPrefix("session:" + sid + ":")
	c.stopStateSubscription(sid)
	if err := c.svc.DeleteSession(context.Background(), sid); err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return ae
	}
	c.emitNotice("已删除对话")
	return nil
}

// StartTributary 开启一条非阻塞隔离并行支流。
func (c *WorkbenchController) StartTributary(req app.StartTributaryRequest) (app.StartTributaryResult, error) {
	return c.startTributaryWithHook(req, nil)
}

func (c *WorkbenchController) startTributaryWithHook(
	req app.StartTributaryRequest,
	afterStarted func(app.TributaryView) bool,
) (app.StartTributaryResult, error) {
	ctx, _, rekey, done, _, ok := c.steps.StartLaunch(req.SessionID)
	if !ok {
		ae := toAppError("executor", context.Canceled)
		return app.StartTributaryResult{}, ae
	}
	defer done()

	req.OnStarted = func(tv app.TributaryView, mv app.SessionView) {
		emittedMain := false
		if tv.Tributary.ID != "" {
			rekey(tv.Tributary.ID)
			if afterStarted != nil {
				emittedMain = afterStarted(tv)
			}
			c.emitTributaryUpdated(tv)
		}
		if !emittedMain && mv.Session.ID != "" {
			c.emitSessionUpdated(mv)
		}
	}
	req.OnDelta = c.applyLaneDelta
	res, err := c.svc.StartTributary(ctx, req)
	if res.View.Tributary.ID != "" {
		c.emitTributaryUpdated(res.View)
	}
	if res.MainView.Session.ID != "" {
		c.emitSessionUpdated(res.MainView)
	}
	if err != nil {
		ae := toAppError("executor", err)
		c.emitErr(ae)
		return res, ae
	}
	return res, nil
}

// InspectTributary 读取指定支流的完整元数据与独立消息流。
func (c *WorkbenchController) InspectTributary(sessionID, tribID string) (app.TributaryView, error) {
	tv, err := c.svc.InspectTributary(sessionID, tribID)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.TributaryView{}, ae
	}
	c.emitTributaryUpdated(tv)
	return tv, nil
}

// SendTributaryMessage 在指定支流内向 Worker 连续追问或纠偏。
func (c *WorkbenchController) SendTributaryMessage(req app.SendTributaryMessageRequest) (app.SendTributaryMessageResult, error) {
	if c.isClosed() {
		return app.SendTributaryMessageResult{}, toAppError("executor", context.Canceled)
	}
	key := TributaryKey(req.SessionID, req.TributaryID)
	ctx, _, done, ok := c.steps.Start(key)
	if !ok {
		if c.isClosed() {
			return app.SendTributaryMessageResult{}, toAppError("executor", context.Canceled)
		}
		ae := app.NormalizeAppError(&app.AppError{
			Code:      "run_locked",
			Message:   "当前支流正在执行中，请稍候或先中止",
			Retryable: true,
		})
		c.emitErr(ae)
		return app.SendTributaryMessageResult{}, ae
	}
	defer done()

	req.OnDelta = c.applyLaneDelta
	res, err := c.svc.SendTributaryMessage(ctx, req)
	if res.View.Tributary.ID != "" {
		c.emitTributaryUpdated(res.View)
	}
	if err != nil {
		ae := toAppError("executor", err)
		c.emitErr(ae)
		return res, ae
	}
	return res, nil
}

// CancelTributaryTurn 取消指定支流当前正在执行的轮次。
func (c *WorkbenchController) CancelTributaryTurn(sessionID, tribID string) bool {
	cancelled := c.steps.Cancel(TributaryKey(sessionID, tribID))
	return c.svc.CancelTributaryTurn(sessionID, tribID) || cancelled
}

// RunTributaryVerify 在指定支流的隔离 Worktree 上按需运行测试或验证命令（纳入 StepTracker）。
func (c *WorkbenchController) RunTributaryVerify(req app.RunTributaryVerifyRequest) (app.RunTributaryVerifyResult, error) {
	if c.isClosed() {
		return app.RunTributaryVerifyResult{}, toAppError("executor", context.Canceled)
	}
	key := TributaryKey(req.SessionID, req.TributaryID) + ":verify"
	ctx, _, done, ok := c.steps.Start(key)
	if !ok {
		if c.isClosed() {
			return app.RunTributaryVerifyResult{}, toAppError("executor", context.Canceled)
		}
		ae := app.NormalizeAppError(&app.AppError{
			Code:      "run_locked",
			Message:   "当前支流验证正在运行中，请勿重复触发",
			Retryable: true,
		})
		c.emitErr(ae)
		return app.RunTributaryVerifyResult{}, ae
	}
	defer done()

	res, err := c.svc.RunTributaryVerify(ctx, req)
	if err != nil {
		ae := toAppError("verify", err)
		c.emitErr(ae)
		return app.RunTributaryVerifyResult{}, ae
	}
	if res.View.Tributary.ID != "" {
		c.emitTributaryUpdated(res.View)
	}
	return res, nil
}

// AbsorbTributaryToMain 将支流结论显式汇入主线。
func (c *WorkbenchController) AbsorbTributaryToMain(sessionID, tribID string) (app.AbsorbTributaryResult, error) {
	res, err := c.svc.AbsorbTributaryToMain(strings.TrimSpace(sessionID), strings.TrimSpace(tribID))
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.AbsorbTributaryResult{}, ae
	}
	if res.View.Tributary.ID != "" {
		c.emitTributaryUpdated(res.View)
	}
	if res.MainView.Session.ID != "" {
		c.emitSessionUpdated(res.MainView)
	}
	return res, nil
}
