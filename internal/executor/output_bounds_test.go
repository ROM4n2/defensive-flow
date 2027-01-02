package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestTruncateUTF8AndHeadTail(t *testing.T) {
	cn := strings.Repeat("你好世界🚀", 30)

	for _, limit := range []int{0, 1, 2, 3, 5, 11, 60, 120} {
		got := truncateUTF8Bytes(cn, limit)
		if !utf8.ValidString(got) {
			t.Fatalf("truncateUTF8Bytes(%d) produced invalid UTF-8: %q", limit, got)
		}
		if len(got) > limit {
			t.Fatalf("truncateUTF8Bytes(%d) exceeded limit: got %d", limit, len(got))
		}
	}

	ht := truncateHeadTailUTF8(cn, 120)
	if !utf8.ValidString(ht) {
		t.Fatalf("truncateHeadTailUTF8 produced invalid UTF-8: %q", ht)
	}
	if len(ht) > 120 {
		t.Fatalf("truncateHeadTailUTF8 exceeded maxBytes: got %d", len(ht))
	}
	if !strings.Contains(ht, "\n...[omitted ") || !strings.Contains(ht, " bytes]...\n") {
		t.Fatalf("missing omitted marker in %q", ht)
	}
	if !strings.HasPrefix(ht, "你好") || !strings.HasSuffix(ht, "🚀") {
		t.Fatalf("expected head and tail preserved, got %q", ht)
	}
	var omitted int
	idx := strings.Index(ht, "\n...[omitted ")
	if _, err := fmt.Sscanf(ht[idx:], "\n...[omitted %d bytes]...\n", &omitted); err != nil {
		t.Fatalf("parse omitted marker: %v (%q)", err, ht)
	}
	marker := fmt.Sprintf("\n...[omitted %d bytes]...\n", omitted)
	head, tail, _ := strings.Cut(ht, marker)
	if len(head)+omitted+len(tail) != len(cn) {
		t.Fatalf("byte accounting mismatch: head=%d omitted=%d tail=%d total=%d", len(head), omitted, len(tail), len(cn))
	}

	if got := clipSummary("你好世界abc", 5); !utf8.ValidString(got) || got != "你…" {
		t.Fatalf("unexpected clipSummary result: %q", got)
	}
	detail := formatToolDetail(nil, []byte(strings.Repeat("日志输出中文", 500)), nil, "a.go")
	if !utf8.ValidString(detail) || len(detail) > maxToolDetailBytes || !strings.Contains(detail, "\n...[omitted ") {
		t.Fatalf("unexpected formatToolDetail result len=%d valid=%v", len(detail), utf8.ValidString(detail))
	}
}

func TestBoundedTextBuffer(t *testing.T) {
	var buf boundedTextBuffer
	buf.maxBytes = 120

	buf.WriteString("short")
	if got := buf.String(); got != "short" {
		t.Fatalf("expected short unchanged, got %q", got)
	}
	buf.Reset()

	payload := "HEAD:" + strings.Repeat("中", 80) + ":TAIL"
	buf.WriteString(payload[:40])
	buf.WriteString(payload[40:])
	got := buf.String()
	if !utf8.ValidString(got) {
		t.Fatalf("boundedTextBuffer produced invalid UTF-8: %q", got)
	}
	if len(got) > 120 {
		t.Fatalf("boundedTextBuffer exceeded maxBytes: %d", len(got))
	}
	if !strings.HasPrefix(got, "HEAD:") || !strings.HasSuffix(got, ":TAIL") || !strings.Contains(got, "\n...[omitted ") {
		t.Fatalf("unexpected boundedTextBuffer output: %q", got)
	}

	buf.Reset()
	buf.WriteString("after-reset")
	if got := buf.String(); got != "after-reset" {
		t.Fatalf("expected reset buffer clean, got %q", got)
	}
}

