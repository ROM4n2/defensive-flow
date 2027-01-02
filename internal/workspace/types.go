package workspace

import (
	"context"
	"errors"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// DefaultDiffMaxBytes 限制单次读取提交补丁的默认最大字节数（64 KiB）。
	DefaultDiffMaxBytes = 64 * 1024
	// HardDiffMaxBytes 限制单次读取提交补丁的硬性上限字节数（256 KiB）。
	HardDiffMaxBytes = 256 * 1024
	// DefaultGraphLimit 限制单次只读 Git Graph 返回的默认提交数量。
	DefaultGraphLimit = 80
	// HardGraphLimit 限制单次只读 Git Graph 返回的最大提交数量。
	HardGraphLimit = 200
)

// ErrNoEdit 表示 Builder 退出后工作树没有任何变更可提交。
var ErrNoEdit = errors.New("builder returned no edit")

// ErrScopeViolation 表示 Builder 改动了超出 Task.Scope 允许前缀的文件路径。
var ErrScopeViolation = errors.New("builder changes violate task scope")

// RepoHead 表示对本地 Git 仓库当前 HEAD、洁净状态与已跟踪普通文件的只读探测结果。
type RepoHead struct {
	Root      string   `json:"root"`
	Branch    string   `json:"branch"`
	HeadSHA   string   `json:"head_sha"`
	Clean     bool     `json:"clean"`
	EditPaths []string `json:"edit_paths"`
	HasGoMod  bool     `json:"has_go_mod"`
}

// DiffFileStat 描述两次提交间单个受影响文件的变更类型与行数统计。
type DiffFileStat struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
}

// DiffOptions 描述只读提交对比的过滤与大小限制参数。
type DiffOptions struct {
	FilterPath string
	StatOnly   bool
	MaxBytes   int64
}

// DiffResult 描述只读对比两个 Git 提交得到的变更摘要与有界补丁内容。
type DiffResult struct {
	FromSHA    string         `json:"from_sha"`
	ToSHA      string         `json:"to_sha"`
	Files      []DiffFileStat `json:"files"`
	Patch      string         `json:"patch,omitempty"`
	Truncated  bool           `json:"truncated"`
	TotalBytes int64          `json:"total_bytes"`
}

// Session 抽象单次运行对应的隔离工作树会话。
type Session interface {
	Root() string
	BuilderDir() string
	Parent() string
	BranchRef() string
	Commit(ctx context.Context, parent, message string) (string, error)
	Checkout(ctx context.Context, k workflow.Key) (string, error)
	CheckSource(ctx context.Context) error
	CheckBuilder(ctx context.Context, parent string) error
	CheckClean(ctx context.Context, dir, head string) error
}

// CommitGraphNode 描述只读 git log 解析出的单个提交拓扑节点。
type CommitGraphNode struct {
	SHA         string    `json:"sha"`
	ShortSHA    string    `json:"short_sha"`
	Parents     []string  `json:"parents,omitempty"`
	Refs        []string  `json:"refs,omitempty"`
	Author      string    `json:"author"`
	Subject     string    `json:"subject"`
	CommittedAt time.Time `json:"committed_at,omitzero"`
}

// GraphOptions 定义只读 Git Graph 查询范围与数量上限。
type GraphOptions struct {
	Limit      int
	IncludeAll bool
	ExtraRefs  []string
}

// CommitGraphResult 返回仓库当前 HEAD、分支及有界提交拓扑列表。
type CommitGraphResult struct {
	HeadSHA   string            `json:"head_sha"`
	Branch    string            `json:"branch"`
	Nodes     []CommitGraphNode `json:"nodes"`
	Truncated bool              `json:"truncated"`
}

// CommitDetail 描述单个提交的完整元信息、正文、改动文件清单与 unified diff。
type CommitDetail struct {
	SHA         string         `json:"sha"`
	ShortSHA    string         `json:"short_sha"`
	Parents     []string       `json:"parents,omitempty"`
	Refs        []string       `json:"refs,omitempty"`
	Author      string         `json:"author"`
	AuthorEmail string         `json:"author_email,omitempty"`
	CommittedAt time.Time      `json:"committed_at,omitzero"`
	Subject     string         `json:"subject"`
	Body        string         `json:"body,omitempty"`
	Files       []DiffFileStat `json:"files"`
	Patch       string         `json:"patch,omitempty"`
	Truncated   bool           `json:"truncated"`
	TotalBytes  int64          `json:"total_bytes"`
}

