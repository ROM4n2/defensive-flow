package workspace

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

// WorktreeInfo 描述 Git 仓库关联的单个工作树及其脏/锁定/缺失状态。
type WorktreeInfo struct {
	Path           string `json:"path"`
	HeadSHA        string `json:"head_sha,omitempty"`
	ShortSHA       string `json:"short_sha,omitempty"`
	Branch         string `json:"branch,omitempty"`
	BranchRef      string `json:"branch_ref,omitempty"`
	LockReason     string `json:"lock_reason,omitempty"`
	PrunableReason string `json:"prunable_reason,omitempty"`
	IsMain         bool   `json:"is_main,omitempty"`
	Detached       bool   `json:"detached,omitempty"`
	Bare           bool   `json:"bare,omitempty"`
	Locked         bool   `json:"locked,omitempty"`
	Prunable       bool   `json:"prunable,omitempty"`
	Missing        bool   `json:"missing,omitempty"`
	Dirty          bool   `json:"dirty,omitempty"`
	DirtyFiles     int    `json:"dirty_files,omitempty"`
}

// WorktreeRemoveOptions 控制安全移除链接工作树的行为边界。
type WorktreeRemoveOptions struct {
	Force        bool `json:"force,omitempty"`
	DeleteBranch bool `json:"delete_branch,omitempty"`
}

// WorktreePruneResult 返回执行 git worktree prune -v 后的统计与原始摘要。
type WorktreePruneResult struct {
	PrunedCount int    `json:"pruned_count"`
	Output      string `json:"output,omitempty"`
}

// WorktreeRefusalError 表达宿主安全策略对移除工作树的结构化拒绝码。
type WorktreeRefusalError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *WorktreeRefusalError) Error() string { return e.Message }

func normalizePathForMatch(p string) string {
	cleaned := filepath.Clean(strings.TrimSpace(p))
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

func parseWorktreePorcelain(raw string) []WorktreeInfo {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	blocks := strings.Split(normalized, "\n\n")
	out := make([]WorktreeInfo, 0, len(blocks))
	for _, blk := range blocks {
		blk = strings.TrimSpace(blk)
		if blk == "" {
			continue
		}
		var info WorktreeInfo
		for _, line := range strings.Split(blk, "\n") {
			line = strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(line, "worktree "):
				info.Path = strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
			case strings.HasPrefix(line, "HEAD "):
				info.HeadSHA = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
				if len(info.HeadSHA) > 7 {
					info.ShortSHA = info.HeadSHA[:7]
				} else {
					info.ShortSHA = info.HeadSHA
				}
			case strings.HasPrefix(line, "branch "):
				info.BranchRef = strings.TrimSpace(strings.TrimPrefix(line, "branch "))
				info.Branch = strings.TrimPrefix(info.BranchRef, "refs/heads/")
			case line == "detached":
				info.Detached = true
			case line == "bare":
				info.Bare = true
			case line == "locked":
				info.Locked = true
			case strings.HasPrefix(line, "locked "):
				info.Locked = true
				info.LockReason = strings.TrimSpace(strings.TrimPrefix(line, "locked "))
			case line == "prunable":
				info.Prunable = true
			case strings.HasPrefix(line, "prunable "):
				info.Prunable = true
				info.PrunableReason = strings.TrimSpace(strings.TrimPrefix(line, "prunable "))
			}
		}
		if info.Path != "" {
			if len(out) == 0 {
				info.IsMain = true
			}
			out = append(out, info)
		}
	}
	return out
}

// ListWorktrees 列举仓库主工作区及全部链接工作树，并检查缺失/未提交改动状态。
func (m *GitManager) ListWorktrees(ctx context.Context, repo string) ([]WorktreeInfo, error) {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return nil, err
	}
	raw, err := m.gitBytes(ctx, top, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	entries := parseWorktreePorcelain(string(raw))
	for i := range entries {
		e := &entries[i]
		if e.Bare {
			continue
		}
		st, statErr := os.Stat(e.Path)
		if statErr != nil || !st.IsDir() {
			e.Missing = true
			continue
		}
		if e.IsMain {
			continue
		}
		if files, sErr := m.ReadWorkingTreeStatus(ctx, e.Path); sErr == nil && len(files) > 0 {
			e.Dirty = true
			e.DirtyFiles = len(files)
		}
	}
	return entries, nil
}