func TestLineStreamWriterBoundsAndDiagRedaction(t *testing.T) {
	var diag bytes.Buffer
	secret := "super-secret-value-9876"
	sw := &lineStreamWriter{
		diag:       &diag,
		redactor:   proc.NewSecretRedactor(secret),
		maxPending: 64,
		raw:        boundedTextBuffer{maxBytes: 128},
		extracted:  boundedTextBuffer{maxBytes: 128},
		parseLine:  func(string) (bool, string) { return false, "" },
	}
	// Secret split across two Write calls must still be redacted in diag.
	_, _ = sw.Write([]byte("prefix super-secret-"))
	_, _ = sw.Write([]byte("value-9876 and sk-abcdefghijklmnop\n"))
	if strings.Contains(diag.String(), secret) || strings.Contains(diag.String(), "sk-abcdefghijklmnop") {
		t.Fatalf("secret leaked in diag: %q", diag.String())
	}
	if strings.Count(diag.String(), proc.RedactedPlaceholder) < 2 {
		t.Fatalf("expected redacted placeholders in diag: %q", diag.String())
	}

	// Single oversized line without newline must stay bounded and UTF-8 safe.
	sw.Write([]byte(strings.Repeat("汉", 80)))
	sw.Flush()
	out := sw.Text()
	if !utf8.ValidString(out) || !strings.Contains(out, "\n...[omitted ") {
		t.Fatalf("expected bounded UTF-8 output with marker, got valid=%v %q", utf8.ValidString(out), out)
	}
}

func TestJSONLFalseGreenExitZero(t *testing.T) {
	workDir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	secret := "sk-1234567890abcdef"

	claudeCases := []struct {
		name     string
		stream   string
		wantText string
	}{
		{
			name:     "result_is_error_with_secret",
			stream:   `{"type":"result","is_error":true,"result":"boom ` + secret + `"}` + "\n",
			wantText: proc.RedactedPlaceholder,
		},
		{
			name:     "result_is_error_empty_message",
			stream:   `{"type":"result","is_error":true,"result":""}` + "\n",
			wantText: "result is_error=true",
		},
		{
			name:     "error_string_message",
			stream:   `{"type":"error","message":"claude string error"}` + "\n",
			wantText: "claude string error",
		},
		{
			name:     "error_nested_object",
			stream:   `{"type":"error","error":{"message":"claude nested error"}}` + "\n",
			wantText: "claude nested error",
		},
	}
	for _, tc := range claudeCases {
		t.Run("claude_"+tc.name, func(t *testing.T) {
			r := &probeCountingRunner{
				stdoutByMode: func(args []string) string {
					switch {
					case slices.Equal(args, []string{"--version"}):
						return "2.1.348 (Claude Code)\n"
					case slices.Equal(args, []string{"auth", "status"}):
						return `{"loggedIn":true}`
					default:
						return tc.stream
					}
				},
			}
			drv := NewClaude(r)
			prof := AgentProfile{ID: "claude-cli", Protocol: ProtocolCLI, Driver: "claude", Command: exe}
			_, invErr := drv.Invoke(t.Context(), InvokeRequest{
				Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, PersistSession: true, Prompt: "hi",
			})
			if !errors.Is(invErr, ErrStreamReportedFailure) {
				t.Fatalf("expected ErrStreamReportedFailure, got %v", invErr)
			}
			if strings.Contains(invErr.Error(), secret) || !strings.Contains(invErr.Error(), tc.wantText) {
				t.Fatalf("unexpected error text: %v", invErr)
			}
		})
	}

	codexCases := []struct {
		name     string
		stream   string
		wantText string
	}{
		{
			name:     "turn_failed_with_secret",
			stream:   `{"type":"turn.failed","error":{"message":"quota ` + secret + `"}}` + "\n",
			wantText: proc.RedactedPlaceholder,
		},
		{
			name:     "error_event",
			stream:   `{"type":"error","message":"codex stream crash"}` + "\n",
			wantText: "codex stream crash",
		},
	}
	for _, tc := range codexCases {
		t.Run("codex_"+tc.name, func(t *testing.T) {
			r := &probeCountingRunner{
				stdoutByMode: func(args []string) string {
					switch {
					case slices.Equal(args, []string{"--version"}):
						return "codex-cli 0.42.0\n"
					case slices.Equal(args, []string{"login", "status"}):
						return "Logged in\n"
					default:
						return tc.stream
					}
				},
			}
			drv := NewCodex(r)
			prof := AgentProfile{ID: "codex-cli", Protocol: ProtocolCLI, Driver: "codex", Command: exe}
			_, invErr := drv.Invoke(t.Context(), InvokeRequest{
				Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, PersistSession: true, Prompt: "hi",
			})
			if !errors.Is(invErr, ErrStreamReportedFailure) {
				t.Fatalf("expected ErrStreamReportedFailure, got %v", invErr)
			}
			if strings.Contains(invErr.Error(), secret) || !strings.Contains(invErr.Error(), tc.wantText) {
				t.Fatalf("unexpected error text: %v", invErr)
			}
		})
	}
}

