package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// ManagedWorktree 在 Git 工作树物理状态之上叠加会话/支流归属与宿主安全可清理性。
type ManagedWorktree struct {
	workspace.WorktreeInfo
	SessionID      string `json:"session_id,omitempty"`
	SessionTitle   string `json:"session_title,omitempty"`
	TributaryID    string `json:"tributary_id,omitempty"`
	TributaryTitle string `json:"tributary_title,omitempty"`
	Absorbed       bool   `json:"absorbed,omitempty"`
	ManagedByFlow  bool   `json:"managed_by_flow,omitempty"`
	ActiveTurn     bool   `json:"active_turn,omitempty"`
	Removable      bool   `json:"removable"`
	RefusalCode    string `json:"refusal_code,omitempty"`
	RefusalReason  string `json:"refusal_reason,omitempty"`
}

// ListRepoWorktreesResult 返回仓库工作树清单与支流关联元数据。
type ListRepoWorktreesResult struct {
	Repo      string            `json:"repo"`
	Worktrees []ManagedWorktree `json:"worktrees"`
}

// RemoveRepoWorktreeRequest 描述安全移除指定工作树的请求。
type RemoveRepoWorktreeRequest struct {
	Repo         string `json:"repo"`
	WorktreePath string `json:"worktree_path"`
	Force        bool   `json:"force,omitempty"`
	DeleteBranch bool   `json:"delete_branch,omitempty"`
}

// PruneRepoWorktreesResult 复用 workspace.WorktreePruneResult。
type PruneRepoWorktreesResult = workspace.WorktreePruneResult

type tributaryWorktreeRef struct {
	sessionID    string
	sessionTitle string
	tribID       string
	tribTitle    string
	absorbed     bool
	activeTurn   bool
}

func sameWorktreePath(a, b string) bool {
	na := strings.TrimSpace(a)
	nb := strings.TrimSpace(b)
	if na == "" || nb == "" {
		return false
	}
	if absA, err := filepath.Abs(filepath.Clean(na)); err == nil {
		na = absA
	}
	if absB, err := filepath.Abs(filepath.Clean(nb)); err == nil {
		nb = absB
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(na, nb)
	}
	return na == nb
}

func (s *Service) indexRepoTributaryWorktrees(repo string) map[string]tributaryWorktreeRef {
	out := make(map[string]tributaryWorktreeRef)
	root := s.resolveSessionsDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	targetRepo := normalizeCatalogPath(repo)
	for _, entry := range entries {
		if !entry.IsDir() || !validSessionID(entry.Name()) {
			continue
		}
		sessDir := filepath.Join(root, entry.Name())
		rec, rErr := loadSessionRecord(sessDir)
		if rErr != nil || normalizeCatalogPath(rec.Repo) != targetRepo {
			continue
		}
		tribsRoot := filepath.Join(sessDir, tributariesDirName)
		tEntries, _ := os.ReadDir(tribsRoot)
		for _, te := range tEntries {
			if !te.IsDir() || !validSessionID(te.Name()) {
				continue
			}
			trib, tErr := loadTributaryRecord(filepath.Join(tribsRoot, te.Name()))
			if tErr != nil || strings.TrimSpace(trib.WorktreePath) == "" {
				continue
			}
			rtStatus := s.sessions.Status(tributaryRuntimeKey(rec.ID, trib.ID))
			active := rtStatus.State == executor.SessionBusy || trib.Status == "running"
			key := normalizeCatalogPath(trib.WorktreePath)
			out[key] = tributaryWorktreeRef{
				sessionID:    rec.ID,
				sessionTitle: rec.Title,
				tribID:       trib.ID,
				tribTitle:    trib.Title,
				absorbed:     trib.Absorbed,
				activeTurn:   active,
			}
		}
	}
	return out
}

