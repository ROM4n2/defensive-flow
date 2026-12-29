package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// 通过真实 stdio JSON-RPC 逐帧返回结果，可构造缺失 stopReason 的响应。
func runFakeACPStopReasonAgent() int {
	scanner := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				SessionID string `json:"sessionId"`
				Prompt    []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			return 2
		}
		var result any
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{}}
		case "session/new":
			result = map[string]any{"sessionId": "stop-fixture"}
		case "session/prompt":
			if len(request.Params.Prompt) != 1 {
				return 3
			}
			reason := request.Params.Prompt[0].Text
			// 即使已有看似完整的输出，也必须以本次响应的停止原因为准。
			if err := out.Encode(map[string]any{
				"jsonrpc": "2.0", "method": "session/update",
				"params": map[string]any{"sessionId": request.Params.SessionID,
					"update": map[string]any{"sessionUpdate": "agent_message_chunk",
						"content": map[string]any{"type": "text", "text": "apparently complete: " + reason}}},
			}); err != nil {
				return 4
			}
			if reason == "rpc_error" {
				if err := out.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID,
					"error": map[string]any{"code": -32603, "message": "fixture failure"}}); err != nil {
					return 8
				}
				continue
			}
			if reason == "missing" {
				result = map[string]any{}
			} else if reason == "empty" {
				result = map[string]any{"stopReason": ""}
			} else {
				result = map[string]any{"stopReason": reason}
			}
		case "session/cancel":
			continue
		default:
			return 5
		}
		if err := out.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}); err != nil {
			return 6
		}
	}
	if scanner.Err() != nil {
		return 7
	}
	return 0
}

func TestACPStopReasonControlsOutcome(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-stop-reason")
	profile := AgentProfile{ID: "fake-acp", Protocol: ProtocolACP, Driver: "acp", Command: exe}
	dir := t.TempDir()
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	t.Cleanup(func() { pool.CloseAll(context.Background()) })
	driver := NewACPDriver(proc.NewOSStarter())
	ctx := t.Context()

	for _, tc := range []struct {
		reason    string
		terminal  workflow.LifecycleEventKind
		wantError string
	}{
		{"end_turn", workflow.LifecycleExited, ""},
		{"max_tokens", workflow.LifecycleFailed, "max_tokens"},
		{"max_turn_requests", workflow.LifecycleFailed, "max_turn_requests"},
		{"refusal", workflow.LifecycleFailed, "refusal"},
		{"cancelled", workflow.LifecycleCancelled, "cancelled"},
		{"future_reason", workflow.LifecycleFailed, "stop reason"},
		{"empty", workflow.LifecycleFailed, "stop reason"},
		{"missing", workflow.LifecycleFailed, "stop reason"},
		{"rpc_error", workflow.LifecycleFailed, "fixture failure"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			assertOutcome := func(result InvokeResult, err error) {
				t.Helper()
				if result.Text != "apparently complete: "+tc.reason {
					t.Errorf("partial output not preserved: %q", result.Text)
				}
				if tc.wantError == "" {
					if err != nil {
						t.Errorf("normal stop failed: %v", err)
					}
				} else if err == nil || (tc.reason != "rpc_error" && !strings.Contains(err.Error(), tc.wantError)) {
					t.Errorf("stop reason %q: expected error containing %q, got %v", tc.reason, tc.wantError, err)
				}
				if tc.reason == "cancelled" && !errors.Is(err, context.Canceled) {
					t.Errorf("protocol cancellation lost: %v", err)
				}
			}
			t.Run("one-shot", func(t *testing.T) {
				result, err := driver.Invoke(ctx, InvokeRequest{
					Role: workflow.RolePlanner, Profile: profile, WorkDir: dir, Prompt: tc.reason,
				})
				assertOutcome(result, err)
			})
			t.Run("persistent", func(t *testing.T) {
				var mu sync.Mutex
				var terminals []workflow.LifecycleEventKind
				result, err := pool.Prompt(ctx, SessionTurnRequest{
					SessionKey: "stop-fixture", Role: workflow.RolePlanner, Profile: profile,
					WorkDir: dir, Prompt: tc.reason, OnLifecycle: func(ev workflow.LifecycleEvent) {
						switch ev.Kind {
						case workflow.LifecycleExited, workflow.LifecycleFailed, workflow.LifecycleCancelled:
							mu.Lock()
							terminals = append(terminals, ev.Kind)
							mu.Unlock()
						}
					},
				})
				assertOutcome(result, err)
				mu.Lock()
				defer mu.Unlock()
				if len(terminals) != 1 || terminals[0] != tc.terminal {
					t.Errorf("terminal events: got %v, want [%s]", terminals, tc.terminal)
				}
				status := pool.Status("stop-fixture")
				switch tc.reason {
				case "future_reason", "empty", "missing", "rpc_error":
					if status.State != SessionClosed {
						t.Errorf("invalid terminal must evict session, got %+v", status)
					}
				default:
					if status.State != SessionIdle || status.Turns != 1 {
						t.Errorf("known terminal must preserve session and count only successful turns: %+v", status)
					}
				}
			})
		})
	}
	// 已完成的异常回合不应把部分输出或终态混入后续成功回合。
	result, err := pool.Prompt(ctx, SessionTurnRequest{
		SessionKey: "stop-fixture", Role: workflow.RolePlanner, Profile: profile,
		WorkDir: dir, Prompt: "end_turn",
	})
	if err != nil || result.Text != "apparently complete: end_turn" {
		t.Fatalf("next turn: result=%+v err=%v", result, err)
	}
}
