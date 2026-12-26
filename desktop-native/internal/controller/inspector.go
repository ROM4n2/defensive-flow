package controller

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// ReadWorkingTreeDiff 只读返回指定仓库相对 HEAD 的未提交改动。
func (c *WorkbenchController) ReadWorkingTreeDiff(req app.WorkingTreeDiffRequest) (app.WorkingTreeDiffResult, error) {
	res, err := c.svc.ReadWorkingTreeDiff(c.ctx, req)
	if err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return app.WorkingTreeDiffResult{}, ae
	}
	return res, nil
}

// DiscardWorkingTreeFile 对同仓库同路径施加单飞锁防双击并发丢弃，成功后返回刷新后的工作区 Diff。
func (c *WorkbenchController) DiscardWorkingTreeFile(req app.DiscardWorkingTreeFileRequest) (app.WorkingTreeDiffResult, error) {
	normRepo := strings.ToLower(filepath.ToSlash(filepath.Clean(strings.TrimSpace(req.Repo))))
	normPath := filepath.ToSlash(filepath.Clean(strings.TrimSpace(req.Path)))
	key := normRepo + ":" + normPath
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return app.WorkingTreeDiffResult{}, toAppError("executor", context.Canceled)
	}
	if c.discardInFlight[key] {
		c.mu.Unlock()
		ae := app.NormalizeAppError(&app.AppError{
			Code:      "run_locked",
			Message:   "该文件正在回滚中，请勿重复操作",
			Retryable: true,
		})
		c.emitErr(ae)
		return app.WorkingTreeDiffResult{}, ae
	}
	c.discardInFlight[key] = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.discardInFlight, key)
		c.mu.Unlock()
	}()

	if err := c.svc.DiscardWorkingTreeFile(c.ctx, req); err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return app.WorkingTreeDiffResult{}, ae
	}
	res, err := c.svc.ReadWorkingTreeDiff(c.ctx, app.WorkingTreeDiffRequest{Repo: req.Repo})
	if err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return app.WorkingTreeDiffResult{}, ae
	}
	return res, nil
}

// ReadRepoDiff 只读对比指定仓库任意两个提交 SHA。
func (c *WorkbenchController) ReadRepoDiff(req app.RepoDiffRequest) (app.DiffView, error) {
	res, err := c.svc.ReadRepoDiff(c.ctx, req)
	if err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return app.DiffView{}, ae
	}
	return res, nil
}

// ReadRepoGitGraph 读取项目仓库的只读提交拓扑视图。
func (c *WorkbenchController) ReadRepoGitGraph(repo string, limit int) (app.GitGraphView, error) {
	res, err := c.svc.ReadRepoGitGraph(c.ctx, repo, limit)
	if err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return app.GitGraphView{}, ae
	}
	return res, nil
}

// ReadCommitDetail 只读读取单个提交的完整正文、文件统计与 patch。
func (c *WorkbenchController) ReadCommitDetail(repo, sha string) (app.CommitDetail, error) {
	res, err := c.svc.ReadCommitDetail(c.ctx, repo, sha)
	if err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return app.CommitDetail{}, ae
	}
	return res, nil
}

// ListWorkspaceFiles 只读列出项目仓库目录或搜索匹配条目。
func (c *WorkbenchController) ListWorkspaceFiles(req app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error) {
	res, err := c.svc.ListWorkspaceFiles(req)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.WorkspaceFilesResult{}, ae
	}
	return res, nil
}

// ReadWorkspaceFile 只读读取仓库单个文件预览内容。
func (c *WorkbenchController) ReadWorkspaceFile(req app.ReadFileRequest) (app.FileContentView, error) {
	res, err := c.svc.ReadWorkspaceFile(req)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.FileContentView{}, ae
	}
	return res, nil
}

// WriteWorkspaceFile 安全写回仓库内文本文件（如 Markdown）。
func (c *WorkbenchController) WriteWorkspaceFile(req app.WriteFileRequest) (app.FileContentView, error) {
	res, err := c.svc.WriteWorkspaceFile(req)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.FileContentView{}, ae
	}
	return res, nil
}

// ListExtensions 返回工作台声明式扩展清单。
func (c *WorkbenchController) ListExtensions() app.ExtensionCatalog {
	return c.svc.ListExtensions()
}
