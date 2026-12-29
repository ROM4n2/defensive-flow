package controller

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// InspectDFSStatus 只读查询目标仓库的 dfs-cli 回执、统计与摩擦事件（未安装时返回 Installed=false）。
func (c *WorkbenchController) InspectDFSStatus(repo string) (app.DFSRepoStatus, error) {
	st, err := c.svc.InspectDFSStatus(c.ctx, repo)
	if err != nil {
		ae := toAppError("env", err)
		c.emitErr(ae)
		return app.DFSRepoStatus{}, ae
	}
	return st, nil
}

// RunDFSCommand 通过 StepTracker 跟踪执行受白名单约束的 dfs-cli 命令（run | check-ci）。
func (c *WorkbenchController) RunDFSCommand(req app.RunDFSCommandRequest) (app.DFSCommandResult, error) {
	if c.isClosed() {
		return app.DFSCommandResult{}, toAppError("executor", context.Canceled)
	}
	key := "dfs:" + req.Repo + ":" + req.Action
	ctx, _, done, ok := c.steps.Start(key)
	if !ok {
		if c.isClosed() {
			return app.DFSCommandResult{}, toAppError("executor", context.Canceled)
		}
		ae := app.NormalizeAppError(&app.AppError{
			Code:      "run_locked",
			Message:   "当前已有相同的 dfs-cli 操作正在执行",
			Retryable: true,
		})
		c.emitErr(ae)
		return app.DFSCommandResult{}, ae
	}
	defer done()
	res, err := c.svc.RunDFSCommand(ctx, req)
	if err != nil {
		ae := toAppError("verify", err)
		c.emitErr(ae)
		return app.DFSCommandResult{}, ae
	}
	return res, nil
}

// PreviewDFSToml 只读预览现有 .dfs.toml 或初始化提案。
func (c *WorkbenchController) PreviewDFSToml(repo string) (app.PreviewDFSTomlResult, error) {
	prev, err := c.svc.PreviewDFSToml(c.ctx, repo)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.PreviewDFSTomlResult{}, ae
	}
	return prev, nil
}

// WriteDFSToml 经用户显式确认后原子写入 .dfs.toml。
func (c *WorkbenchController) WriteDFSToml(req app.WriteDFSTomlRequest) (app.DFSRepoStatus, error) {
	st, err := c.svc.WriteDFSToml(c.ctx, req)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.DFSRepoStatus{}, ae
	}
	return st, nil
}
