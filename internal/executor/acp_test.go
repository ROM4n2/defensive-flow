package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func runFakeACPAgent(mode string) int {
	agent := &fakeACPAgent{mode: mode}
	conn := acp.NewAgentSideConnection(agent, os.Stdout, os.Stdin)
	agent.conn = conn
	<-conn.Done()
	if mode == "acp-exit-nonzero" {
		return 7
	}
	return 0
}

type fakeACPAgent struct {
	mode        string
	conn        *acp.AgentSideConnection
	mu          sync.Mutex
	cwd         string
	initCount   int
	sessCount   int
	promptCount int
	cancelCount int
	cancelCh    chan struct{}
	activeMode  string
	mcpCount    int
	resumedID   string
}

func (a *fakeACPAgent) Authenticate(context.Context, acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	return acp.AuthenticateResponse{}, nil
}
func (a *fakeACPAgent) Logout(context.Context, acp.LogoutRequest) (acp.LogoutResponse, error) {
	return acp.LogoutResponse{}, nil
}
func (a *fakeACPAgent) Cancel(context.Context, acp.CancelNotification) error {
	a.mu.Lock()
	a.cancelCount++
	ch := a.cancelCh
	a.mu.Unlock()
	if ch != nil {
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
	return nil
}
func (a *fakeACPAgent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}
func (a *fakeACPAgent) DeleteSession(context.Context, acp.DeleteSessionRequest) (acp.DeleteSessionResponse, error) {
	return acp.DeleteSessionResponse{}, nil
}
func (a *fakeACPAgent) ListSessions(context.Context, acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, nil
}
func (a *fakeACPAgent) ResumeSession(_ context.Context, req acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	if a.mode == "acp-resume" && string(req.SessionId) == "known-sess-1" {
		a.mu.Lock()
		a.cwd = req.Cwd
		a.resumedID = string(req.SessionId)
		a.mcpCount = len(req.McpServers)
		a.mu.Unlock()
		return acp.ResumeSessionResponse{}, nil
	}
	return acp.ResumeSessionResponse{}, errors.New("session not found")
}
func (a *fakeACPAgent) SetSessionConfigOption(_ context.Context, req acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	if req.ValueId != nil {
		a.mu.Lock()
		a.activeMode = string(req.ValueId.Value)
		a.mu.Unlock()
	}
	return acp.SetSessionConfigOptionResponse{}, nil
}
func (a *fakeACPAgent) SetSessionMode(_ context.Context, req acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	a.mu.Lock()
	a.activeMode = string(req.ModeId)
	a.mu.Unlock()
	return acp.SetSessionModeResponse{}, nil
}

func (a *fakeACPAgent) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	a.mu.Lock()
	a.initCount++
	a.mu.Unlock()
	caps := acp.AgentCapabilities{}
	if a.mode == "acp-mode-config" {
		caps.McpCapabilities = acp.McpCapabilities{Http: true}
	}
	if a.mode == "acp-resume" {
		caps.SessionCapabilities = acp.SessionCapabilities{Resume: &acp.SessionResumeCapabilities{}}
	}
	return acp.InitializeResponse{
		ProtocolVersion:   acp.ProtocolVersionNumber,
		AgentCapabilities: caps,
		AgentInfo: &acp.Implementation{
			Name:    "fake-acp",
			Version: "0.1.0",
		},
	}, nil
}