func TestReadBoundedTextFileAndACPCallback(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.txt")
	if err := os.WriteFile(small, []byte("a\nb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	i64 := func(v int64) *int64 { return &v }
	for _, tc := range []struct {
		name  string
		line  *int64
		limit *int64
		want  string
	}{
		{"all", nil, nil, "a\nb\n"},
		{"first_two", i64(1), i64(2), "a\nb"},
		{"past_trailing", i64(1), i64(5), "a\nb\n"},
		{"line_two", i64(2), i64(1), "b"},
		{"limit_zero", i64(1), i64(0), ""},
		{"past_eof", i64(10), i64(2), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readBoundedTextFile(small, "small.txt", tc.line, tc.limit, 1024)
			if err != nil || got != tc.want {
				t.Fatalf("got=%q err=%v want=%q", got, err, tc.want)
			}
		})
	}

	bigPath := filepath.Join(dir, "big.txt")
	bigContent := "first line\n" + strings.Repeat("x", maxReadTextFileBytes+128) + "\nlast line\n"
	if err := os.WriteFile(bigPath, []byte(bigContent), 0o600); err != nil {
		t.Fatal(err)
	}
	client := &acpClient{
		req:  InvokeRequest{WorkDir: dir, Permission: PermReadOnly},
		proc: noopProc{},
	}
	if _, err := client.ReadTextFile(t.Context(), acp.ReadTextFileRequest{Path: bigPath}); err == nil || !strings.Contains(err.Error(), "line/limit") {
		t.Fatalf("expected actionable size-limit error, got %v", err)
	}
	resp, err := client.ReadTextFile(t.Context(), acp.ReadTextFileRequest{Path: bigPath, Line: i64(1), Limit: i64(1)})
	if err != nil || resp.Content != "first line" {
		t.Fatalf("expected ranged read on large file to succeed, got %q err=%v", resp.Content, err)
	}
	if _, err := client.ReadTextFile(t.Context(), acp.ReadTextFileRequest{Path: bigPath, Line: i64(2), Limit: i64(1)}); err == nil || !strings.Contains(err.Error(), "line/limit") {
		t.Fatalf("expected oversized selected line to fail with remediation, got %v", err)
	}
}

func TestTimeoutVsCancelClassification(t *testing.T) {
	// classifyACPError must preserve DeadlineExceeded even when shutdown Terminate causes FaultCancelled.
	err := classifyACPError("acp prompt", context.DeadlineExceeded, proc.Result{Fault: proc.FaultCancelled}, context.Canceled, "boom stderr")
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		t.Fatalf("expected DeadlineExceeded without Canceled, got %v", err)
	}
	if !strings.Contains(err.Error(), "timed out") || !strings.Contains(err.Error(), "boom stderr") {
		t.Fatalf("expected timed out and stderr tail in error, got %v", err)
	}

	// LifecycleNormalizer must emit failed (not cancelled) when DeadlineExceeded is present.
	var got []workflow.LifecycleEvent
	norm := NormalizeStreamLifecycle("s1", "", "", "p1", func(ev workflow.LifecycleEvent) {
		got = append(got, ev)
	})
	norm.EmitTerminal(t.Context(), errors.Join(context.DeadlineExceeded, context.Canceled))
	if len(got) != 1 || got[0].Kind != workflow.LifecycleFailed {
		t.Fatalf("expected LifecycleFailed on DeadlineExceeded, got %+v", got)
	}

	var cancelled []workflow.LifecycleEvent
	norm2 := NormalizeStreamLifecycle("s2", "", "", "p1", func(ev workflow.LifecycleEvent) {
		cancelled = append(cancelled, ev)
	})
	norm2.EmitTerminal(t.Context(), context.Canceled)
	if len(cancelled) != 1 || cancelled[0].Kind != workflow.LifecycleCancelled {
		t.Fatalf("expected LifecycleCancelled on Canceled, got %+v", cancelled)
	}

	// End-to-end SessionPool timeout must report timed out, not cancelled.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-persistent")
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	workDir := t.TempDir()
	t.Cleanup(func() { pool.CloseAll(context.Background()) })
	prof := AgentProfile{ID: "fake-acp", Protocol: ProtocolACP, Driver: "acp", Command: exe, Roles: []workflow.Role{workflow.RolePlanner}}
	if _, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-timeout", Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, Permission: PermReadOnly, Prompt: "warmup",
	}); err != nil {
		t.Fatalf("warmup failed: %v", err)
	}
	tCtx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	_, timeoutErr := pool.Prompt(tCtx, SessionTurnRequest{
		SessionKey: "sess-timeout", Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, Permission: PermReadOnly, Prompt: "WAIT_CANCEL",
	})
	if !errors.Is(timeoutErr, context.DeadlineExceeded) || strings.Contains(timeoutErr.Error(), "cancelled") {
		t.Fatalf("expected timed out error wrapping DeadlineExceeded, got %v", timeoutErr)
	}
}

