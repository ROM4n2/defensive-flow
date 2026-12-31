package controller

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// CheckSystemicIssueDuplicates 执行只读 `gh issue list` 查重（绝不自动外写）。
func (c *WorkbenchController) CheckSystemicIssueDuplicates(ctx context.Context, req app.CheckSystemicIssueDuplicatesRequest) (app.CheckSystemicIssueDuplicatesResult, error) {
	if ctx == nil {
		ctx = c.ctx
	}
	res, err := c.svc.CheckSystemicIssueDuplicates(ctx, req)
	if err != nil {
		c.emitErr(toAppError("github", err))
		return app.CheckSystemicIssueDuplicatesResult{}, err
	}
	return res, nil
}