func (a *fakeACPAgent) NewSession(_ context.Context, req acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	a.mu.Lock()
	a.cwd = req.Cwd
	a.sessCount++
	n := a.sessCount
	a.mcpCount = len(req.McpServers)
	a.mu.Unlock()
	resp := acp.NewSessionResponse{SessionId: acp.SessionId(fmt.Sprintf("sess-%d", n))}
	switch a.mode {
	case "acp-mode-config":
		cat := acp.SessionConfigOptionCategory("mode")
		opts := acp.SessionConfigSelectOptionsUngrouped{
			{Value: "build", Name: "build"},
			{Value: "plan", Name: "plan"},
		}
		a.mu.Lock()
		a.activeMode = "build"
		a.mu.Unlock()
		resp.ConfigOptions = []acp.SessionConfigOption{
			{
				Select: &acp.SessionConfigOptionSelect{
					Id:           "mode",
					Name:         "Session Mode",
					Category:     &cat,
					Type:         "select",
					CurrentValue: "build",
					Options:      acp.SessionConfigSelectOptions{Ungrouped: &opts},
				},
			},
		}
	case "acp-mode-legacy":
		a.mu.Lock()
		a.activeMode = "default"
		a.mu.Unlock()
		resp.Modes = &acp.SessionModeState{
			CurrentModeId: "default",
			AvailableModes: []acp.SessionMode{
				{Id: "default", Name: "Default"},
				{Id: "plan", Name: "Plan"},
			},
		}
	}
	return resp, nil
}

func permOptions() []acp.PermissionOption {
	return []acp.PermissionOption{
		{OptionId: "allow", Name: "Allow once", Kind: acp.PermissionOptionKindAllowOnce},
		{OptionId: "reject", Name: "Reject once", Kind: acp.PermissionOptionKindRejectOnce},
	}
}

