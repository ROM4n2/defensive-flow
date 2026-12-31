package app

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// BranchEntry 与 StashEntry 直接复用 workspace 层纯值类型，避免重复定义。
type BranchEntry = workspace.BranchEntry
type StashEntry = workspace.StashEntry

// ListBranchesResult 返回指定仓库的本地与远端分支清单。
type ListBranchesResult struct {
	Repo     string        `json:"repo"`
	Current  string        `json:"current,omitempty"`
	Branches []BranchEntry `json:"branches"`
}

// SwitchBranchRequest 描述切换当前仓库分支的请求。
type SwitchBranchRequest struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// CreateBranchRequest 描述基于当前 HEAD 或指定起点新建并切换分支的请求。
type CreateBranchRequest struct {
	Repo       string `json:"repo"`
	Name       string `json:"name"`
	StartPoint string `json:"start_point,omitempty"`
}

// ListStashesResult 返回指定仓库的暂存栈列表。
type ListStashesResult struct {
	Repo    string       `json:"repo"`
	Stashes []StashEntry `json:"stashes"`
}

// PushStashRequest 描述将工作区改动压入暂存栈的请求。
type PushStashRequest struct {
	Repo             string `json:"repo"`
	Message          string `json:"message,omitempty"`
	IncludeUntracked bool   `json:"include_untracked,omitempty"`
}

// StashActionRequest 描述应用、弹出或删除单条 stash 引用的请求。
type StashActionRequest struct {
	Repo string `json:"repo"`
	Ref  string `json:"ref"`
}

// ListBranches 列举仓库的本地与远端分支。
func (s *Service) ListBranches(ctx context.Context, repo string) (ListBranchesResult, error) {
	r := strings.TrimSpace(repo)
	if r == "" {
		return ListBranchesResult{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	branches, err := s.workspaces.ListBranches(opCtx, r)
	if err != nil {
		return ListBranchesResult{}, appErr("git", "读取分支列表失败", err.Error(), r, false)
	}
	cur := ""
	for _, b := range branches {
		if b.Current {
			cur = b.Name
			break
		}
	}
	return ListBranchesResult{Repo: r, Current: cur, Branches: branches}, nil
}

// SwitchBranch 切换到指定已存在分支（拒绝 --force）。
func (s *Service) SwitchBranch(ctx context.Context, req SwitchBranchRequest) (ListBranchesResult, error) {
	r := strings.TrimSpace(req.Repo)
	b := strings.TrimSpace(req.Branch)
	if r == "" || b == "" {
		return ListBranchesResult{}, appErr("input", "必须指定仓库路径与目标分支", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.SwitchBranch(opCtx, r, b); err != nil {
		return ListBranchesResult{}, appErr("git", "切换分支失败", err.Error(), b, false)
	}
	return s.ListBranches(ctx, r)
}

// CreateBranch 创建并切换到新分支（拒绝 --force）。
func (s *Service) CreateBranch(ctx context.Context, req CreateBranchRequest) (ListBranchesResult, error) {
	r := strings.TrimSpace(req.Repo)
	name := strings.TrimSpace(req.Name)
	if r == "" || name == "" {
		return ListBranchesResult{}, appErr("input", "必须指定仓库路径与新分支名称", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.CreateBranch(opCtx, r, name, req.StartPoint); err != nil {
		return ListBranchesResult{}, appErr("git", "创建分支失败", err.Error(), name, false)
	}
	return s.ListBranches(ctx, r)
}

// ListStashes 返回指定仓库的暂存栈列表。
func (s *Service) ListStashes(ctx context.Context, repo string) (ListStashesResult, error) {
	r := strings.TrimSpace(repo)
	if r == "" {
		return ListStashesResult{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	stashes, err := s.workspaces.ListStashes(opCtx, r)
	if err != nil {
		return ListStashesResult{}, appErr("git", "读取暂存栈失败", err.Error(), r, false)
	}
	return ListStashesResult{Repo: r, Stashes: stashes}, nil
}

// PushStash 压入一条新的工作区暂存记录。
func (s *Service) PushStash(ctx context.Context, req PushStashRequest) (ListStashesResult, error) {
	r := strings.TrimSpace(req.Repo)
	if r == "" {
		return ListStashesResult{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.PushStash(opCtx, r, req.Message, req.IncludeUntracked); err != nil {
		return ListStashesResult{}, appErr("git", "暂存改动失败", err.Error(), r, false)
	}
	return s.ListStashes(ctx, r)
}

// ApplyStash 应用指定的暂存记录（保留栈条目）。
func (s *Service) ApplyStash(ctx context.Context, req StashActionRequest) (ListStashesResult, error) {
	return s.applyOrPopStash(ctx, req, false)
}

// PopStash 弹出并应用指定的暂存记录。
func (s *Service) PopStash(ctx context.Context, req StashActionRequest) (ListStashesResult, error) {
	return s.applyOrPopStash(ctx, req, true)
}

func (s *Service) applyOrPopStash(ctx context.Context, req StashActionRequest, pop bool) (ListStashesResult, error) {
	r := strings.TrimSpace(req.Repo)
	ref := strings.TrimSpace(req.Ref)
	if r == "" || ref == "" {
		return ListStashesResult{}, appErr("input", "必须指定仓库路径与暂存引用", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.ApplyStash(opCtx, r, ref, pop); err != nil {
		label := "应用暂存失败"
		if pop {
			label = "弹出暂存失败"
		}
		return ListStashesResult{}, appErr("git", label, err.Error(), ref, false)
	}
	return s.ListStashes(ctx, r)
}

// DropStash 删除指定的暂存记录。
func (s *Service) DropStash(ctx context.Context, req StashActionRequest) (ListStashesResult, error) {
	r := strings.TrimSpace(req.Repo)
	ref := strings.TrimSpace(req.Ref)
	if r == "" || ref == "" {
		return ListStashesResult{}, appErr("input", "必须指定仓库路径与暂存引用", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.DropStash(opCtx, r, ref); err != nil {
		return ListStashesResult{}, appErr("git", "删除暂存失败", err.Error(), ref, false)
	}
	return s.ListStashes(ctx, r)
}