// RemoveWorktree 安全移除指定链接工作树（拒绝主工作区、锁定项、未授权脏工作树与仓外路径）。
func (m *GitManager) RemoveWorktree(ctx context.Context, repo, worktreePath string, opts WorktreeRemoveOptions) error {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return err
	}
	target := strings.TrimSpace(worktreePath)
	if target == "" {
		return &WorktreeRefusalError{Code: "outside_repo", Message: "worktree path cannot be empty"}
	}
	entries, err := m.ListWorktrees(ctx, top)
	if err != nil {
		return err
	}
	var matched *WorktreeInfo
	normTarget := normalizePathForMatch(target)
	for i := range entries {
		e := &entries[i]
		if sameDirectory(e.Path, target) || (e.Missing && normalizePathForMatch(e.Path) == normTarget) {
			matched = e
			break
		}
	}
	if matched == nil {
		return &WorktreeRefusalError{Code: "outside_repo", Message: fmt.Sprintf("worktree is not registered in repo: %s", target)}
	}
	if matched.IsMain {
		return &WorktreeRefusalError{Code: "main_worktree", Message: "cannot remove the main worktree"}
	}
	if matched.Locked {
		msg := "worktree is locked"
		if matched.LockReason != "" {
			msg += ": " + matched.LockReason
		}
		return &WorktreeRefusalError{Code: "locked", Message: msg}
	}
	if matched.Dirty && !opts.Force {
		return &WorktreeRefusalError{Code: "dirty", Message: fmt.Sprintf("worktree has %d uncommitted changes", matched.DirtyFiles)}
	}

	if matched.Missing {
		if _, err := m.PruneWorktrees(ctx, top); err != nil {
			return err
		}
	} else {
		args := []string{"worktree", "remove"}
		if opts.Force {
			args = append(args, "--force")
		}
		args = append(args, "--", matched.Path)
		if _, err := m.gitBytes(ctx, top, args...); err != nil {
			return err
		}
	}

	if opts.DeleteBranch && matched.Branch != "" {
		delFlag := "-d"
		// 仅允许对 dfs/wb-* 托管支流分支使用 -D，防止误强删用户普通功能分支。
		if opts.Force && strings.HasPrefix(matched.Branch, "dfs/wb-") {
			delFlag = "-D"
		}
		if _, err := m.gitBytes(ctx, top, "branch", delFlag, "--", matched.Branch); err != nil {
			return err
		}
	}
	return nil
}

// PruneWorktrees 清理已丢失目录的过期 worktree 元数据记录。
func (m *GitManager) PruneWorktrees(ctx context.Context, repo string) (WorktreePruneResult, error) {
	top, err := m.resolveRepoTop(ctx, repo)
	if err != nil {
		return WorktreePruneResult{}, err
	}
	bin, err := proc.CachedLookPath("git")
	if err != nil {
		return WorktreePruneResult{}, fmt.Errorf("git worktree prune: %w", err)
	}
	var stdout, stderr bytes.Buffer
	res, err := m.runner.Run(ctx, proc.Spec{
		Path:   bin,
		Args:   []string{"--no-replace-objects", "--literal-pathspecs", "--no-optional-locks", "worktree", "prune", "-v"},
		Dir:    top,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	combined := strings.TrimSpace(strings.TrimSpace(stdout.String()) + "\n" + strings.TrimSpace(stderr.String()))
	if err != nil {
		return WorktreePruneResult{}, fmt.Errorf("git worktree prune: %w: %s", err, combined)
	}
	if res.Fault != proc.FaultNone || res.ExitCode != 0 {
		return WorktreePruneResult{}, fmt.Errorf("git worktree prune: exit %d: %s", res.ExitCode, combined)
	}
	count := 0
	for _, line := range strings.Split(strings.ReplaceAll(combined, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return WorktreePruneResult{PrunedCount: count, Output: combined}, nil
}