func (a *fakeACPAgent) Prompt(ctx context.Context, req acp.PromptRequest) (acp.PromptResponse, error) {
	a.mu.Lock()
	cwd := a.cwd
	a.mu.Unlock()

	if a.mode == "acp-mode-config" || a.mode == "acp-mode-legacy" || a.mode == "acp-resume" {
		a.mu.Lock()
		mode := a.activeMode
		mcpCount := a.mcpCount
		resumed := a.resumedID
		a.mu.Unlock()
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
					SessionUpdate: "agent_message_chunk",
					Content:       acp.TextBlock(fmt.Sprintf("mode=%s mcp=%d resumed=%s sess=%s", mode, mcpCount, resumed, req.SessionId)),
				},
			},
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	if a.mode == "acp-persistent" {
		promptText := ""
		for _, blk := range req.Prompt {
			if blk.Text != nil {
				promptText += blk.Text.Text
			}
		}
		a.mu.Lock()
		a.promptCount++
		pCount := a.promptCount
		iCount := a.initCount
		sCount := a.sessCount
		if strings.Contains(promptText, "WAIT_CANCEL") {
			ch := make(chan struct{})
			a.cancelCh = ch
			a.mu.Unlock()
			_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: req.SessionId,
				Update: acp.SessionUpdate{
					AgentThoughtChunk: &acp.SessionUpdateAgentThoughtChunk{
						SessionUpdate: "agent_thought_chunk",
						Content:       acp.TextBlock("working..."),
					},
				},
			})
			select {
			case <-ch:
			case <-ctx.Done():
			}
			a.mu.Lock()
			cc := a.cancelCount
			a.mu.Unlock()
			_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
				SessionId: req.SessionId,
				Update: acp.SessionUpdate{
					AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
						SessionUpdate: "agent_message_chunk",
						Content:       acp.TextBlock(fmt.Sprintf("cancelled=%d", cc)),
					},
				},
			})
			return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
		}
		a.mu.Unlock()
		reply := fmt.Sprintf("pid=%d init=%d sess=%d prompt=%d msg=%s", os.Getpid(), iCount, sCount, pCount, promptText)
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
					SessionUpdate: "agent_message_chunk",
					Content:       acp.TextBlock(reply),
				},
			},
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	if a.mode == "acp-crash-after-first" {
		a.mu.Lock()
		a.promptCount++
		pCount := a.promptCount
		a.mu.Unlock()
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
					SessionUpdate: "agent_message_chunk",
					Content:       acp.TextBlock(fmt.Sprintf("pid=%d prompt=%d", os.Getpid(), pCount)),
				},
			},
		})
		go func() {
			time.Sleep(50 * time.Millisecond)
			os.Exit(0)
		}()
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	if a.mode == "acp-hang" {
		<-time.After(30 * time.Second)
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	if a.mode == "acp-exit-nonzero" {
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
					SessionUpdate: "agent_message_chunk",
					Content:       acp.TextBlock("partial"),
				},
			},
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	if a.mode == "acp-readonly" {
		// 1. 只读请求应被放行。
		readResp, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: req.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "tc-read",
				Kind:       acp.PatchSet(acp.ToolKindRead),
				Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: filepath.Join(cwd, "README.md")}}),
			},
			Options: permOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		// 2. 写入请求必须被拒绝。
		editResp, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: req.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "tc-edit",
				Kind:       acp.PatchSet(acp.ToolKindEdit),
				Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: filepath.Join(cwd, "README.md")}}),
			},
			Options: permOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		// 3. 执行命令请求必须被拒绝。
		execResp, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: req.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "tc-exec",
				Kind:       acp.PatchSet(acp.ToolKindExecute),
			},
			Options: permOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		// 4. WriteTextFile RPC 也必须被拒绝。
		_, writeErr := a.conn.WriteTextFile(ctx, acp.WriteTextFileRequest{
			SessionId: req.SessionId,
			Path:      filepath.Join(cwd, "pwn.txt"),
			Content:   "bad",
		})
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "tc-read", SessionUpdate: "tool_call"},
			},
		})
		msg := fmt.Sprintf("read=%v edit=%v exec=%v writeErr=%v",
			selectedOption(readResp), selectedOption(editResp), selectedOption(execResp), writeErr != nil)
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
					SessionUpdate: "agent_message_chunk",
					Content:       acp.TextBlock(msg),
				},
			},
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	if a.mode == "acp-write" {
		allowedPath := filepath.Join(cwd, "src", "ok.go")
		outsideScopePath := filepath.Join(cwd, "docs", "secret.md")
		escapePath := filepath.Join(cwd, "..", "escape.txt")

		// 1. 允许范围内的写入请求应被放行。
		okResp, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: req.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "tc-ok",
				Kind:       acp.PatchSet(acp.ToolKindEdit),
				Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: allowedPath}}),
			},
			Options: permOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		if selectedOption(okResp) == "allow" {
			if _, err := a.conn.WriteTextFile(ctx, acp.WriteTextFileRequest{
				SessionId: req.SessionId,
				Path:      allowedPath,
				Content:   "package src\n",
			}); err != nil {
				return acp.PromptResponse{}, err
			}
		}
		// 2. Scope 外写入必须被拒。
		scopeResp, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: req.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "tc-scope",
				Kind:       acp.PatchSet(acp.ToolKindEdit),
				Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: outsideScopePath}}),
			},
			Options: permOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		// 3. .. 逃逸路径必须被拒。
		escapeResp, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: req.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "tc-escape",
				Kind:       acp.PatchSet(acp.ToolKindEdit),
				Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: escapePath}}),
			},
			Options: permOptions(),
		})
		if err != nil {
			return acp.PromptResponse{}, err
		}
		// 4. WriteTextFile 直接越界也必须被拒。
		_, writeEscapeErr := a.conn.WriteTextFile(ctx, acp.WriteTextFileRequest{
			SessionId: req.SessionId,
			Path:      escapePath,
			Content:   "bad",
		})
		msg := fmt.Sprintf("ok=%v scope=%v escape=%v writeEscapeErr=%v",
			selectedOption(okResp), selectedOption(scopeResp), selectedOption(escapeResp), writeEscapeErr != nil)
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
					SessionUpdate: "agent_message_chunk",
					Content:       acp.TextBlock(msg),
				},
			},
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	}

	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}

func selectedOption(resp acp.RequestPermissionResponse) string {
	if resp.Outcome.Selected != nil {
		return string(resp.Outcome.Selected.OptionId)
	}
	return "cancelled"
}

