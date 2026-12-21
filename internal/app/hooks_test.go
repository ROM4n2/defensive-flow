package app

import (
	"context"
	"errors"
	"testing"
)

type stubHook struct {
	id     string
	events []HookEventName
	err    error
	seen   []HookEventName
}

func (h *stubHook) ID() string              { return h.id }
func (h *stubHook) Events() []HookEventName { return h.events }
func (h *stubHook) OnEvent(_ context.Context, p HookPayload) error {
	h.seen = append(h.seen, p.Event)
	return h.err
}

func TestLifecycleHookBusFiltersAndLogsErrorsWithoutBreakingFlow(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", base)

	okHook := &stubHook{id: "ok-hook", events: []HookEventName{HookTributaryCompleted}}
	badHook := &stubHook{id: "bad-hook", events: []HookEventName{HookTributaryCompleted}, err: errors.New("boom")}
	svc := NewServiceWithDeps(Dependencies{Hooks: []LifecycleHook{okHook, badHook}})

	svc.emitHook(context.Background(), HookPayload{Event: HookSessionCreated, SessionID: "s1"})
	if len(okHook.seen) != 0 {
		t.Fatalf("hook should not receive unsubscribed event: %+v", okHook.seen)
	}

	svc.emitHook(context.Background(), HookPayload{Event: HookTributaryCompleted, SessionID: "s1", TributaryID: "t1"})
	if len(okHook.seen) != 1 || okHook.seen[0] != HookTributaryCompleted {
		t.Fatalf("expected ok-hook to receive tributary.completed, got %+v", okHook.seen)
	}

	logView, err := svc.ReadDiagLog(DiagLogReadRequest{Limit: 10})
	if err != nil {
		t.Fatalf("ReadDiagLog failed: %v", err)
	}
	if len(logView.Entries) == 0 || logView.Entries[0].Code != "hook_error" {
		t.Fatalf("expected hook_error recorded in diag log, got %+v", logView.Entries)
	}
}
