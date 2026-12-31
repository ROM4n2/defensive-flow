package workflow

import "time"

// CompactionOutcome 表示宿主对一次上下文压缩请求的权威分类终态。
type CompactionOutcome string

const (
	CompactionOutcomeCompleted    CompactionOutcome = "completed"
	CompactionOutcomeUnsupported  CompactionOutcome = "unsupported"
	CompactionOutcomeRefused      CompactionOutcome = "refused"
	CompactionOutcomeCancelled    CompactionOutcome = "cancelled"
	CompactionOutcomeUnverifiable CompactionOutcome = "unverifiable"
)

// CompactionProtocolStatus 对应 ACP session/update 中 compaction_update 的标准状态值。
const (
	CompactionStatusInProgress = "in_progress"
	CompactionStatusCompleted  = "completed"
	CompactionStatusFailed     = "failed"
	CompactionStatusCancelled  = "cancelled"
)

// CompactionEvent 记录单个 ACP 回合内观测到的压缩生命周期事实。
// Status 保持 string 以按开放枚举语义透传未知协议状态值。
type CompactionEvent struct {
	CompactionID string    `json:"compaction_id,omitempty"`
	Status       string    `json:"status,omitempty"`
	Summary      string    `json:"summary,omitempty"`
	Error        string    `json:"error,omitempty"`
	ObservedAt   time.Time `json:"observed_at,omitzero"`
	ClosedByHost bool      `json:"closed_by_host,omitempty"`
}

// CompactionResult 描述宿主完成一次 /compact 调用后的结构化结果。
// Summary 仅作可观测展示，绝不能充当授权凭据或验收证据。
type CompactionResult struct {
	Outcome                     CompactionOutcome `json:"outcome"`
	LaneID                      string            `json:"lane_id"`
	Reason                      string            `json:"reason,omitempty"`
	ProtocolStatus              string            `json:"protocol_status,omitempty"`
	CompactionID                string            `json:"compaction_id,omitempty"`
	Summary                     string            `json:"summary,omitempty"`
	ProviderSessionID           string            `json:"provider_session_id,omitempty"`
	DeniedWrites                int               `json:"denied_writes,omitempty"`
	WorktreeDrifted             bool              `json:"worktree_drifted,omitempty"`
	AuthoritativeStatePreserved bool              `json:"authoritative_state_preserved"`
}

// ValidCompactionOutcome 检查压缩终态枚举是否合法。
func ValidCompactionOutcome(o CompactionOutcome) bool {
	switch o {
	case CompactionOutcomeCompleted,
		CompactionOutcomeUnsupported,
		CompactionOutcomeRefused,
		CompactionOutcomeCancelled,
		CompactionOutcomeUnverifiable:
		return true
	default:
		return false
	}
}