func TestACPDriverReadOnlyAndWritePermissions(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	drv := NewACPDriver(proc.NewOSStarter())

	t.Run("read_only_denies_write_and_exec", func(t *testing.T) {
		t.Setenv("DFS_EXEC_TEST_CHILD", "acp-readonly")
		dir := t.TempDir()
		var diag bytes.Buffer
		res, err := drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner,
			Profile: AgentProfile{
				ID:       "fake-acp",
				Protocol: ProtocolACP,
				Driver:   "acp",
				Command:  exe,
			},
			WorkDir:       dir,
			Permission:    PermReadOnly,
			Prompt:        "plan task",
			DiagnosticLog: &diag,
		})
		if err != nil {
			t.Fatalf("Invoke failed: %v", err)
		}
		if res.DeniedRequests != 3 || res.ToolEvents != 1 {
			t.Fatalf("expected denied=3 toolEvents=1, got %+v", res)
		}
		if !strings.Contains(res.Text, "read=allow edit=reject exec=reject writeErr=true") {
			t.Fatalf("unexpected agent report: %q", res.Text)
		}
		if _, serr := os.Stat(filepath.Join(dir, "pwn.txt")); !os.IsNotExist(serr) {
			t.Fatal("read-only ACP call must not create files")
		}
	})

	t.Run("worktree_write_enforces_scope_and_blocks_escape", func(t *testing.T) {
		t.Setenv("DFS_EXEC_TEST_CHILD", "acp-write")
		parent := t.TempDir()
		dir := filepath.Join(parent, "wt")
		if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
			t.Fatal(err)
		}
		res, err := drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RoleBuilder,
			Profile: AgentProfile{
				ID:       "fake-acp",
				Protocol: ProtocolACP,
				Driver:   "acp",
				Command:  exe,
			},
			WorkDir:      dir,
			Permission:   PermWorktreeWrite,
			AllowedScope: []string{"src"},
			Prompt:       "edit src/ok.go",
		})
		if err != nil {
			t.Fatalf("Invoke failed: %v", err)
		}
		if res.DeniedRequests != 3 {
			t.Fatalf("expected denied=3 (scope + escape + writeEscape), got %+v", res)
		}
		if !strings.Contains(res.Text, "ok=allow scope=reject escape=reject writeEscapeErr=true") {
			t.Fatalf("unexpected agent report: %q", res.Text)
		}
		if data, rerr := os.ReadFile(filepath.Join(dir, "src", "ok.go")); rerr != nil || string(data) != "package src\n" {
			t.Fatalf("expected src/ok.go written, got data=%q err=%v", string(data), rerr)
		}
		if _, serr := os.Stat(filepath.Join(parent, "escape.txt")); !os.IsNotExist(serr) {
			t.Fatal("escaped file must not be written")
		}
	})
}

func TestACPDriverCancelAndIdleTimeoutTerminate(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	drv := NewACPDriver(proc.NewOSStarter())

	t.Run("cancel", func(t *testing.T) {
		t.Setenv("DFS_EXEC_TEST_CHILD", "acp-hang")
		ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
		defer cancel()
		start := time.Now()
		_, err := drv.Invoke(ctx, InvokeRequest{
			Role: workflow.RolePlanner,
			Profile: AgentProfile{
				ID:       "fake-acp",
				Protocol: ProtocolACP,
				Driver:   "acp",
				Command:  exe,
			},
			WorkDir:    t.TempDir(),
			Permission: PermReadOnly,
			Prompt:     "hang",
		})
		if err == nil || (!errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled)) {
			t.Fatalf("expected context cancel/deadline error, got %v", err)
		}
		if time.Since(start) > 5*time.Second {
			t.Fatalf("ACP cancel took too long: %s", time.Since(start))
		}
	})

	t.Run("idle_timeout", func(t *testing.T) {
		t.Setenv("DFS_EXEC_TEST_CHILD", "acp-hang")
		start := time.Now()
		_, err := drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner,
			Profile: AgentProfile{
				ID:       "fake-acp",
				Protocol: ProtocolACP,
				Driver:   "acp",
				Command:  exe,
			},
			WorkDir:     t.TempDir(),
			Permission:  PermReadOnly,
			Prompt:      "hang",
			IdleTimeout: 200 * time.Millisecond,
		})
		if err == nil || !errors.Is(err, proc.ErrIdle) {
			t.Fatalf("expected proc.ErrIdle, got %v", err)
		}
		if time.Since(start) > 5*time.Second {
			t.Fatalf("ACP idle timeout took too long: %s", time.Since(start))
		}
	})

	t.Run("nonzero_exit_after_prompt_fails", func(t *testing.T) {
		t.Setenv("DFS_EXEC_TEST_CHILD", "acp-exit-nonzero")
		res, err := drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner,
			Profile: AgentProfile{
				ID:       "fake-acp",
				Protocol: ProtocolACP,
				Driver:   "acp",
				Command:  exe,
			},
			WorkDir:    t.TempDir(),
			Permission: PermReadOnly,
			Prompt:     "partial crash",
		})
		if err == nil {
			t.Fatalf("expected error on non-zero exit after prompt, got nil (res=%+v)", res)
		}
		if !strings.Contains(err.Error(), "7") {
			t.Fatalf("expected exit code 7 in error, got %v", err)
		}
	})

	t.Run("sdk_logs_do_not_leak_to_default_slog", func(t *testing.T) {
		var defaultBuf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&defaultBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
		t.Cleanup(func() { slog.SetDefault(prev) })

		workDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(workDir, "README.md"), []byte("hello"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("DFS_EXEC_TEST_CHILD", "acp-readonly")
		var diag bytes.Buffer
		if _, err := drv.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RolePlanner,
			Profile: AgentProfile{
				ID:       "fake-acp",
				Protocol: ProtocolACP,
				Driver:   "acp",
				Command:  exe,
			},
			WorkDir:       workDir,
			Permission:    PermReadOnly,
			Prompt:        "check logs",
			DiagnosticLog: &diag,
		}); err != nil {
			t.Fatalf("Invoke failed: %v", err)
		}
		if defaultBuf.Len() != 0 {
			t.Fatalf("expected no ACP SDK logs in slog.Default(), got %q", defaultBuf.String())
		}
	})
}

