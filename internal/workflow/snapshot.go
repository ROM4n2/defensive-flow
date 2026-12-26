package workflow

import "time"

// SnapshotSchemaVersion 标识传输无关权威会话快照当前支持的 schema 版本。
const SnapshotSchemaVersion = 1

// LifecyclePhase 表示支流在权威快照中的统一生命周期阶段。
type LifecyclePhase string

const (
	PhaseIdle              LifecyclePhase = "idle"
	PhaseRunning           LifecyclePhase = "running"
	PhaseVerifying         LifecyclePhase = "verifying"
	PhaseAwaitingManual    LifecyclePhase = "awaiting_manual"
	PhaseNeedsConfirmation LifecyclePhase = "needs_confirmation"
	PhaseReadyToAbsorb     LifecyclePhase = "ready_to_absorb"
	PhaseAbsorbed          LifecyclePhase = "absorbed"
	PhaseFailed            LifecyclePhase = "failed"
	PhaseCancelled         LifecyclePhase = "cancelled"
	PhasePausedGuard       LifecyclePhase = "paused_guard_failure"
)

// LifecycleEventKind 定义 ACP/CLI 执行器归一化后的生命周期事件类型。
type LifecycleEventKind string

const (
	LifecycleStarted   LifecycleEventKind = "started"
	LifecycleToolStart LifecycleEventKind = "tool_start"
	LifecycleToolEnd   LifecycleEventKind = "tool_end"
	LifecycleExited    LifecycleEventKind = "exited"
	LifecycleFailed    LifecycleEventKind = "failed"
	LifecycleCancelled LifecycleEventKind = "cancelled"
)

// PendingActionKind 定义权威待办动作的类型。
type PendingActionKind string

const (
	PendingManualCriterion PendingActionKind = "manual_criterion"
	PendingConfirmRecovery PendingActionKind = "confirm_recovery"
	PendingAbsorbTributary PendingActionKind = "absorb_tributary"
	PendingBranchProposal  PendingActionKind = "branch_proposal"
	PendingGuardApproval   PendingActionKind = "guard_approval"
)

// StateDeltaKind 定义权威状态增量事件的类型。
type StateDeltaKind string

const (
	StateDeltaSnapshotReplaced StateDeltaKind = "snapshot_replaced"
	StateDeltaTributaryChanged StateDeltaKind = "tributary_changed"
	StateDeltaLifecycle        StateDeltaKind = "lifecycle"
	StateDeltaPendingChanged   StateDeltaKind = "pending_changed"
)

// DeltaAction 表示客户端对收到增量事件的处理动作。
type DeltaAction string

const (
	DeltaDrop   DeltaAction = "drop"
	DeltaApply  DeltaAction = "apply"
	DeltaResync DeltaAction = "resync"
)

// UsageSummary 是可空指针表示的用量摘要；字段为 nil 表示宿主未提供该观测值（严禁臆测）。
type UsageSummary struct {
	InputTokens  *int64   `json:"input_tokens,omitempty"`
	OutputTokens *int64   `json:"output_tokens,omitempty"`
	TotalTokens  *int64   `json:"total_tokens,omitempty"`
	CostUSD      *float64 `json:"cost_usd,omitempty"`
}

// HasData 返回宿主是否显式提供了至少一项用量指标。
func (u *UsageSummary) HasData() bool {
	if u == nil {
		return false
	}
	return u.InputTokens != nil || u.OutputTokens != nil || u.TotalTokens != nil || u.CostUSD != nil
}

// LifecycleEvent 是跨执行器归一化的运行事实事件（为 C3 #12 与 #26 预留 Phase/ElapsedMs/Usage）。
type LifecycleEvent struct {
	Seq         int64              `json:"seq"`
	SessionID   string             `json:"session_id,omitempty"`
	TributaryID string             `json:"tributary_id,omitempty"`
	AttemptID   string             `json:"attempt_id,omitempty"`
	ProfileID   string             `json:"profile_id,omitempty"`
	Kind        LifecycleEventKind `json:"kind"`
	Phase       LifecyclePhase     `json:"phase,omitempty"`
	ToolName    string             `json:"tool_name,omitempty"`
	Status      string             `json:"status,omitempty"`
	Detail      string             `json:"detail,omitempty"`
	ElapsedMs   *int64             `json:"elapsed_ms,omitempty"`
	Usage       *UsageSummary      `json:"usage,omitempty"`
	Timestamp   time.Time          `json:"timestamp"`
}

// PendingAction 描述当前仍有效、需用户处理或确认的权威待办项。
type PendingAction struct {
	ActionID      string            `json:"action_id"`
	Kind          PendingActionKind `json:"kind"`
	TributaryID   string            `json:"tributary_id,omitempty"`
	AttemptID     string            `json:"attempt_id,omitempty"`
	CandidateSHA  string            `json:"candidate_sha,omitempty"`
	SpecVersion   int               `json:"spec_version,omitempty"`
	CriterionID   string            `json:"criterion_id,omitempty"`
	PolicyVersion string            `json:"policy_version,omitempty"`
	Title         string            `json:"title"`
	Reason        string            `json:"reason,omitempty"`
}