// WorkingTreeFile 描述工作区中单个未提交文件的状态与行数统计。
type WorkingTreeFile struct {
	Path      string `json:"path"`
	OrigPath  string `json:"orig_path,omitempty"`
	Status    string `json:"status"` // "M" | "A" | "D" | "R" | "?"
	Staged    bool   `json:"staged,omitempty"`
	Untracked bool   `json:"untracked,omitempty"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
}

// WorkingTreeDiffResult 描述主工作区当前未提交改动（含已跟踪与未跟踪文件）的有界 Diff。
type WorkingTreeDiffResult struct {
	Repo       string            `json:"repo"`
	Branch     string            `json:"branch"`
	HeadSHA    string            `json:"head_sha,omitempty"`
	Files      []WorkingTreeFile `json:"files"`
	Patch      string            `json:"patch,omitempty"`
	Truncated  bool              `json:"truncated"`
	TotalBytes int64             `json:"total_bytes"`
}

// Manager 抽象 Git 仓库探测、工作树准备/恢复与只读 Diff/Graph 能力。
type Manager interface {
	InspectRepo(ctx context.Context, repo string) (RepoHead, error)
	Prepare(ctx context.Context, repo, outDir, runID string, task workflow.Task) (Session, error)
	Open(ctx context.Context, outDir, parentSHA string, nextRound int) (Session, error)
	WithCandidateCheckout(ctx context.Context, repo, candidate string, run func(string) error) error
	ReadCommitDiff(ctx context.Context, repo, fromSHA, toSHA string, opts DiffOptions) (DiffResult, error)
	ReadCommitGraph(ctx context.Context, repo string, opts GraphOptions) (CommitGraphResult, error)
	ReadCommitDetail(ctx context.Context, repo, sha string, maxBytes int64) (CommitDetail, error)
	ReadWorkingTreeStatus(ctx context.Context, repo string) ([]WorkingTreeFile, error)
	ReadWorkingTreeDiff(ctx context.Context, repo string, opts DiffOptions) (WorkingTreeDiffResult, error)
	DiscardWorkingTreeFile(ctx context.Context, repo, relPath string) error
	StageWorkingTreeFile(ctx context.Context, repo, relPath string) error
	UnstageWorkingTreeFile(ctx context.Context, repo, relPath string) error
	ApplyWorkingTreePatch(ctx context.Context, repo, patch string, mode WorkingTreePatchMode) error
	StageAllWorkingTree(ctx context.Context, repo string) error
	UnstageAllWorkingTree(ctx context.Context, repo string) error
	CommitStagedChanges(ctx context.Context, repo, message string) (CommitResult, error)
	ListBranches(ctx context.Context, repo string) ([]BranchEntry, error)
	SwitchBranch(ctx context.Context, repo, branch string) error
	CreateBranch(ctx context.Context, repo, name, startPoint string) error
	ListStashes(ctx context.Context, repo string) ([]StashEntry, error)
	PushStash(ctx context.Context, repo, message string, includeUntracked bool) error
	ApplyStash(ctx context.Context, repo, ref string, pop bool) error
	DropStash(ctx context.Context, repo, ref string) error
	ListWorktrees(ctx context.Context, repo string) ([]WorktreeInfo, error)
	RemoveWorktree(ctx context.Context, repo, worktreePath string, opts WorktreeRemoveOptions) error
	PruneWorktrees(ctx context.Context, repo string) (WorktreePruneResult, error)
	CheckoutDetached(ctx context.Context, repo, worktreesRoot, tag, candidateSHA string) (DetachedCheckout, error)
	InspectWorktreeOwnership(ctx context.Context, req OwnershipCheckRequest) (WorktreeOwnership, error)
}

type allowDirtySourceKey struct{}

// WithAllowDirtySource 允许在源仓库存在未跟踪/未提交改动时创建与使用隔离 Worktree（支流/派工场景）。
func WithAllowDirtySource(ctx context.Context) context.Context {
	return context.WithValue(ctx, allowDirtySourceKey{}, true)
}

func allowDirtySource(ctx context.Context) bool {
	v, _ := ctx.Value(allowDirtySourceKey{}).(bool)
	return v
}