type fakeACPStderrStarter struct {
	stderrText string
}

func (s *fakeACPStderrStarter) Start(context.Context, proc.Spec) (proc.Process, error) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	go func() {
		_, _ = io.WriteString(errW, s.stderrText)
		_ = errW.Close()
		// 模拟子进程写完致命 stderr 后立即崩溃退出（关闭 stdout 触发 initialize EOF）。
		_ = outW.Close()
		_ = inR.Close()
	}()
	return &fakeACPStderrProc{inR: inR, inW: inW, outR: outR, errR: errR}, nil
}

type fakeACPStderrProc struct {
	inR  *io.PipeReader
	inW  *io.PipeWriter
	outR *io.PipeReader
	errR *io.PipeReader
}

func (p *fakeACPStderrProc) Stdin() io.WriteCloser { return p.inW }
func (p *fakeACPStderrProc) Stdout() io.ReadCloser { return p.outR }
func (p *fakeACPStderrProc) Stderr() io.ReadCloser { return p.errR }
func (p *fakeACPStderrProc) TouchActivity()        {}
func (p *fakeACPStderrProc) Wait() (proc.Result, error) {
	return proc.Result{ExitCode: 9}, errors.New("exit 9")
}
func (p *fakeACPStderrProc) Terminate(time.Duration) error {
	_ = p.inR.Close()
	return nil
}

func TestRedactedTailBufferAndACPSessionStartupStderr(t *testing.T) {
	tb := newRedactedTailBuffer(40, proc.NewSecretRedactor("my-secret-value"))
	_, _ = tb.Write([]byte("你好世界你好世界"))
	_, _ = tb.Write([]byte("my-secret-"))
	_, _ = tb.Write([]byte("value end"))
	got := tb.String()
	if !utf8.ValidString(got) || strings.Contains(got, "my-secret-value") || !strings.Contains(got, proc.RedactedPlaceholder) || !strings.HasSuffix(got, "end") {
		t.Fatalf("unexpected redactedTailBuffer output: %q", got)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	starter := &fakeACPStderrStarter{stderrText: "fatal startup: sk-1234567890abcdef\n"}
	prof := AgentProfile{ID: "fake-acp", Protocol: ProtocolACP, Driver: "acp", Command: exe}

	drv := NewACPDriver(starter)
	_, err = drv.Invoke(t.Context(), InvokeRequest{Role: workflow.RolePlanner, Profile: prof, WorkDir: t.TempDir(), Permission: PermReadOnly, Prompt: "hi"})
	if err == nil || strings.Contains(err.Error(), "sk-1234567890abcdef") || !strings.Contains(err.Error(), "stderr tail:") || !strings.Contains(err.Error(), proc.RedactedPlaceholder) {
		t.Fatalf("expected redacted stderr tail from ACPDriver.Invoke, got %v", err)
	}

	pool := NewSessionPool(proc.NewOSRunner(), starter)
	t.Cleanup(func() { pool.CloseAll(context.Background()) })
	_, err = pool.Prompt(t.Context(), SessionTurnRequest{SessionKey: "stderr-fail", Role: workflow.RolePlanner, Profile: prof, WorkDir: t.TempDir(), Permission: PermReadOnly, Prompt: "hi"})
	if err == nil || strings.Contains(err.Error(), "sk-1234567890abcdef") || !strings.Contains(err.Error(), "stderr tail:") || !strings.Contains(err.Error(), proc.RedactedPlaceholder) {
		t.Fatalf("expected redacted stderr tail from SessionPool.openACPSession, got %v", err)
	}
}