// TributaryAcceptanceSnapshot 是权威快照中携带的 L0 紧凑验收摘要（与 app.AcceptanceSummary 同构）。
type TributaryAcceptanceSnapshot struct {
	HasSpec           bool             `json:"has_spec"`
	HasEvidence       bool             `json:"has_evidence"`
	SpecVersion       int              `json:"spec_version,omitempty"`
	SpecSHA256        string           `json:"spec_sha256,omitempty"`
	AllRequiredPassed bool             `json:"all_required_passed"`
	Counts            AcceptanceCounts `json:"counts"`
	Label             string           `json:"label"`
	GateEligible      bool             `json:"gate_eligible"`
	GateReason        string           `json:"gate_reason,omitempty"`
}

// TributarySnapshot 是单条支流的权威只读投影，严格分离执行器退出状态与独立验收结论。
type TributarySnapshot struct {
	TributaryID     string                       `json:"tributary_id"`
	Title           string                       `json:"title"`
	WorkerProfile   string                       `json:"worker_profile"`
	Phase           LifecyclePhase               `json:"phase"`
	AttemptID       string                       `json:"attempt_id,omitempty"`
	AttemptSeq      int                          `json:"attempt_seq,omitempty"`
	StartSHA        string                       `json:"start_sha,omitempty"`
	CandidateSHA    string                       `json:"candidate_sha,omitempty"`
	PolicyVersion   string                       `json:"policy_version,omitempty"`
	GuardState      string                       `json:"guard_state,omitempty"`
	ExecutorExited  bool                         `json:"executor_exited"`
	ExecutorOutcome string                       `json:"executor_outcome,omitempty"`
	Recovery        *RecoveryObservation         `json:"recovery,omitempty"`
	Acceptance      *TributaryAcceptanceSnapshot `json:"acceptance,omitempty"`
	LastLifecycle   *LifecycleEvent              `json:"last_lifecycle,omitempty"`
	ExternalRefs    map[string]string            `json:"external_refs,omitempty"`
	UpdatedAt       time.Time                    `json:"updated_at"`
}

// SessionSnapshot 是传输无关的会话权威只读快照。
type SessionSnapshot struct {
	SchemaVersion  int                 `json:"schema_version"`
	SessionID      string              `json:"session_id"`
	StateVersion   uint64              `json:"state_version"`
	GeneratedAt    time.Time           `json:"generated_at"`
	MainPhase      LifecyclePhase      `json:"main_phase"`
	Tributaries    []TributarySnapshot `json:"tributaries"`
	PendingActions []PendingAction     `json:"pending_actions"`
}

// StateDeltaEvent 携带单调递增 state_version，用于客户端去重与缺口自动重同步。
type StateDeltaEvent struct {
	SessionID      string             `json:"session_id"`
	StateVersion   uint64             `json:"state_version"`
	Kind           StateDeltaKind     `json:"kind"`
	TributaryID    string             `json:"tributary_id,omitempty"`
	AttemptID      string             `json:"attempt_id,omitempty"`
	CandidateSHA   string             `json:"candidate_sha,omitempty"`
	Lifecycle      *LifecycleEvent    `json:"lifecycle,omitempty"`
	Tributary      *TributarySnapshot `json:"tributary,omitempty"`
	PendingActions *[]PendingAction   `json:"pending_actions,omitempty"`
	Timestamp      time.Time          `json:"timestamp"`
}

// ShouldApplyStateDelta 比较本地与事件版本号：<= 本地则丢弃，+1 则应用，> +1 则触发快照重同步。
func ShouldApplyStateDelta(localVersion, eventVersion uint64) DeltaAction {
	if eventVersion == 0 || eventVersion <= localVersion {
		return DeltaDrop
	}
	if eventVersion == localVersion+1 {
		return DeltaApply
	}
	return DeltaResync
}

// IsStaleAttemptEvent 判断生命周期或状态事件是否来自已被取代的旧尝试。
func IsStaleAttemptEvent(currentAttemptID, eventAttemptID string) bool {
	if currentAttemptID == "" || eventAttemptID == "" {
		return false
	}
	return currentAttemptID != eventAttemptID
}

// PendingActionsDelta 构造用于 StateDeltaEvent 的待办列表指针：
// 返回值永远指向非 nil 切片，从而 nil 指针省略字段表示「保持不变」，
// 空切片指针序列化为 "pending_actions":[] 表示「显式清空」。
func PendingActionsDelta(actions []PendingAction) *[]PendingAction {
	if len(actions) == 0 {
		empty := []PendingAction{}
		return &empty
	}
	cp := make([]PendingAction, len(actions))
	copy(cp, actions)
	return &cp
}
