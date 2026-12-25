package executor

import (
	"context"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func assertMonotonicLifecycleSeq(t *testing.T, events []workflow.LifecycleEvent) {
	t.Helper()
	if len(events) == 0 {
		t.Fatal("expected non-empty lifecycle events")
	}
	for i, ev := range events {
		if i == 0 && ev.Seq < 1 {
			t.Fatalf("first event seq must be >= 1, got %+v", ev)
		}
		if i > 0 && ev.Seq <= events[i-1].Seq {
			t.Fatalf("lifecycle seq not strictly monotonic at %d: prev=%d curr=%d", i, events[i-1].Seq, ev.Seq)
		}
	}
}

func TestLifecycleNormalizationACP(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-persistent")
	workDir := t.TempDir()
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	t.Cleanup(func() { pool.CloseAll(context.Background()) })

	prof := AgentProfile{
		ID:       "fake-acp",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  exe,
		Roles:    []workflow.Role{workflow.RoleBuilder},
	}

	var mu sync.Mutex
	var events []workflow.LifecycleEvent
	_, err = pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey:  "sess-lc-acp",
		TributaryID: "trib-lc-1",
		AttemptID:   "att-lc-1",
		Role:        workflow.RoleBuilder,
		Profile:     prof,
		WorkDir:     workDir,
		Permission:  PermWorktreeWrite,
		Prompt:      "turn1",
		OnLifecycle: func(ev workflow.LifecycleEvent) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("acp prompt failed: %v", err)
	}
	assertMonotonicLifecycleSeq(t, events)
	if events[0].Kind != workflow.LifecycleStarted || events[len(events)-1].Kind != workflow.LifecycleExited {
		t.Fatalf("expected started -> exited, got %+v", events)
	}
	last := events[len(events)-1]
	if last.AttemptID != "att-lc-1" || last.TributaryID != "trib-lc-1" || last.ElapsedMs == nil || *last.ElapsedMs < 0 {
		t.Fatalf("unexpected terminal lifecycle metadata: %+v", last)
	}
	if last.Usage != nil {
		t.Fatalf("ACP without usage payload must emit Usage==nil, got %+v", last.Usage)
	}

	// Cancel turn must emit LifecycleCancelled cleanly.
	events = nil
	errCh := make(chan error, 1)
	go func() {
		_, perr := pool.Prompt(t.Context(), SessionTurnRequest{
			SessionKey:  "sess-lc-acp",
			TributaryID: "trib-lc-1",
			AttemptID:   "att-lc-2",
			Role:        workflow.RoleBuilder,
			Profile:     prof,
			WorkDir:     workDir,
			Permission:  PermWorktreeWrite,
			Prompt:      "WAIT_CANCEL",
			OnLifecycle: func(ev workflow.LifecycleEvent) {
				mu.Lock()
				events = append(events, ev)
				mu.Unlock()
			},
		})
		errCh <- perr
	}()
	time.Sleep(150 * time.Millisecond)
	if !pool.Cancel("sess-lc-acp") {
		t.Fatal("expected Cancel to return true")
	}
	select {
	case <-errCh:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled turn did not return in time")
	}
	mu.Lock()
	cancelEvents := slices.Clone(events)
	mu.Unlock()
	assertMonotonicLifecycleSeq(t, cancelEvents)
	if cancelEvents[0].Kind != workflow.LifecycleStarted || cancelEvents[len(cancelEvents)-1].Kind != workflow.LifecycleCancelled {
		t.Fatalf("expected started -> cancelled, got %+v", cancelEvents)
	}
}

