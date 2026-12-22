package executor

import (
	"bytes"
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type noopProc struct{}

func (noopProc) Stdin() io.WriteCloser          { return nil }
func (noopProc) Stdout() io.ReadCloser          { return nil }
func (noopProc) Stderr() io.ReadCloser          { return nil }
func (noopProc) TouchActivity()                 {}
func (noopProc) Wait() (proc.Result, error)     { return proc.Result{}, nil }
func (noopProc) Terminate(time.Duration) error  { return nil }

func TestCodexStreamWriterJSONLAndPlainFallback(t *testing.T) {
	var events []StreamEvent
	var diag bytes.Buffer
	req := InvokeRequest{
		Role:          workflow.RoleBuilder,
		Profile:       AgentProfile{ID: "codex-cli"},
		DiagnosticLog: &diag,
		OnEvent: func(ev StreamEvent) {
			events = append(events, ev)
		},
	}
	sw := newCodexStreamWriter(req)
	lines := strings.Join([]string{
		`{"type":"thread.started"}`,
		`{"type":"item.completed","item":{"id":"1","type":"reasoning","text":"checking files"}}`,
		`{"type":"item.started","item":{"id":"2","type":"command_execution","command":"go test ./..."}}`,
		`{"type":"item.completed","item":{"id":"2","type":"command_execution","command":"go test ./...","aggregated_output":"PASS","exit_code":0}}`,
		`{"type":"item.completed","item":{"id":"3","type":"file_change","changes":[{"path":"p.go","kind":"update"}],"status":"completed"}}`,
		`{"type":"item.completed","item":{"id":"4","type":"agent_message","text":"done updating p.go"}}`,
		`{"type":"turn.completed"}`,
	}, "\n")
	if _, err := sw.Write([]byte(lines)); err != nil {
		t.Fatal(err)
	}
	sw.Flush()
	if got := sw.Text(); got != "done updating p.go" {
		t.Fatalf("unexpected extracted text: %q", got)
	}
	var kinds []StreamEventKind
	for _, ev := range events {
		kinds = append(kinds, ev.Kind)
	}
	for _, want := range []StreamEventKind{StreamLifecycle, StreamThinking, StreamToolCall, StreamCommandOutput, StreamFileChange, StreamTextDelta} {
		if !slices.Contains(kinds, want) {
			t.Fatalf("missing event kind %q in %v", want, kinds)
		}
	}
	if !strings.Contains(diag.String(), "command_execution") {
		t.Fatal("expected raw bytes written to DiagnosticLog")
	}

	// Plain-text fallback must preserve full output for legacy shims.
	var plainEvents []StreamEvent
	pw := newCodexStreamWriter(InvokeRequest{
		Role:    workflow.RolePlanner,
		Profile: AgentProfile{ID: "codex-cli"},
		OnEvent: func(ev StreamEvent) { plainEvents = append(plainEvents, ev) },
	})
	_, _ = pw.Write([]byte("# Plan\nUpdate p.go\n"))
	pw.Flush()
	if !strings.Contains(pw.Text(), "# Plan") || len(plainEvents) != 2 {
		t.Fatalf("unexpected plain fallback text=%q events=%d", pw.Text(), len(plainEvents))
	}
}

func TestClaudeStreamWriterNDJSON(t *testing.T) {
	var events []StreamEvent
	req := InvokeRequest{
		Role:    workflow.RolePlanner,
		Profile: AgentProfile{ID: "claude-cli"},
		OnEvent: func(ev StreamEvent) { events = append(events, ev) },
	}
	sw := newClaudeStreamWriter(req)
	payload := strings.Join([]string{
		`{"type":"system","subtype":"init"}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","text":"analyze"},{"type":"tool_use","name":"Read","input":{"path":"p.go"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"ok","is_error":false}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"draft plan"}]}}`,
		`{"type":"result","result":"final plan text","is_error":false}`,
	}, "\n") + "\n"
	_, _ = sw.Write([]byte(payload))
	sw.Flush()
	if sw.Text() != "final plan text" {
		t.Fatalf("expected final result text, got %q", sw.Text())
	}
	if len(events) < 5 {
		t.Fatalf("expected >=5 structured events, got %+v", events)
	}
}

func TestACPEventEmitterForwarding(t *testing.T) {
	var events []StreamEvent
	req := InvokeRequest{
		Role:    workflow.RolePlanner,
		Profile: AgentProfile{ID: "opencode-acp"},
		OnEvent: func(ev StreamEvent) { events = append(events, ev) },
	}
	c := &acpClient{
		req:       req,
		proc:      noopProc{},
		writeDiag: func([]byte) {},
		emitter:   newEventEmitter(req),
	}
	_ = c.SessionUpdate(context.Background(), acp.SessionNotification{
		Update: acp.SessionUpdate{
			AgentThoughtChunk: &acp.SessionUpdateAgentThoughtChunk{
				Content: acp.ContentBlock{Text: &acp.ContentBlockText{Text: "hmm"}},
			},
		},
	})
	_ = c.SessionUpdate(context.Background(), acp.SessionNotification{
		Update: acp.SessionUpdate{
			AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
				Content: acp.ContentBlock{Text: &acp.ContentBlockText{Text: "plan ok"}},
			},
		},
	})
	c.flushPending()
	if len(events) != 2 || events[0].Kind != StreamThinking || events[1].Kind != StreamTextDelta {
		t.Fatalf("unexpected ACP stream events: %+v", events)
	}
}
