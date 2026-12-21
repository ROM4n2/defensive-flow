package app

import (
	"context"
	"slices"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// HookEventName 定义确定性的工作台生命周期事件名（对齐 Claude Code JSON Hooks 思路）。
type HookEventName string

const (
	HookRunCreated     HookEventName = "run.created"
	HookPlanConfirmed  HookEventName = "plan.confirmed"
	HookVerifyFinished HookEventName = "verify.finished"
	HookReviewFinished HookEventName = "review.finished"
	HookRunDelivered   HookEventName = "run.delivered"
)

// HookPayload 是传递给生命周期钩子的标准化 JSON 事件负载。
type HookPayload struct {
	Event     HookEventName     `json:"event"`
	RunDir    string            `json:"run_dir,omitempty"`
	Repo      string            `json:"repo,omitempty"`
	Stage     workflow.Stage    `json:"stage,omitempty"`
	Candidate string            `json:"candidate,omitempty"`
	Meta      map[string]string `json:"meta,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
}

// LifecycleHook 抽象可插拔的生命周期钩子接口（V1 支持进程内总线，未来可挂受控外部命令钩子）。
type LifecycleHook interface {
	ID() string
	Events() []HookEventName
	OnEvent(ctx context.Context, payload HookPayload) error
}

const defaultHookTimeout = 3 * time.Second

func (s *Service) emitHook(ctx context.Context, payload HookPayload) {
	if s == nil || len(s.hooks) == 0 {
		return
	}
	if payload.Timestamp.IsZero() {
		payload.Timestamp = s.now()
	}
	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), defaultHookTimeout)
	defer cancel()

	for _, h := range s.hooks {
		if h == nil {
			continue
		}
		if len(h.Events()) > 0 && !slices.Contains(h.Events(), payload.Event) {
			continue
		}
		if err := h.OnEvent(hookCtx, payload); err != nil {
			s.RecordDiagEvent(DiagLogEntry{
				Source:  "hook",
				Level:   "warn",
				Op:      string(payload.Event),
				OK:      false,
				Code:    "hook_error",
				Message: "生命周期钩子执行失败: " + h.ID(),
				Detail:  err.Error(),
				Meta:    map[string]string{"hook_id": h.ID(), "run_dir": payload.RunDir},
			})
		}
	}
}
