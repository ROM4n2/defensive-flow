// Package app 提供 CLI 与桌面端共享的异构多 Agent 工作台应用服务、文件锁、原子持久化与视图模型。
package app

import (
	"context"
	"fmt"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

const (
	// MaxFeedbackBytes 限制传给 Agent 的人工退回原因长度，避免超长或噪声注入。
	MaxFeedbackBytes = 800
	// MaxLogChunkBytes 限制单次读取证据日志的最大字节数（64 KiB）。
	MaxLogChunkBytes = 64 * 1024
)

// AppError 表示面向 CLI 与桌面端的统一结构化错误。
type AppError struct {
	Code            string          `json:"code"`
	Message         string          `json:"message"`
	Detail          string          `json:"detail,omitempty"`
	LogPath         string          `json:"log_path,omitempty"`
	Retryable       bool            `json:"retryable"`
	SuggestedAction SuggestedAction `json:"suggested_action,omitempty"`
}

func (e *AppError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return fmt.Sprintf("[%s] %s: %s", e.Code, e.Message, e.Detail)
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

// LockStatus 是由磁盘锁文件与实时进程探针共同派生的确定性锁状态。
type LockStatus string

const (
	LockUnlocked LockStatus = "unlocked"
	LockActive   LockStatus = "active"
	LockStale    LockStatus = "stale"
	LockUnknown  LockStatus = "unknown"
)

// LockInfo 描述当前运行目录单写锁（run.lock）的占用情况。
type LockInfo struct {
	Held      bool       `json:"held"`
	Status    LockStatus `json:"status"`
	PID       int        `json:"pid,omitempty"`
	Host      string     `json:"host,omitempty"`
	LockID    string     `json:"lock_id,omitempty"`
	Source    string     `json:"source,omitempty"`
	Operation string     `json:"operation,omitempty"`
	StartedAt time.Time  `json:"started_at,omitzero"`
}

// ActionState 由服务端唯一计算，前端与 CLI 只读消费，严禁客户端自行推导状态机规则。
type ActionState struct {
	CanEditDraft       bool `json:"can_edit_draft"`
	CanRunPlan         bool `json:"can_run_plan"`
	CanConfirmPlan     bool `json:"can_confirm_plan"`
	CanReturnPlan      bool `json:"can_return_plan"`
	CanExecuteStep     bool `json:"can_execute_step"`
	CanConfirmDelivery bool `json:"can_confirm_delivery"`
	CanReturnCandidate bool `json:"can_return_candidate"`
	CanUnlockStale     bool `json:"can_unlock_stale"`
}

// ProgressState 表达从磁盘权威快照直接派生的绝对进度。
type ProgressState struct {
	StageIndex   int `json:"stage_index"`
	StageTotal   int `json:"stage_total"`
	PlanRevision int `json:"plan_revision"`
	AttemptCount int `json:"attempt_count"`
	AttemptLimit int `json:"attempt_limit"`
}

// AttemptView 聚合单轮尝试的 Builder 来源、候选、验收结论、审查报告、证据明细与诊断日志路径。
type AttemptView struct {
	Attempt        int                    `json:"attempt"`
	BuilderProfile string                 `json:"builder_profile"`
	Candidate      string                 `json:"candidate"`
	Key            workflow.Key           `json:"key"`
	Report         *workflow.Report       `json:"report,omitempty"`
	Review         *workflow.ReviewReport `json:"review,omitempty"`
	Detail         *evidence.Detail       `json:"detail,omitempty"`
	DiagnosticLog  string                 `json:"diagnostic_log,omitempty"`
	FailureReason  string                 `json:"failure_reason,omitempty"`
}

// RunView 是面向 CLI inspect 与桌面端工作台视图的统一只读快照模型。
type RunView struct {
	RunDir        string                  `json:"run_dir"`
	RunFile       string                  `json:"run_file"`
	Repo          string                  `json:"repo,omitempty"`
	ReadOnly      bool                    `json:"read_only"`
	SchemaVersion int                     `json:"schema_version"`
	Mode          string                  `json:"mode"`
	Stage         workflow.Stage          `json:"stage"`
	Gate          workflow.Gate           `json:"gate,omitempty"`
	Roles         workflow.RoleBindings   `json:"roles"`
	RunID         string                  `json:"run_id,omitempty"`
	SpecSHA256    string                  `json:"spec_sha256,omitempty"`
	BaseSHA       string                  `json:"base_sha,omitempty"`
	Candidate      string                  `json:"candidate,omitempty"`
	StopReason     string                  `json:"stop_reason,omitempty"`
	ContractFrozen bool                    `json:"contract_frozen"`
	Draft          *TaskDraft              `json:"draft,omitempty"`
	Task           *workflow.Task          `json:"task,omitempty"`
	Run           workflow.Run            `json:"run"`
	PlanRevisions []workflow.PlanRevision `json:"plan_revisions,omitempty"`
	Attempts      []AttemptView           `json:"attempts,omitempty"`
	Events        []workflow.Event        `json:"events,omitempty"`
	ResultSHA256  []string                `json:"result_sha256,omitempty"`
	LastError     *AppError               `json:"last_error,omitempty"`
	HumanFeedback string                  `json:"human_feedback,omitempty"`
	UpdatedAt     time.Time               `json:"updated_at,omitzero"`
	Lock          LockInfo                `json:"lock"`
	Actions       ActionState             `json:"actions"`
	Progress      ProgressState           `json:"progress"`
}

// RepoInfo 表示本地 Git 仓库的只读探测结果。
type RepoInfo = workspace.RepoHead

// AgentProfile 与 AgentAvailability 对入口层重导出，避免 CLI/桌面端穿透引用 internal/executor。
type AgentProfile = executor.AgentProfile
type AgentAvailability = executor.AgentAvailability

// InitRequest 定义初始化 schema_version = 4 工作台运行目录的输入参数。
// OutDir 为空时依次按 ParentDir、索引 default_runs_dir、OS 本地默认目录自动生成新目录。
type InitRequest struct {
	Repo      string         `json:"repo"`
	OutDir    string         `json:"out_dir,omitempty"`
	ParentDir string         `json:"parent_dir,omitempty"`
	Source    string         `json:"source,omitempty"`
	Task      *workflow.Task `json:"task,omitempty"`
	SpecPath  string         `json:"spec_path,omitempty"`
}

// PlanRequest 定义触发 Planner 生成或重规划方案的输入参数。
type PlanRequest struct {
	RunDir          string     `json:"run_dir"`
	OverridePlanner string     `json:"override_planner,omitempty"`
	Source          string     `json:"source,omitempty"`
	OnStream        StreamSink `json:"-"`
}

// ConfirmPlanRequest 定义人工拍板方案的输入参数；草稿态下支持内联补全/微调契约字段并原子冻结。
type ConfirmPlanRequest struct {
	RunDir      string                 `json:"run_dir"`
	Note        string                 `json:"note,omitempty"`
	Brief       string                 `json:"brief,omitempty"`
	Acceptance  string                 `json:"acceptance,omitempty"`
	Scope       []string               `json:"scope,omitempty"`
	Verify      *workflow.VerifySpec   `json:"verify,omitempty"`
	Roles       *workflow.RoleBindings `json:"roles,omitempty"`
	MaxAttempts int                    `json:"max_attempts,omitempty"`
	Source      string                 `json:"source,omitempty"`
}

// ReturnPlanRequest 定义人工打回方案的输入参数。
type ReturnPlanRequest struct {
	RunDir string `json:"run_dir"`
	Reason string `json:"reason"`
	Source string `json:"source,omitempty"`
}

// StepRequest 定义在 build 阶段执行单轮 Builder -> Commit -> Verify -> (可选 Review) 的输入参数。
type StepRequest struct {
	RunDir           string     `json:"run_dir"`
	OverrideBuilder  string     `json:"override_builder,omitempty"`
	OverrideReviewer string     `json:"override_reviewer,omitempty"`
	SkipReviewer     bool       `json:"skip_reviewer,omitempty"`
	Source           string     `json:"source,omitempty"`
	OnStream         StreamSink `json:"-"`
}

// ReturnRequest 定义在交付或失败复核闸门人工退回候选的输入参数。
type ReturnRequest struct {
	RunDir    string `json:"run_dir"`
	Candidate string `json:"candidate,omitempty"`
	Reason    string `json:"reason"`
	StopAfter bool   `json:"stop_after"`
	Source    string `json:"source,omitempty"`
}

// LogChunk 表示按字节偏移分块读取的证据日志片段。
type LogChunk struct {
	Path    string `json:"path"`
	Offset  int64  `json:"offset"`
	Next    int64  `json:"next"`
	Total   int64  `json:"total"`
	EOF     bool   `json:"eof"`
	Content string `json:"content"`
}

// LogRequest 定义分块或尾部读取证据/诊断日志的输入参数。
type LogRequest struct {
	RunDir  string `json:"run_dir"`
	Attempt int    `json:"attempt"`
	Stream  string `json:"stream"`
	Offset  int64  `json:"offset,omitempty"`
	Tail    int64  `json:"tail,omitempty"`
	Limit   int64  `json:"limit,omitempty"`
}

// DiffRequest 定义只读读取候选提交变更的输入参数；Attempt 与 Candidate 互斥，均空时取最新候选。
type DiffRequest struct {
	RunDir    string `json:"run_dir"`
	Attempt   int    `json:"attempt,omitempty"`
	Candidate string `json:"candidate,omitempty"`
	Against   string `json:"against,omitempty"`
	Path      string `json:"path,omitempty"`
	StatOnly  bool   `json:"stat_only,omitempty"`
	MaxBytes  int64  `json:"max_bytes,omitempty"`
}

// DiffFileStat 描述候选提交中单个受影响文件的变更类型与行数统计。
type DiffFileStat = workspace.DiffFileStat

// DiffView 描述候选提交相对基准（base）或上一轮（prev）的只读变更视图。
type DiffView struct {
	RunDir     string         `json:"run_dir"`
	Attempt    int            `json:"attempt"`
	Against    string         `json:"against"`
	FromSHA    string         `json:"from_sha"`
	ToSHA      string         `json:"to_sha"`
	Files      []DiffFileStat `json:"files"`
	Patch      string         `json:"patch,omitempty"`
	Truncated  bool           `json:"truncated"`
	TotalBytes int64          `json:"total_bytes"`
}

// UnlockRequest 定义安全清理运行目录残留锁的输入参数。
type UnlockRequest struct {
	RunDir string `json:"run_dir"`
	Force  bool   `json:"force,omitempty"`
	Reason string `json:"reason,omitempty"`
	Source string `json:"source,omitempty"`
}

// UnlockResult 返回解锁前后锁状态、审计日志路径与最新运行快照。
type UnlockResult struct {
	RunDir      string   `json:"run_dir"`
	Unlocked    bool     `json:"unlocked"`
	Forced      bool     `json:"forced"`
	Previous    LockInfo `json:"previous"`
	AuditLog    string   `json:"audit_log,omitempty"`
	CurrentView RunView  `json:"view"`
}

// ProgressEvent 表示受控执行过程中的实时进度通知。
type ProgressEvent struct {
	RunDir    string         `json:"run_dir"`
	Kind      string         `json:"kind"`
	Message   string         `json:"message"`
	Stage     workflow.Stage `json:"stage,omitempty"`
	Gate      workflow.Gate  `json:"gate,omitempty"`
	Attempt   int            `json:"attempt,omitempty"`
	Timestamp time.Time      `json:"timestamp"`
}

// EventSink 接收执行过程中的状态通知，可为 nil。
type EventSink func(ProgressEvent)

// Dependencies 定义 app.Service 可注入的底层插槽依赖。
type Dependencies struct {
	Workspaces     workspace.Manager
	Profiles       *executor.ProfileRegistry
	Invoker        executor.Invoker
	Sessions       executor.SessionRuntime
	SessionsDir    string
	Verifiers      verifier.Verifier
	Proc           proc.Runner
	Starter        proc.Starter
	IndexStore     RunIndexStore
	AgentStore     AgentConfigStore
	DiagLog        DiagLogStore
	Terminal       TerminalPort
	RepoDetectors  []RepoDetector
	Extensions     *WorkbenchExtensionRegistry
	Hooks          []LifecycleHook
	RunSources     []RunSource
	DefaultRunsDir string
}

type workbenchSnapshot struct {
	workflow.Run
	Repo          string    `json:"repo"`
	Hashes        []string  `json:"result_sha256,omitempty"`
	LastError     *AppError `json:"last_error,omitempty"`
	HumanFeedback string    `json:"human_feedback,omitempty"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type lockRecord struct {
	PID       int       `json:"pid"`
	Host      string    `json:"host,omitempty"`
	LockID    string    `json:"lock_id,omitempty"`
	Source    string    `json:"source"`
	Operation string    `json:"operation"`
	StartedAt time.Time `json:"started_at"`
}

type loadedWorkbench struct {
	runDir string
	snap   workbenchSnapshot
	task   workflow.Task
	draft  *TaskDraft
}

var _ context.Context = context.Background()
