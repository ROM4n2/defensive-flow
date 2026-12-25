package app

// ProtocolVersion 标识 CLI --json 与桌面桥接共享的统一响应协议版本。
const ProtocolVersion = 1

// SuggestedAction 是封闭集合的错误恢复建议，调用方无需解析中文错误文案。
type SuggestedAction string

const (
	ActionNone        SuggestedAction = "none"
	ActionRefresh     SuggestedAction = "refresh"
	ActionRunPlan     SuggestedAction = "run_plan"
	ActionConfirmPlan SuggestedAction = "confirm_plan"
	ActionConfirmTask SuggestedAction = "confirm_task"
	ActionExecuteStep SuggestedAction = "execute_step"
	ActionReviewGate  SuggestedAction = "review_gate"
	ActionInspectDiff SuggestedAction = "inspect_diff"
	ActionInspectLogs SuggestedAction = "inspect_logs"
	ActionUnlockStale SuggestedAction = "unlock_stale"
	ActionFixInput    SuggestedAction = "fix_input"
)

// Envelope 是 CLI --json 与桌面端共享的统一响应封套；失败路径可同时携带最新快照与结构化错误。
type Envelope[T any] struct {
	ProtocolVersion int       `json:"protocol_version"`
	OK              bool      `json:"ok"`
	Command         string    `json:"command"`
	Data            *T        `json:"data,omitempty"`
	Error           *AppError `json:"error,omitempty"`
}

// NewSuccessEnvelope 构造成功封套并固定协议版本。
func NewSuccessEnvelope[T any](command string, data T) Envelope[T] {
	return Envelope[T]{
		ProtocolVersion: ProtocolVersion,
		OK:              true,
		Command:         command,
		Data:            &data,
	}
}

// NewErrorEnvelope 构造失败封套；data 可为 nil，非 nil 时与 error 同时返回（如 step 失败保留最新 RunView）。
func NewErrorEnvelope[T any](command string, data *T, err *AppError) Envelope[T] {
	return Envelope[T]{
		ProtocolVersion: ProtocolVersion,
		OK:              false,
		Command:         command,
		Data:            data,
		Error:           NormalizeAppError(err),
	}
}

// NormalizeAppError 返回补齐 suggested_action 的副本；入参为 nil 时返回 nil，且绝不修改调用方对象。
func NormalizeAppError(err *AppError) *AppError {
	if err == nil {
		return nil
	}
	copied := *err
	if copied.SuggestedAction == "" {
		copied.SuggestedAction = DefaultSuggestedAction(copied.Code)
	}
	return &copied
}

// DefaultSuggestedAction 是错误码到默认动作建议的单一映射表，调用点可按上下文覆盖。
func DefaultSuggestedAction(code string) SuggestedAction {
	switch code {
	case "input":
		return ActionFixInput
	case "git", "drift", "run_locked", "lock_active", "stale_candidate", "stale_gate":
		return ActionRefresh
	case "executor", "protocol", "timeout", "idle_timeout", "ceiling_timeout", "process", "build_error", "incomplete", "evidence", "scope_violation", "incompatible_schema", "corrupt_record",
		"unsupported_strict_guard", "guard_init_failed", "permission_denied", "capability_revoked", "guard_paused":
		return ActionInspectLogs
	case "attempt_limit":
		return ActionReviewGate
	case "user_returned", "cancelled":
		return ActionNone
	default:
		return ActionNone
	}
}
