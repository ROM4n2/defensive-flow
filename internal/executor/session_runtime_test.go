package executor

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestACPSessionPoolReusesProcessAndSessionAcrossTurns(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-persistent")

	workDir := t.TempDir()
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	// 必须在 TempDir() 之后注册 Cleanup（LIFO），确保先终止子进程释放 workDir 句柄再删除临时目录。
	t.Cleanup(func() { pool.CloseAll(context.Background()) })
	prof := AgentProfile{
		ID:       "fake-acp",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  exe,
		Roles:    []workflow.Role{workflow.RolePlanner},
	}

	res1, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-reuse",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "turn1",
	})
	if err != nil {
		t.Fatalf("turn 1 failed: %v", err)
	}
	if !strings.Contains(res1.Text, "init=1 sess=1 prompt=1 msg=turn1") {
		t.Fatalf("unexpected turn 1 text: %q", res1.Text)
	}

	res2, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-reuse",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "turn2",
	})
	if err != nil {
		t.Fatalf("turn 2 failed: %v", err)
	}
	if !strings.Contains(res2.Text, "init=1 sess=1 prompt=2 msg=turn2") {
		t.Fatalf("expected reused ACP process/session on turn 2, got %q", res2.Text)
	}
	pid1 := strings.Fields(res1.Text)[0]
	pid2 := strings.Fields(res2.Text)[0]
	if pid1 != pid2 {
		t.Fatalf("expected same child PID across turns, got %s vs %s", pid1, pid2)
	}
	st := pool.Status("sess-reuse")
	if st.State != SessionIdle || st.Turns != 2 || st.SessionID != res1.SessionID {
		t.Fatalf("unexpected session status: %+v", st)
	}
}

func TestACPSessionPoolTransparentlyReopensAfterCrash(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-crash-after-first")

	workDir := t.TempDir()
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	// 必须在 TempDir() 之后注册 Cleanup（LIFO），确保先终止子进程释放 workDir 句柄再删除临时目录。
	t.Cleanup(func() { pool.CloseAll(context.Background()) })
	prof := AgentProfile{
		ID:       "fake-acp",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  exe,
		Roles:    []workflow.Role{workflow.RolePlanner},
	}

	res1, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-crash",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "first",
	})
	if err != nil {
		t.Fatalf("turn 1 failed: %v", err)
	}

	// 确定性等待子进程退出并触发 conn.Done()（避免 -race 下固定 sleep 偶发抖动）。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pool.mu.Lock()
		s := pool.acp["sess-crash"]
		pool.mu.Unlock()
		if s == nil || s.isDead() {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	res2, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-crash",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "second",
	})
	if err != nil {
		t.Fatalf("turn 2 after crash should reopen transparently, got: %v", err)
	}
	pid1 := strings.Fields(res1.Text)[0]
	pid2 := strings.Fields(res2.Text)[0]
	if pid1 == pid2 {
		t.Fatalf("expected new child PID after crash, got same %s", pid1)
	}
}

func TestACPSessionPoolCancelTurnPreservesSessionAndCloseAllCleansUp(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-persistent")

	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	workDir := t.TempDir()
	prof := AgentProfile{
		ID:       "fake-acp",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  exe,
		Roles:    []workflow.Role{workflow.RolePlanner},
	}

	// 先跑一轮建立健康会话。
	res1, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-cancel",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "warmup",
	})
	if err != nil {
		t.Fatalf("warmup failed: %v", err)
	}

	var events []StreamEvent
	var evMu sync.Mutex
	errCh := make(chan error, 1)
	go func() {
		_, perr := pool.Prompt(t.Context(), SessionTurnRequest{
			SessionKey: "sess-cancel",
			Role:       workflow.RolePlanner,
			Profile:    prof,
			WorkDir:    workDir,
			Permission: PermReadOnly,
			Prompt:     "WAIT_CANCEL",
			OnEvent: func(ev StreamEvent) {
				evMu.Lock()
				events = append(events, ev)
				evMu.Unlock()
			},
		})
		errCh <- perr
	}()

	time.Sleep(150 * time.Millisecond)
	if !pool.Cancel("sess-cancel") {
		t.Fatalf("expected Cancel to return true during active turn")
	}
	select {
	case <-errCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("cancelled turn did not return in time")
	}

	evMu.Lock()
	sawThinking := false
	for _, ev := range events {
		if ev.Kind == StreamThinking {
			sawThinking = true
		}
	}
	evMu.Unlock()
	if !sawThinking {
		t.Fatalf("expected flushed thinking event after cancel, got %+v", events)
	}

	// 取消后同一会话仍可继续复用。
	res3, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "sess-cancel",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermReadOnly,
		Prompt:     "after-cancel",
	})
	if err != nil {
		t.Fatalf("turn after cancel failed: %v", err)
	}
	pid1 := strings.Fields(res1.Text)[0]
	pid3 := strings.Fields(res3.Text)[0]
	if pid1 != pid3 {
		t.Fatalf("expected same session PID after turn cancel, got %s vs %s", pid1, pid3)
	}

	pool.CloseAll(t.Context())
	if st := pool.Status("sess-cancel"); st.State != SessionClosed {
		t.Fatalf("expected closed status after CloseAll, got %+v", st)
	}
}

