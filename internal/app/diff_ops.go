package app

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// WorkingTreeFileActionRequest 描述对工作区单个文件执行暂存或取消暂存的请求。
type WorkingTreeFileActionRequest struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
}

// CommitWorkingTreeRequest 描述提交当前已暂存改动的请求（绝不自动推送或跳过 hook）。
type CommitWorkingTreeRequest struct {
	Repo    string `json:"repo"`
	Message string `json:"message"`
}

// CommitWorkingTreeResult 复用 workspace.CommitResult 供入口层消费。
type CommitWorkingTreeResult = workspace.CommitResult

// StageWorkingTreeFile 暂存指定仓库主工作区中的单个文件。
func (s *Service) StageWorkingTreeFile(ctx context.Context, req WorkingTreeFileActionRequest) error {
	repo, path, err := validateWorkingTreeFileReq(req)
	if err != nil {
		return err
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.StageWorkingTreeFile(opCtx, repo, path); err != nil {
		return appErr("git", "暂存文件失败", err.Error(), path, false)
	}
	return nil
}

// UnstageWorkingTreeFile 取消暂存指定仓库主工作区中的单个文件（保留工作区改动）。
func (s *Service) UnstageWorkingTreeFile(ctx context.Context, req WorkingTreeFileActionRequest) error {
	repo, path, err := validateWorkingTreeFileReq(req)
	if err != nil {
		return err
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.UnstageWorkingTreeFile(opCtx, repo, path); err != nil {
		return appErr("git", "取消暂存文件失败", err.Error(), path, false)
	}
	return nil
}

// StageAllWorkingTree 暂存指定仓库主工作区全部未提交改动。
func (s *Service) StageAllWorkingTree(ctx context.Context, repo string) error {
	r := strings.TrimSpace(repo)
	if r == "" {
		return appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.StageAllWorkingTree(opCtx, r); err != nil {
		return appErr("git", "暂存全部改动失败", err.Error(), r, false)
	}
	return nil
}

// UnstageAllWorkingTree 取消暂存指定仓库主工作区全部已暂存条目。
func (s *Service) UnstageAllWorkingTree(ctx context.Context, repo string) error {
	r := strings.TrimSpace(repo)
	if r == "" {
		return appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.UnstageAllWorkingTree(opCtx, r); err != nil {
		return appErr("git", "取消暂存全部改动失败", err.Error(), r, false)
	}
	return nil
}

// CommitStagedChanges 在指定仓库提交已暂存的改动（绝不跳过钩子或自动推送）。
func (s *Service) CommitStagedChanges(ctx context.Context, req CommitWorkingTreeRequest) (CommitWorkingTreeResult, error) {
	repo := strings.TrimSpace(req.Repo)
	if repo == "" {
		return CommitWorkingTreeResult{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		return CommitWorkingTreeResult{}, appErr("input", "提交说明不能为空", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	res, err := s.workspaces.CommitStagedChanges(opCtx, repo, msg)
	if err != nil {
		return CommitWorkingTreeResult{}, appErr("git", "提交暂存改动失败", err.Error(), repo, false)
	}
	return res, nil
}

// WorkingTreePatchRequest 描述对主工作区执行单块（Hunk）暂存、取消暂存或回滚的请求。
type WorkingTreePatchRequest struct {
	Repo  string `json:"repo"`
	Path  string `json:"path"`
	Patch string `json:"patch"`
	Mode  string `json:"mode"` // "stage" | "unstage" | "discard"
}

// ApplyWorkingTreePatch 对主工作区单个文件补丁块执行暂存、取消暂存或回滚。
func (s *Service) ApplyWorkingTreePatch(ctx context.Context, req WorkingTreePatchRequest) error {
	repo, _, err := validateWorkingTreeFileReq(WorkingTreeFileActionRequest{Repo: req.Repo, Path: req.Path})
	if err != nil {
		return err
	}
	mode := workspace.WorkingTreePatchMode(strings.TrimSpace(req.Mode))
	switch mode {
	case workspace.PatchStage, workspace.PatchUnstage, workspace.PatchDiscard:
	default:
		return appErr("input", "不支持的补丁操作模式", req.Mode, req.Path, false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.ApplyWorkingTreePatch(opCtx, repo, req.Patch, mode); err != nil {
		return appErr("git", "应用代码补丁块失败", err.Error(), req.Path, false)
	}
	return nil
}

func validateWorkingTreeFileReq(req WorkingTreeFileActionRequest) (string, string, error) {
	repo := strings.TrimSpace(req.Repo)
	if repo == "" {
		return "", "", appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		return "", "", appErr("input", "必须指定文件路径", "", "", false)
	}
	if err := validateDiffPath(path); err != nil {
		return "", "", appErr("input", "非法的文件路径", err.Error(), path, false)
	}
	return repo, path, nil
}
