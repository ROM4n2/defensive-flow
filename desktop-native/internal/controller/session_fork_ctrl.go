package controller

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// ForkSession 从指定会话及可选消息节点分叉创建新会话，并刷新侧栏列表与通知。
func (c *WorkbenchController) ForkSession(req app.ForkSessionRequest) (app.ForkSessionResult, error) {
	res, err := c.svc.ForkSession(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("session", err))
		return app.ForkSessionResult{}, err
	}
	_, _ = c.RefreshSessions("")
	if res.FallbackReason != "" {
		c.emitNotice("已分叉新对话（摘要回退）：" + res.FallbackReason)
	} else {
		c.emitNotice("已通过 ACP 原生分叉创建新对话")
	}
	return res, nil
}

// ListRemoteACPSessions 查询当前仓库下目标 ACP Agent 的原生历史会话列表。
func (c *WorkbenchController) ListRemoteACPSessions(ctx context.Context, req app.ListRemoteACPSessionsRequest) (app.ListRemoteACPSessionsResult, error) {
	if ctx == nil {
		ctx = c.ctx
	}
	res, err := c.svc.ListRemoteACPSessions(ctx, req)
	if err != nil {
		c.emitErr(toAppError("acp", err))
		return app.ListRemoteACPSessionsResult{}, err
	}
	return res, nil
}

// ListExternalSessions 只读扫描当前仓库匹配的外部 CLI 近期会话。
func (c *WorkbenchController) ListExternalSessions(ctx context.Context, req app.ListExternalSessionsRequest) (app.ListExternalSessionsResult, error) {
	if ctx == nil {
		ctx = c.ctx
	}
	res, err := c.svc.ListExternalSessions(ctx, req)
	if err != nil {
		c.emitErr(toAppError("acp", err))
		return app.ListExternalSessionsResult{}, err
	}
	return res, nil
}

// AttachRemoteACPSession 将已有远端 ACP 会话挂载为本地工作台对话并刷新列表。
func (c *WorkbenchController) AttachRemoteACPSession(req app.AttachRemoteACPSessionRequest) (app.SessionView, error) {
	v, err := c.svc.AttachRemoteACPSession(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("acp", err))
		return app.SessionView{}, err
	}
	_, _ = c.RefreshSessions("")
	c.emitNotice("已挂载 ACP 会话：" + v.Session.Title)
	return v, nil
}
