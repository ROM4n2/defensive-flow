package workflow

import (
	"slices"
	"time"
)

// TerminalInputOwner 标识受控交互终端当前的唯一键盘输入归属方（互斥）。
type TerminalInputOwner string

const (
	TerminalOwnerAgent TerminalInputOwner = "agent"
	TerminalOwnerHuman TerminalInputOwner = "human"
)

// InteractiveTerminalPhase 描述受控交互终端的生命周期阶段。
type InteractiveTerminalPhase string

const (
	InteractivePhaseRunningAgent  InteractiveTerminalPhase = "running_agent"
	InteractivePhaseAwaitingHuman InteractiveTerminalPhase = "awaiting_human"
	InteractivePhaseHumanActive   InteractiveTerminalPhase = "human_active"
	InteractivePhaseResumedAgent  InteractiveTerminalPhase = "resumed_agent"
	InteractivePhaseExited        InteractiveTerminalPhase = "exited"
	InteractivePhaseCancelled     InteractiveTerminalPhase = "cancelled"
	InteractivePhaseTimedOut      InteractiveTerminalPhase = "timed_out"
	InteractivePhaseFailed        InteractiveTerminalPhase = "failed"
)

// InteractiveTerminalSnapshot 是受控交互终端的只读状态投影（不含任何人工键盘输入原文）。
type InteractiveTerminalSnapshot struct {
	ID                string                   `json:"id"`
	SessionID         string                   `json:"session_id,omitempty"`
	TributaryID       string                   `json:"tributary_id,omitempty"`
	TaskTitle         string                   `json:"task_title,omitempty"`
	WorktreeDir       string                   `json:"worktree_dir"`
	Command           []string                 `json:"command,omitempty"`
	PID               int                      `json:"pid,omitempty"`
	Phase             InteractiveTerminalPhase `json:"phase"`
	Owner             TerminalInputOwner       `json:"owner"`
	WaitReason        string                   `json:"wait_reason,omitempty"`
	HumanWaitDeadline time.Time                `json:"human_wait_deadline,omitzero"`
	ExitCode          int                      `json:"exit_code"`
	Exited            bool                     `json:"exited"`
	Succeeded         bool                     `json:"succeeded"`
	Error             string                   `json:"error,omitempty"`
	UpdatedAt         time.Time                `json:"updated_at"`
}

// IsInteractiveTerminalFinal 判断阶段是否已进入不可逆终态。
func IsInteractiveTerminalFinal(phase InteractiveTerminalPhase) bool {
	switch phase {
	case InteractivePhaseExited, InteractivePhaseCancelled, InteractivePhaseTimedOut, InteractivePhaseFailed:
		return true
	default:
		return false
	}
}

// CloneInteractiveTerminalSnapshot 返回快照的深拷贝，避免并发读写共享 Command 切片。
func CloneInteractiveTerminalSnapshot(in InteractiveTerminalSnapshot) InteractiveTerminalSnapshot {
	out := in
	out.Command = slices.Clone(in.Command)
	return out
}
