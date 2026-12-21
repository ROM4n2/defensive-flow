package app

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// defaultDiffTimeout 限制单次只读 Diff 查询时长，避免 Git 子进程挂起阻塞调用方。
const defaultDiffTimeout = 30 * time.Second

func isFullCommitSHA(s string) bool {
	if len(s) != 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// WorkingTreeFile 与 WorkingTreeDiffResult 复用 workspace 类型定义，供入口层经 internal/app 访问。
type WorkingTreeFile = workspace.WorkingTreeFile
type WorkingTreeDiffResult = workspace.WorkingTreeDiffResult

// WorkingTreeDiffRequest 描述只读获取主工作区未提交改动的请求。
type WorkingTreeDiffRequest struct {
	Repo     string `json:"repo"`
	Path     string `json:"path,omitempty"`
	StatOnly bool   `json:"stat_only,omitempty"`
	MaxBytes int64  `json:"max_bytes,omitempty"`
}

// DiscardWorkingTreeFileRequest 描述安全放弃单个未提交文件改动的请求。
type DiscardWorkingTreeFileRequest struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
}

// ReadWorkingTreeDiff 只读返回指定仓库主工作区相对 HEAD 的全部未提交改动（含未跟踪文件预览）。
func (s *Service) ReadWorkingTreeDiff(ctx context.Context, req WorkingTreeDiffRequest) (WorkingTreeDiffResult, error) {
	repo := strings.TrimSpace(req.Repo)
	if repo == "" {
		return WorkingTreeDiffResult{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	if req.Path != "" {
		if err := validateDiffPath(req.Path); err != nil {
			return WorkingTreeDiffResult{}, appErr("input", "非法的路径过滤参数", err.Error(), "", false)
		}
	}
	if req.MaxBytes < 0 {
		return WorkingTreeDiffResult{}, appErr("input", "max_bytes 不能为负数", fmt.Sprintf("max_bytes=%d", req.MaxBytes), "", false)
	}
	diffCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	res, err := s.workspaces.ReadWorkingTreeDiff(diffCtx, repo, workspace.DiffOptions{
		FilterPath: req.Path,
		StatOnly:   req.StatOnly,
		MaxBytes:   req.MaxBytes,
	})
	if err != nil {
		return WorkingTreeDiffResult{}, appErr("git", "读取工作区未提交改动失败", err.Error(), repo, false)
	}
	return res, nil
}

// DiscardWorkingTreeFile 安全放弃指定仓库主工作区中单个未提交文件的改动。
func (s *Service) DiscardWorkingTreeFile(ctx context.Context, req DiscardWorkingTreeFileRequest) error {
	repo := strings.TrimSpace(req.Repo)
	if repo == "" {
		return appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		return appErr("input", "必须指定要回滚的文件路径", "", "", false)
	}
	if err := validateDiffPath(path); err != nil {
		return appErr("input", "非法的回滚文件路径", err.Error(), path, false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	if err := s.workspaces.DiscardWorkingTreeFile(opCtx, repo, path); err != nil {
		return appErr("git", "放弃单个文件改动失败", err.Error(), path, false)
	}
	return nil
}

// RepoDiffRequest 描述在指定仓库中只读对比任意两个提交（如支流、main/HEAD 或历史提交）的请求。
type RepoDiffRequest struct {
	Repo     string `json:"repo"`
	FromSHA  string `json:"from_sha"`
	ToSHA    string `json:"to_sha"`
	Path     string `json:"path,omitempty"`
	StatOnly bool   `json:"stat_only,omitempty"`
	MaxBytes int64  `json:"max_bytes,omitempty"`
}

// ReadRepoDiff 只读对比仓库中任意两个已提交 SHA，复用 workspace.ReadCommitDiff。
func (s *Service) ReadRepoDiff(ctx context.Context, req RepoDiffRequest) (DiffView, error) {
	repo := strings.TrimSpace(req.Repo)
	if repo == "" {
		return DiffView{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	if !isFullCommitSHA(req.FromSHA) || !isFullCommitSHA(req.ToSHA) {
		return DiffView{}, appErr("input", "from_sha 与 to_sha 必须是 40 位小写十六进制提交 SHA", fmt.Sprintf("from=%s to=%s", req.FromSHA, req.ToSHA), "", false)
	}
	if req.Path != "" {
		if err := validateDiffPath(req.Path); err != nil {
			return DiffView{}, appErr("input", "非法的路径过滤参数", err.Error(), "", false)
		}
	}
	if req.MaxBytes < 0 {
		return DiffView{}, appErr("input", "max_bytes 不能为负数", fmt.Sprintf("max_bytes=%d", req.MaxBytes), "", false)
	}
	diffCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	diff, err := s.workspaces.ReadCommitDiff(diffCtx, repo, req.FromSHA, req.ToSHA, workspace.DiffOptions{
		FilterPath: req.Path,
		StatOnly:   req.StatOnly,
		MaxBytes:   req.MaxBytes,
	})
	if err != nil {
		return DiffView{}, appErr("git", "对比两个提交差异失败", err.Error(), repo, false)
	}
	files := make([]DiffFileStat, 0, len(diff.Files))
	files = append(files, diff.Files...)
	return DiffView{
		RunDir:     repo,
		Against:    "compare",
		FromSHA:    req.FromSHA,
		ToSHA:      req.ToSHA,
		Files:      files,
		Patch:      diff.Patch,
		Truncated:  diff.Truncated,
		TotalBytes: diff.TotalBytes,
	}, nil
}

// validateDiffPath 在应用层前置校验路径过滤参数，使非法输入归类为 input；
// 与 internal/workspace 的只读 Diff 边界保持同一规则，由引擎再次防御。
func validateDiffPath(p string) error {
	if p == "." || !fs.ValidPath(p) || filepath.IsAbs(p) || strings.ContainsAny(p, "\\:\n\r\t") {
		return fmt.Errorf("invalid diff filter path: %q", p)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("invalid diff filter path: %q", p)
		}
	}
	return nil
}
