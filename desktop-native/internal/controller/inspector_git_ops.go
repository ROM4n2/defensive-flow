package controller

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
)

// StageWorkingTreeFile 暂存单个未提交文件并在成功后返回刷新后的工作区 Diff。
func (c *WorkbenchController) StageWorkingTreeFile(req app.WorkingTreeFileActionRequest) (app.WorkingTreeDiffResult, error) {
	if err := c.svc.StageWorkingTreeFile(c.ctx, req); err != nil {
		c.emitErr(toAppError("git", err))
		return app.WorkingTreeDiffResult{}, err
	}
	return c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: req.Repo})
}

// UnstageWorkingTreeFile 取消暂存单个文件并在成功后返回刷新后的工作区 Diff。
func (c *WorkbenchController) UnstageWorkingTreeFile(req app.WorkingTreeFileActionRequest) (app.WorkingTreeDiffResult, error) {
	if err := c.svc.UnstageWorkingTreeFile(c.ctx, req); err != nil {
		c.emitErr(toAppError("git", err))
		return app.WorkingTreeDiffResult{}, err
	}
	return c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: req.Repo})
}

// StageAllWorkingTree 暂存仓库全部改动并返回刷新后的工作区 Diff。
func (c *WorkbenchController) StageAllWorkingTree(repo string) (app.WorkingTreeDiffResult, error) {
	if err := c.svc.StageAllWorkingTree(c.ctx, repo); err != nil {
		c.emitErr(toAppError("git", err))
		return app.WorkingTreeDiffResult{}, err
	}
	return c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: repo})
}

// UnstageAllWorkingTree 取消暂存仓库全部已暂存条目并返回刷新后的工作区 Diff。
func (c *WorkbenchController) UnstageAllWorkingTree(repo string) (app.WorkingTreeDiffResult, error) {
	if err := c.svc.UnstageAllWorkingTree(c.ctx, repo); err != nil {
		c.emitErr(toAppError("git", err))
		return app.WorkingTreeDiffResult{}, err
	}
	return c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: repo})
}

// CommitStagedChanges 提交当前已暂存改动（绝不跳过钩子或自动推送）并返回提交结果与最新 Diff。
func (c *WorkbenchController) CommitStagedChanges(req app.CommitWorkingTreeRequest) (app.CommitWorkingTreeResult, app.WorkingTreeDiffResult, error) {
	res, err := c.svc.CommitStagedChanges(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.CommitWorkingTreeResult{}, app.WorkingTreeDiffResult{}, err
	}
	c.emitNotice("已提交：" + res.Short + " " + res.Message)
	wt, _ := c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: req.Repo})
	return res, wt, nil
}