type probeCountingRunner struct {
	mu           sync.Mutex
	versionCalls int
	authCalls    int
	execArgs     [][]string
	failExec     bool
	stdoutByMode func(args []string) string
}

func (r *probeCountingRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case slices.Equal(spec.Args, []string{"--version"}):
		r.versionCalls++
	case slices.Equal(spec.Args, []string{"login", "status"}), slices.Equal(spec.Args, []string{"auth", "status"}):
		r.authCalls++
	default:
		r.execArgs = append(r.execArgs, slices.Clone(spec.Args))
		if r.failExec {
			return proc.Result{ExitCode: 1}, os.ErrInvalid
		}
	}
	if spec.Stdout != nil && r.stdoutByMode != nil {
		_, _ = spec.Stdout.Write([]byte(r.stdoutByMode(spec.Args)))
	}
	return proc.Result{ExitCode: 0}, nil
}

func TestCLIProbeCacheAndResumeSessionID(t *testing.T) {
	workDir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	t.Run("codex_probe_cache_and_resume", func(t *testing.T) {
		r := &probeCountingRunner{
			stdoutByMode: func(args []string) string {
				switch {
				case slices.Equal(args, []string{"--version"}):
					return "codex-cli 0.42.0\n"
				case slices.Equal(args, []string{"login", "status"}):
					return "Logged in\n"
				default:
					return `{"type":"thread.started","thread_id":"thr-123"}` + "\n" +
						`{"type":"item.completed","item":{"type":"agent_message","text":"ok"}}` + "\n"
				}
			},
		}
		drv := NewCodex(r)
		prof := AgentProfile{ID: "codex-cli", Protocol: ProtocolCLI, Driver: "codex", Command: exe}

		res1, err := drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, PersistSession: true, Prompt: "hi",
		})
		if err != nil {
			t.Fatalf("codex turn 1 failed: %v", err)
		}
		if res1.SessionID != "thr-123" {
			t.Fatalf("expected thread_id thr-123, got %q", res1.SessionID)
		}

		_, err = drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, PersistSession: true, SessionID: res1.SessionID, Prompt: "next",
		})
		if err != nil {
			t.Fatalf("codex turn 2 failed: %v", err)
		}
		if r.versionCalls != 1 || r.authCalls != 1 {
			t.Fatalf("expected cached codex probe (1/1), got version=%d auth=%d", r.versionCalls, r.authCalls)
		}
		if len(r.execArgs) != 2 || !slices.Contains(r.execArgs[1], "resume") || !slices.Contains(r.execArgs[1], "thr-123") {
			t.Fatalf("expected codex resume thr-123 on turn 2, got %+v", r.execArgs)
		}

		// 执行失败应使探测缓存失效。
		r.failExec = true
		_, _ = drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, PersistSession: true, Prompt: "boom",
		})
		r.failExec = false
		_, _ = drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, PersistSession: true, Prompt: "retry",
		})
		if r.versionCalls != 2 || r.authCalls != 2 {
			t.Fatalf("expected probe cache invalidated after error (2/2), got version=%d auth=%d", r.versionCalls, r.authCalls)
		}
	})

	t.Run("claude_probe_cache_and_resume", func(t *testing.T) {
		r := &probeCountingRunner{
			stdoutByMode: func(args []string) string {
				switch {
				case slices.Equal(args, []string{"--version"}):
					return "2.1.348 (Claude Code)\n"
				case slices.Equal(args, []string{"auth", "status"}):
					return `{"loggedIn":true}`
				default:
					return `{"type":"system","subtype":"init","session_id":"cl-456"}` + "\n" +
						`{"type":"result","result":"done","session_id":"cl-456"}` + "\n"
				}
			},
		}
		drv := NewClaude(r)
		prof := AgentProfile{ID: "claude-cli", Protocol: ProtocolCLI, Driver: "claude", Command: exe}

		res1, err := drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, PersistSession: true, Prompt: "hi",
		})
		if err != nil {
			t.Fatalf("claude turn 1 failed: %v", err)
		}
		if res1.SessionID != "cl-456" {
			t.Fatalf("expected session_id cl-456, got %q", res1.SessionID)
		}

		_, err = drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner, Profile: prof, WorkDir: workDir, PersistSession: true, SessionID: res1.SessionID, Prompt: "next",
		})
		if err != nil {
			t.Fatalf("claude turn 2 failed: %v", err)
		}
		if r.versionCalls != 1 || r.authCalls != 1 {
			t.Fatalf("expected cached claude probe (1/1), got version=%d auth=%d", r.versionCalls, r.authCalls)
		}
		if len(r.execArgs) != 2 || !slices.Contains(r.execArgs[1], "--resume") || !slices.Contains(r.execArgs[1], "cl-456") {
			t.Fatalf("expected claude --resume cl-456 on turn 2, got %+v", r.execArgs)
		}
		if slices.Contains(r.execArgs[0], "--no-session-persistence") || slices.Contains(r.execArgs[1], "--no-session-persistence") {
			t.Fatalf("expected --no-session-persistence omitted when PersistSession=true, got %+v", r.execArgs)
		}
	})
}
