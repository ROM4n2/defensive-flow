package controller

import "github.com/ROM4n2/defensive-flow/internal/app"

// ListBranches 读取指定仓库的本地与远端分支列表。
func (c *WorkbenchController) ListBranches(repo string) (app.ListBranchesResult, error) {
	res, err := c.svc.ListBranches(c.ctx, repo)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListBranchesResult{}, err
	}
	return res, nil
}

// SwitchBranch 切换分支并返回刷新后的分支清单与工作区 Diff。
func (c *WorkbenchController) SwitchBranch(req app.SwitchBranchRequest) (app.ListBranchesResult, app.WorkingTreeDiffResult, error) {
	res, err := c.svc.SwitchBranch(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListBranchesResult{}, app.WorkingTreeDiffResult{}, err
	}
	c.emitNotice("已切换到分支：" + req.Branch)
	wt, _ := c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: req.Repo})
	return res, wt, nil
}

// CreateBranch 新建并切换到分支，返回刷新后的分支清单与工作区 Diff。
func (c *WorkbenchController) CreateBranch(req app.CreateBranchRequest) (app.ListBranchesResult, app.WorkingTreeDiffResult, error) {
	res, err := c.svc.CreateBranch(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListBranchesResult{}, app.WorkingTreeDiffResult{}, err
	}
	c.emitNotice("已创建并切换到分支：" + req.Name)
	wt, _ := c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: req.Repo})
	return res, wt, nil
}

// ListStashes 读取仓库暂存栈列表。
func (c *WorkbenchController) ListStashes(repo string) (app.ListStashesResult, error) {
	res, err := c.svc.ListStashes(c.ctx, repo)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListStashesResult{}, err
	}
	return res, nil
}

// PushStash 压入一条暂存记录并返回刷新后的暂存栈与工作区 Diff。
func (c *WorkbenchController) PushStash(req app.PushStashRequest) (app.ListStashesResult, app.WorkingTreeDiffResult, error) {
	res, err := c.svc.PushStash(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListStashesResult{}, app.WorkingTreeDiffResult{}, err
	}
	c.emitNotice("已暂存当前改动")
	wt, _ := c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: req.Repo})
	return res, wt, nil
}

// ApplyStash 应用指定 stash 并返回刷新后的暂存栈与工作区 Diff。
func (c *WorkbenchController) ApplyStash(req app.StashActionRequest) (app.ListStashesResult, app.WorkingTreeDiffResult, error) {
	res, err := c.svc.ApplyStash(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListStashesResult{}, app.WorkingTreeDiffResult{}, err
	}
	c.emitNotice("已应用暂存：" + req.Ref)
	wt, _ := c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: req.Repo})
	return res, wt, nil
}

// PopStash 弹出指定 stash 并返回刷新后的暂存栈与工作区 Diff。
func (c *WorkbenchController) PopStash(req app.StashActionRequest) (app.ListStashesResult, app.WorkingTreeDiffResult, error) {
	res, err := c.svc.PopStash(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListStashesResult{}, app.WorkingTreeDiffResult{}, err
	}
	c.emitNotice("已弹出暂存：" + req.Ref)
	wt, _ := c.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: req.Repo})
	return res, wt, nil
}

// DropStash 删除指定 stash 并返回刷新后的暂存栈。
func (c *WorkbenchController) DropStash(req app.StashActionRequest) (app.ListStashesResult, error) {
	res, err := c.svc.DropStash(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListStashesResult{}, err
	}
	c.emitNotice("已删除暂存：" + req.Ref)
	return res, nil
}

// ListRepoWorktrees 读取仓库 Worktree 及支流关联状态。
func (c *WorkbenchController) ListRepoWorktrees(repo string) (app.ListRepoWorktreesResult, error) {
	res, err := c.svc.ListRepoWorktrees(c.ctx, repo)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListRepoWorktreesResult{}, err
	}
	return res, nil
}

// RemoveRepoWorktree 安全移除指定 Worktree 并返回刷新后的列表。
func (c *WorkbenchController) RemoveRepoWorktree(req app.RemoveRepoWorktreeRequest) (app.ListRepoWorktreesResult, error) {
	res, err := c.svc.RemoveRepoWorktree(c.ctx, req)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.ListRepoWorktreesResult{}, err
	}
	c.emitNotice("已清理 Worktree")
	return res, nil
}

// PruneRepoWorktrees 清理过期 Worktree 元数据并返回刷新后的列表。
func (c *WorkbenchController) PruneRepoWorktrees(repo string) (app.PruneRepoWorktreesResult, app.ListRepoWorktreesResult, error) {
	pruned, err := c.svc.PruneRepoWorktrees(c.ctx, repo)
	if err != nil {
		c.emitErr(toAppError("git", err))
		return app.PruneRepoWorktreesResult{}, app.ListRepoWorktreesResult{}, err
	}
	list, _ := c.ListRepoWorktrees(repo)
	if pruned.PrunedCount > 0 {
		c.emitNotice("已清理过期 Worktree 元数据")
	} else {
		c.emitNotice("无过期 Worktree 元数据可清理")
	}
	return pruned, list, nil
}

// ApplyWorkingTreePatch 对主工作区执行单块（Hunk）暂存、取消暂存或回滚。
func (c *WorkbenchController) ApplyWorkingTreePatch(req app.WorkingTreePatchRequest) error {
	if err := c.svc.ApplyWorkingTreePatch(c.ctx, req); err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return ae
	}
	return nil
}

// InspectRepoPRStatus 读取当前分支的只读 PR 与 CI 汇总。
func (c *WorkbenchController) InspectRepoPRStatus(repo string) (app.RepoPRStatus, error) {
	res, err := c.svc.InspectRepoPRStatus(c.ctx, repo)
	if err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return app.RepoPRStatus{}, ae
	}
	return res, nil
}

// BuildSanitizedPRDraft 生成当前分支的脱敏 PR 标题与提交摘要草稿。
func (c *WorkbenchController) BuildSanitizedPRDraft(repo string) (string, error) {
	draft, err := c.svc.BuildSanitizedPRDraft(c.ctx, repo)
	if err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return "", ae
	}
	return draft, nil
}