func TestACPClientCoalescesTokenChunks(t *testing.T) {
	var got []StreamEvent
	req := InvokeRequest{
		Role:    workflow.RolePlanner,
		Profile: AgentProfile{ID: "opencode-acp"},
		OnEvent: func(ev StreamEvent) { got = append(got, ev) },
	}
	client := &acpClient{
		req:       req,
		proc:      noopProc{},
		writeDiag: func([]byte) {},
		emitter:   newEventEmitter(req),
	}

	ctx := t.Context()
	for _, tok := range []string{"a", " concise", ",", " executable", " plan", "."} {
		if err := client.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: "s1",
			Update: acp.SessionUpdate{
				AgentThoughtChunk: &acp.SessionUpdateAgentThoughtChunk{
					SessionUpdate: "agent_thought_chunk",
					Content:       acp.TextBlock(tok),
				},
			},
		}); err != nil {
			t.Fatalf("SessionUpdate thought failed: %v", err)
		}
	}
	if err := client.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: "s1",
		Update: acp.SessionUpdate{
			ToolCall: &acp.SessionUpdateToolCall{
				SessionUpdate: "tool_call",
				ToolCallId:    "tc-1",
				Title:         "read README.md",
				Kind:          acp.ToolKindRead,
				Status:        acp.ToolCallStatusCompleted,
			},
		},
	}); err != nil {
		t.Fatalf("SessionUpdate tool_call failed: %v", err)
	}
	for _, tok := range []string{"Hello", " ", "world"} {
		if err := client.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: "s1",
			Update: acp.SessionUpdate{
				AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
					SessionUpdate: "agent_message_chunk",
					Content:       acp.TextBlock(tok),
				},
			},
		}); err != nil {
			t.Fatalf("SessionUpdate message failed: %v", err)
		}
	}
	client.flushPending()

	if len(got) != 3 {
		t.Fatalf("expected 3 coalesced events, got %d: %+v", len(got), got)
	}
	if got[0].Kind != StreamThinking || got[0].Detail != "a concise, executable plan." {
		t.Fatalf("unexpected thinking event: %+v", got[0])
	}
	if got[1].Kind != StreamToolCall {
		t.Fatalf("unexpected tool_call event: %+v", got[1])
	}
	if got[2].Kind != StreamTextDelta || got[2].Detail != "Hello world" {
		t.Fatalf("unexpected text_delta event: %+v", got[2])
	}
}
