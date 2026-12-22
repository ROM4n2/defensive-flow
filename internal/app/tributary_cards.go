package app

import (
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

const (
	maxVerifyOutputBytes = 16 * 1024
	defaultVerifyTimeout = 5 * time.Minute
)

// WorkerDispatchCard 记录一次 Worker 在隔离 Git Worktree 中执行后的结构化结果卡片。
type WorkerDispatchCard struct {
	ProfileID   string                   `json:"profile_id"`
	Brief       string                   `json:"brief"`
	WorktreeDir string                   `json:"worktree_dir,omitempty"`
	BaseSHA     string                   `json:"base_sha,omitempty"`
	CommitSHA   string                   `json:"commit_sha,omitempty"`
	Files       []workspace.DiffFileStat `json:"files,omitempty"`
	Patch       string                   `json:"patch,omitempty"`
	Truncated   bool                     `json:"truncated,omitempty"`
	NoEdit      bool                     `json:"no_edit,omitempty"`
	DurationMs  int64                    `json:"duration_ms"`
	Error       string                   `json:"error,omitempty"`
}

// SessionVerifyCard 记录在指定候选 SHA 的独立 Worktree 中按需触发的可选验证结果（不阻塞对话）。
type SessionVerifyCard struct {
	Command     []string `json:"command"`
	WorktreeDir string   `json:"worktree_dir"`
	CommitSHA   string   `json:"commit_sha,omitempty"`
	Passed      bool     `json:"passed"`
	Stale       bool     `json:"stale,omitempty"`
	ExitCode    int      `json:"exit_code"`
	Output      string   `json:"output,omitempty"`
	DurationMs  int64    `json:"duration_ms"`
}
