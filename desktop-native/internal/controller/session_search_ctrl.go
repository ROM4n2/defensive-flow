package controller

import (
	"context"
	"errors"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// SearchSessions 执行可取消的跨会话全文检索；若传入 ctx 为 nil 则回退控制器生命周期 ctx。
func (c *WorkbenchController) SearchSessions(ctx context.Context, req app.SearchSessionsRequest) (app.SearchSessionsResult, error) {
	if ctx == nil {
		ctx = c.ctx
	}
	res, err := c.svc.SearchSessions(ctx, req)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			c.emitErr(toAppError("search", err))
		}
		return app.SearchSessionsResult{}, err
	}
	return res, nil
}
