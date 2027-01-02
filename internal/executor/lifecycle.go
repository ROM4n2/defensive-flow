package executor

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// LifecycleNormalizer 将异构 ACP/CLI 执行器事件归一化为单调序号的 workflow.LifecycleEvent。
type LifecycleNormalizer struct {
	sessionID   string
	tributaryID string
	attemptID   string
	profileID   string
	onLifecycle func(workflow.LifecycleEvent)
	startedAt   time.Time

	seq      atomic.Int64
	mu       sync.Mutex
	ended    bool
	lastUsed *workflow.UsageSummary
}

// NormalizeStreamLifecycle 创建单轮次生命周期归一化器；回调为 nil 时全部操作为空实现。
func NormalizeStreamLifecycle(
	sessionID, tribID, attemptID, profileID string,
	onLifecycle func(workflow.LifecycleEvent),
) *LifecycleNormalizer {
	return &LifecycleNormalizer{
		sessionID:   strings.TrimSpace(sessionID),
		tributaryID: strings.TrimSpace(tribID),
		attemptID:   strings.TrimSpace(attemptID),
		profileID:   strings.TrimSpace(profileID),
		onLifecycle: onLifecycle,
		startedAt:   time.Now(),
	}
}

func cloneUsageSummary(u *workflow.UsageSummary) *workflow.UsageSummary {
	if !u.HasData() {
		return nil
	}
	cp := &workflow.UsageSummary{}
	if u.InputTokens != nil {
		v := *u.InputTokens
		cp.InputTokens = &v
	}
	if u.OutputTokens != nil {
		v := *u.OutputTokens
		cp.OutputTokens = &v
	}
	if u.TotalTokens != nil {
		v := *u.TotalTokens
		cp.TotalTokens = &v
	}
	if u.CostUSD != nil {
		v := *u.CostUSD
		cp.CostUSD = &v
	}
	return cp
}

func (n *LifecycleNormalizer) emit(ev workflow.LifecycleEvent) {
	if n == nil || n.onLifecycle == nil {
		return
	}
	ev.Seq = n.seq.Add(1)
	if ev.SessionID == "" {
		ev.SessionID = n.sessionID
	}
	if ev.TributaryID == "" {
		ev.TributaryID = n.tributaryID
	}
	if ev.AttemptID == "" {
		ev.AttemptID = n.attemptID
	}
	if ev.ProfileID == "" {
		ev.ProfileID = n.profileID
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	n.onLifecycle(ev)
}

// EmitStarted 发射本轮次启动事件。
func (n *LifecycleNormalizer) EmitStarted() {
	if n == nil || n.onLifecycle == nil {
		return
	}
	n.emit(workflow.LifecycleEvent{
		Kind:   workflow.LifecycleStarted,
		Phase:  workflow.PhaseRunning,
		Status: "running",
	})
}

// HandleStreamEvent 将底层 StreamEvent 映射为归一化工具事件，并仅记录宿主显式提供的用量。
func (n *LifecycleNormalizer) HandleStreamEvent(ev StreamEvent) {
	if n == nil || n.onLifecycle == nil {
		return
	}
	if ev.Usage.HasData() {
		n.mu.Lock()
		n.lastUsed = cloneUsageSummary(ev.Usage)
		n.mu.Unlock()
	}
	switch ev.Kind {
	case StreamToolCall:
		n.emit(workflow.LifecycleEvent{
			Kind:     workflow.LifecycleToolStart,
			Phase:    workflow.PhaseRunning,
			ToolName: ev.Title,
			Status:   ev.Status,
			Detail:   clipSummary(ev.Summary, 220),
		})
	case StreamToolResult, StreamCommandOutput:
		n.emit(workflow.LifecycleEvent{
			Kind:     workflow.LifecycleToolEnd,
			Phase:    workflow.PhaseRunning,
			ToolName: ev.Title,
			Status:   ev.Status,
			Detail:   clipSummary(ev.Summary, 220),
		})
	}
}

// EmitTerminal 幂等发射本轮次终态事件（exited / cancelled / failed），仅携带观测到的显式用量与耗时。
func (n *LifecycleNormalizer) EmitTerminal(ctx context.Context, err error) {
	if n == nil || n.onLifecycle == nil {
		return
	}
	n.mu.Lock()
	if n.ended {
		n.mu.Unlock()
		return
	}
	n.ended = true
	usage := cloneUsageSummary(n.lastUsed)
	n.mu.Unlock()

	elapsed := time.Since(n.startedAt).Milliseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	ev := workflow.LifecycleEvent{
		ElapsedMs: &elapsed,
		Usage:     usage,
	}
	switch {
	case err == nil:
		ev.Kind = workflow.LifecycleExited
		ev.Status = "exited"
	case (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) || errors.Is(err, context.DeadlineExceeded):
		ev.Kind = workflow.LifecycleFailed
		ev.Phase = workflow.PhaseFailed
		ev.Status = "failed"
		ev.Detail = err.Error()
	case (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) || errors.Is(err, context.Canceled):
		ev.Kind = workflow.LifecycleCancelled
		ev.Phase = workflow.PhaseCancelled
		ev.Status = "cancelled"
		ev.Detail = err.Error()
	default:
		ev.Kind = workflow.LifecycleFailed
		ev.Phase = workflow.PhaseFailed
		ev.Status = "failed"
		ev.Detail = err.Error()
	}
	n.emit(ev)
}

type rawUsagePayload struct {
	InputTokens  *int64 `json:"input_tokens"`
	OutputTokens *int64 `json:"output_tokens"`
	TotalTokens  *int64 `json:"total_tokens"`
}

func buildUsageSummary(raw *rawUsagePayload, costUSD *float64) *workflow.UsageSummary {
	if raw == nil && costUSD == nil {
		return nil
	}
	u := &workflow.UsageSummary{CostUSD: costUSD}
	if raw != nil {
		u.InputTokens = raw.InputTokens
		u.OutputTokens = raw.OutputTokens
		u.TotalTokens = raw.TotalTokens
		if u.TotalTokens == nil && u.InputTokens != nil && u.OutputTokens != nil {
			sum := *u.InputTokens + *u.OutputTokens
			u.TotalTokens = &sum
		}
	}
	if !u.HasData() {
		return nil
	}
	return u
}