func classifyManagedWorktree(wt workspace.WorktreeInfo, ref tributaryWorktreeRef, hasRef bool) ManagedWorktree {
	mw := ManagedWorktree{
		WorktreeInfo: wt,
		Removable:    true,
	}
	if hasRef {
		mw.SessionID = ref.sessionID
		mw.SessionTitle = ref.sessionTitle
		mw.TributaryID = ref.tribID
		mw.TributaryTitle = ref.tribTitle
		mw.Absorbed = ref.absorbed
		mw.ManagedByFlow = true
		mw.ActiveTurn = ref.activeTurn
	} else if strings.HasPrefix(wt.Branch, "dfs/wb-") {
		mw.ManagedByFlow = true
	}

	switch {
	case wt.IsMain:
		mw.Removable = false
		mw.RefusalCode = "main_worktree"
		mw.RefusalReason = "主工作区不可移除"
	case mw.ActiveTurn:
		mw.Removable = false
		mw.RefusalCode = "active_tributary"
		mw.RefusalReason = "关联支流正在运行，请先中止或等待完成"
	case wt.Locked:
		mw.Removable = false
		mw.RefusalCode = "locked"
		if wt.LockReason != "" {
			mw.RefusalReason = "工作树已锁定：" + wt.LockReason
		} else {
			mw.RefusalReason = "工作树已锁定"
		}
	case wt.Dirty:
		mw.Removable = true
		mw.RefusalCode = "dirty"
		mw.RefusalReason = "存在未提交改动，强制移除将丢弃这些改动"
	}
	return mw
}

// ListRepoWorktrees 列举仓库全部 Worktree 并关联本地支流状态与安全可清理判定。
func (s *Service) ListRepoWorktrees(ctx context.Context, repo string) (ListRepoWorktreesResult, error) {
	r := strings.TrimSpace(repo)
	if r == "" {
		return ListRepoWorktreesResult{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	rawList, err := s.workspaces.ListWorktrees(opCtx, r)
	if err != nil {
		return ListRepoWorktreesResult{}, appErr("git", "读取 Worktree 列表失败", err.Error(), r, false)
	}
	refs := s.indexRepoTributaryWorktrees(r)
	out := make([]ManagedWorktree, 0, len(rawList))
	for _, wt := range rawList {
		ref, hasRef := refs[normalizeCatalogPath(wt.Path)]
		out = append(out, classifyManagedWorktree(wt, ref, hasRef))
	}
	return ListRepoWorktreesResult{Repo: r, Worktrees: out}, nil
}

// RemoveRepoWorktree 在复核无活跃支流回合后安全移除指定 Worktree，并返回最新清单。
func (s *Service) RemoveRepoWorktree(ctx context.Context, req RemoveRepoWorktreeRequest) (ListRepoWorktreesResult, error) {
	r := strings.TrimSpace(req.Repo)
	target := strings.TrimSpace(req.WorktreePath)
	if r == "" || target == "" {
		return ListRepoWorktreesResult{}, appErr("input", "必须指定仓库路径与 Worktree 路径", "", "", false)
	}

	refs := s.indexRepoTributaryWorktrees(r)
	for pathKey, ref := range refs {
		if sameWorktreePath(pathKey, target) && ref.activeTurn {
			return ListRepoWorktreesResult{}, appErr("input", "关联支流正在运行，拒绝移除 Worktree", ref.tribID, target, true)
		}
	}

	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	err := s.workspaces.RemoveWorktree(opCtx, r, target, workspace.WorktreeRemoveOptions{
		Force:        req.Force,
		DeleteBranch: req.DeleteBranch,
	})
	if err != nil {
		var refErr *workspace.WorktreeRefusalError
		if errors.As(err, &refErr) {
			return ListRepoWorktreesResult{}, appErr("git", "无法移除 Worktree", refErr.Message, refErr.Code, false)
		}
		return ListRepoWorktreesResult{}, appErr("git", "移除 Worktree 失败", err.Error(), target, false)
	}
	return s.ListRepoWorktrees(ctx, r)
}

// PruneRepoWorktrees 清理已丢失目录的过期 Git Worktree 元数据。
func (s *Service) PruneRepoWorktrees(ctx context.Context, repo string) (PruneRepoWorktreesResult, error) {
	r := strings.TrimSpace(repo)
	if r == "" {
		return PruneRepoWorktreesResult{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	opCtx, cancel := context.WithTimeout(ctx, s.diffTimeoutOrDefault())
	defer cancel()
	res, err := s.workspaces.PruneWorktrees(opCtx, r)
	if err != nil {
		return PruneRepoWorktreesResult{}, appErr("git", "清理过期 Worktree 元数据失败", err.Error(), r, false)
	}
	return res, nil
}