func TestLifecycleNormalizationCodexClaudeAndBareCLI(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	workDir := t.TempDir()

	t.Run("codex-with-tool-and-explicit-usage", func(t *testing.T) {
		r := &probeCountingRunner{
			stdoutByMode: func(args []string) string {
				switch {
				case slices.Equal(args, []string{"--version"}):
					return "codex-cli 0.42.0\n"
				case slices.Equal(args, []string{"login", "status"}):
					return "Logged in\n"
				default:
					return `{"type":"thread.started","thread_id":"thr-lc"}` + "\n" +
						`{"type":"item.started","item":{"id":"1","type":"command_execution","command":"go test ./..."}}` + "\n" +
						`{"type":"item.completed","item":{"id":"1","type":"command_execution","command":"go test ./...","exit_code":0}}` + "\n" +
						`{"type":"item.completed","item":{"id":"2","type":"agent_message","text":"ok"}}` + "\n" +
						`{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":25}}` + "\n"
				}
			},
		}
		pool := NewSessionPool(r, proc.NewOSStarter())
		var events []workflow.LifecycleEvent
		_, err := pool.Prompt(t.Context(), SessionTurnRequest{
			SessionKey: "sess-lc-codex",
			AttemptID:  "att-codex-1",
			Role:       workflow.RoleBuilder,
			Profile:    AgentProfile{ID: "codex-cli", Protocol: ProtocolCLI, Driver: "codex", Command: exe},
			WorkDir:    workDir,
			Prompt:     "go",
			OnLifecycle: func(ev workflow.LifecycleEvent) {
				events = append(events, ev)
			},
		})
		if err != nil {
			t.Fatalf("codex prompt failed: %v", err)
		}
		assertMonotonicLifecycleSeq(t, events)
		var kinds []workflow.LifecycleEventKind
		for _, ev := range events {
			kinds = append(kinds, ev.Kind)
		}
		want := []workflow.LifecycleEventKind{
			workflow.LifecycleStarted,
			workflow.LifecycleToolStart,
			workflow.LifecycleToolEnd,
			workflow.LifecycleExited,
		}
		if !slices.Equal(kinds, want) {
			t.Fatalf("codex lifecycle kinds = %v, want %v", kinds, want)
		}
		last := events[len(events)-1]
		if last.Usage == nil || last.Usage.InputTokens == nil || *last.Usage.InputTokens != 10 ||
			last.Usage.OutputTokens == nil || *last.Usage.OutputTokens != 25 ||
			last.Usage.TotalTokens == nil || *last.Usage.TotalTokens != 35 {
			t.Fatalf("unexpected codex usage: %+v", last.Usage)
		}
	})

	t.Run("claude-with-tool-and-explicit-usage", func(t *testing.T) {
		r := &probeCountingRunner{
			stdoutByMode: func(args []string) string {
				switch {
				case slices.Equal(args, []string{"--version"}):
					return "2.1.348 (Claude Code)\n"
				case slices.Equal(args, []string{"auth", "status"}):
					return `{"loggedIn":true}`
				default:
					return `{"type":"system","subtype":"init","session_id":"cl-lc"}` + "\n" +
						`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"path":"a.go"}}]}}` + "\n" +
						`{"type":"user","message":{"content":[{"type":"tool_result","content":"ok","is_error":false}]}}` + "\n" +
						`{"type":"result","result":"done","is_error":false,"total_cost_usd":0.05,"usage":{"input_tokens":12,"output_tokens":34}}` + "\n"
				}
			},
		}
		pool := NewSessionPool(r, proc.NewOSStarter())
		var events []workflow.LifecycleEvent
		_, err := pool.Prompt(t.Context(), SessionTurnRequest{
			SessionKey: "sess-lc-claude",
			AttemptID:  "att-claude-1",
			Role:       workflow.RoleBuilder,
			Profile:    AgentProfile{ID: "claude-cli", Protocol: ProtocolCLI, Driver: "claude", Command: exe},
			WorkDir:    workDir,
			Prompt:     "go",
			OnLifecycle: func(ev workflow.LifecycleEvent) {
				events = append(events, ev)
			},
		})
		if err != nil {
			t.Fatalf("claude prompt failed: %v", err)
		}
		assertMonotonicLifecycleSeq(t, events)
		var kinds []workflow.LifecycleEventKind
		for _, ev := range events {
			kinds = append(kinds, ev.Kind)
		}
		want := []workflow.LifecycleEventKind{
			workflow.LifecycleStarted,
			workflow.LifecycleToolStart,
			workflow.LifecycleToolEnd,
			workflow.LifecycleExited,
		}
		if !slices.Equal(kinds, want) {
			t.Fatalf("claude lifecycle kinds = %v, want %v", kinds, want)
		}
		last := events[len(events)-1]
		if last.Usage == nil || last.Usage.CostUSD == nil || *last.Usage.CostUSD != 0.05 ||
			last.Usage.InputTokens == nil || *last.Usage.InputTokens != 12 {
			t.Fatalf("unexpected claude usage: %+v", last.Usage)
		}
	})

	t.Run("bare-cli-template-no-guessed-usage", func(t *testing.T) {
		r := &probeCountingRunner{
			stdoutByMode: func(_ []string) string {
				return "completed: used 99999 tokens and cost $4.20\n"
			},
		}
		pool := NewSessionPool(r, proc.NewOSStarter())
		var events []workflow.LifecycleEvent
		_, err := pool.Prompt(t.Context(), SessionTurnRequest{
			SessionKey: "sess-lc-bare",
			AttemptID:  "att-bare-1",
			Role:       workflow.RoleBuilder,
			Profile:    AgentProfile{ID: "bare-cli", Protocol: ProtocolCLI, Driver: "cli-template", Command: exe},
			WorkDir:    workDir,
			Prompt:     "go",
			OnLifecycle: func(ev workflow.LifecycleEvent) {
				events = append(events, ev)
			},
		})
		if err != nil {
			t.Fatalf("bare cli prompt failed: %v", err)
		}
		assertMonotonicLifecycleSeq(t, events)
		if len(events) != 2 || events[0].Kind != workflow.LifecycleStarted || events[1].Kind != workflow.LifecycleExited {
			t.Fatalf("expected [started exited] for bare CLI, got %+v", events)
		}
		if events[1].Usage != nil {
			t.Fatalf("bare CLI must never guess usage from text, got %+v", events[1].Usage)
		}
	})

	t.Run("failed-turn-emits-failed-idempotently", func(t *testing.T) {
		var events []workflow.LifecycleEvent
		norm := NormalizeStreamLifecycle("sess-1", "trib-1", "att-1", "codex-cli", func(ev workflow.LifecycleEvent) {
			events = append(events, ev)
		})
		norm.EmitStarted()
		norm.EmitTerminal(context.Background(), os.ErrPermission)
		norm.EmitTerminal(context.Background(), os.ErrClosed)
		if len(events) != 2 || events[0].Kind != workflow.LifecycleStarted || events[1].Kind != workflow.LifecycleFailed {
			t.Fatalf("expected idempotent [started failed], got %+v", events)
		}
		if events[1].Detail == "" {
			t.Fatalf("failed lifecycle event must retain error detail: %+v", events[1])
		}
	})
}
