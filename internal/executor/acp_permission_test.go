package executor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakePermACPAgent struct {
	conn *acp.AgentSideConnection
	mu   sync.Mutex
	mode string
}

func runFakePermACPAgent() int {
	a := &fakePermACPAgent{mode: "build"}
	conn := acp.NewAgentSideConnection(a, os.Stdout, os.Stdin)
	a.conn = conn
	<-conn.Done()
	return 0
}

func (a *fakePermACPAgent) Authenticate(context.Context, acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	return acp.AuthenticateResponse{}, nil
}
func (a *fakePermACPAgent) Logout(context.Context, acp.LogoutRequest) (acp.LogoutResponse, error) {
	return acp.LogoutResponse{}, nil
}
func (a *fakePermACPAgent) Cancel(context.Context, acp.CancelNotification) error { return nil }
func (a *fakePermACPAgent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}
func (a *fakePermACPAgent) DeleteSession(context.Context, acp.DeleteSessionRequest) (acp.DeleteSessionResponse, error) {
	return acp.DeleteSessionResponse{}, nil
}
func (a *fakePermACPAgent) ListSessions(context.Context, acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, nil
}
func (a *fakePermACPAgent) LoadSession(context.Context, acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	return acp.LoadSessionResponse{}, nil
}
func (a *fakePermACPAgent) ResumeSession(context.Context, acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	return acp.ResumeSessionResponse{}, nil
}
func (a *fakePermACPAgent) ExtMethod(context.Context, string, any) (any, error) { return nil, nil }
func (a *fakePermACPAgent) ExtNotification(context.Context, string, any) error  { return nil }

func (a *fakePermACPAgent) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	return acp.InitializeResponse{
		ProtocolVersion: acp.ProtocolVersionNumber,
		AgentInfo:       &acp.Implementation{Name: "fake-perm", Version: "1.0.0"},
	}, nil
}

func (a *fakePermACPAgent) NewSession(context.Context, acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	return acp.NewSessionResponse{
		SessionId: "perm-sess-1",
		Modes: &acp.SessionModeState{
			CurrentModeId: "build",
			AvailableModes: []acp.SessionMode{
				{Id: "build", Name: "Build"},
				{Id: "plan", Name: "Plan"},
			},
		},
	}, nil
}

func (a *fakePermACPAgent) SetSessionConfigOption(context.Context, acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	return acp.SetSessionConfigOptionResponse{}, nil
}

func (a *fakePermACPAgent) SetSessionMode(_ context.Context, req acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	a.mu.Lock()
	a.mode = string(req.ModeId)
	a.mu.Unlock()
	return acp.SetSessionModeResponse{}, nil
}

func (a *fakePermACPAgent) Prompt(ctx context.Context, req acp.PromptRequest) (acp.PromptResponse, error) {
	title := "编辑 main.go"
	kind := acp.ToolKindEdit
	resp, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
		SessionId: req.SessionId,
		ToolCall: acp.ToolCallUpdate{
			ToolCallId: "tc-1",
			Title:      acp.PatchSet(title),
			Kind:       acp.PatchSet(kind),
			Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: "main.go"}}),
		},
		Options: []acp.PermissionOption{
			{OptionId: "allow-once", Name: "允许一次", Kind: acp.PermissionOptionKindAllowOnce},
			{OptionId: "reject-once", Name: "拒绝", Kind: acp.PermissionOptionKindRejectOnce},
		},
	})
	outcome := "cancelled"
	if err == nil && resp.Outcome.Selected != nil {
		outcome = string(resp.Outcome.Selected.OptionId)
	}
	a.mu.Lock()
	curMode := a.mode
	a.mu.Unlock()
	_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: req.SessionId,
		Update: acp.SessionUpdate{
			AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
				SessionUpdate: "agent_message_chunk",
				Content:       acp.TextBlock("mode=" + curMode + ";outcome=" + outcome),
			},
		},
	})
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}

func TestNativeShellInteractivePermissionAndNoAutoPlan(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-perm")
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	defer pool.CloseAll(context.Background())

	dir := t.TempDir()
	prof := AgentProfile{ID: "opencode-acp", Protocol: ProtocolACP, Driver: "acp", Command: exe}

	// OpenCode under PermNativeShell must NOT inject OPENCODE_CONFIG_CONTENT.
	env, sandbox := buildACPSessionEnvForMode(prof, PermNativeShell, false)
	if sandbox != "" {
		t.Fatalf("expected empty sandbox for PermNativeShell, got %q", sandbox)
	}
	for _, kv := range env {
		if strings.HasPrefix(strings.ToUpper(kv), "OPENCODE_CONFIG_CONTENT=") {
			t.Fatalf("unexpected OPENCODE_CONFIG_CONTENT injected under PermNativeShell")
		}
	}

	// Allow once via interactive prompter, and verify agent stayed in build mode (no auto-plan).
	res, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "s-allow",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    dir,
		Permission: PermNativeShell,
		Prompt:     "edit",
		PermissionPrompter: func(_ context.Context, p workflow.PermissionPrompt) (workflow.PermissionDecision, error) {
			if p.Title != "编辑 main.go" || len(p.Paths) != 1 || p.Paths[0] != "main.go" {
				t.Fatalf("unexpected prompt: %+v", p)
			}
			return workflow.PermissionDecision{OptionID: "allow-once"}, nil
		},
	})
	if err != nil {
		t.Fatalf("Prompt allow failed: %v", err)
	}
	if res.Text != "mode=build;outcome=allow-once" || res.DeniedRequests != 0 {
		t.Fatalf("unexpected allow result: %+v", res)
	}

	// Reject once increments deniedRequests.
	res, err = pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "s-allow",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    dir,
		Permission: PermNativeShell,
		Prompt:     "edit2",
		PermissionPrompter: func(_ context.Context, _ workflow.PermissionPrompt) (workflow.PermissionDecision, error) {
			return workflow.PermissionDecision{OptionID: "reject-once"}, nil
		},
	})
	if err != nil || res.Text != "mode=build;outcome=reject-once" || res.DeniedRequests != 1 {
		t.Fatalf("unexpected reject result: res=%+v err=%v", res, err)
	}

	// Cancel returns OutcomeCancelled.
	res, err = pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "s-allow",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    dir,
		Permission: PermNativeShell,
		Prompt:     "edit3",
		PermissionPrompter: func(_ context.Context, _ workflow.PermissionPrompt) (workflow.PermissionDecision, error) {
			return workflow.PermissionDecision{Cancelled: true}, nil
		},
	})
	if err != nil || res.Text != "mode=build;outcome=cancelled" || res.DeniedRequests != 1 {
		t.Fatalf("unexpected cancel result: res=%+v err=%v", res, err)
	}
}

func TestResolveProjectAdapterFromRoots(t *testing.T) {
	root := t.TempDir()
	js := filepath.Join(root, "tools", "acp-adapters", "node_modules", "@agentclientprotocol", "codex-acp", "dist", "index.js")
	if err := os.MkdirAll(filepath.Dir(js), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(js, []byte("// stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "desktop-native", "cmd")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}

	bin, args, found, err := resolveProjectAdapterFromRoots("codex-acp", []string{"--flag"}, []string{nested})
	if err != nil || !found {
		t.Fatalf("expected project-local codex-acp resolved, found=%v err=%v", found, err)
	}
	if !strings.Contains(strings.ToLower(filepath.Base(bin)), "node") || len(args) != 2 || args[0] != js || args[1] != "--flag" {
		t.Fatalf("unexpected resolution: bin=%q args=%v", bin, args)
	}

	// 非 codex 适配器在 Windows 命中 .cmd/.bat shim 时必须经 cmd.exe /d /s /c 包装，避免 CreateProcess 报错。
	binDir := filepath.Join(root, "tools", "acp-adapters", "node_modules", ".bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	shimName := "custom-acp"
	if runtime.GOOS == "windows" {
		shimName = "custom-acp.cmd"
	}
	shimPath := filepath.Join(binDir, shimName)
	if err := os.WriteFile(shimPath, []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bin2, args2, found2, err2 := resolveProjectAdapterFromRoots("custom-acp", []string{"--acp"}, []string{nested})
	if err2 != nil || !found2 {
		t.Fatalf("expected project-local custom-acp resolved, found=%v err=%v", found2, err2)
	}
	if runtime.GOOS == "windows" {
		if !strings.Contains(strings.ToLower(filepath.Base(bin2)), "cmd") || len(args2) != 5 || args2[0] != "/d" || args2[1] != "/s" || args2[2] != "/c" || args2[3] != shimPath || args2[4] != "--acp" {
			t.Fatalf("expected Windows .cmd wrapper, got bin=%q args=%v", bin2, args2)
		}
	} else if bin2 != shimPath || len(args2) != 1 || args2[0] != "--acp" {
		t.Fatalf("unexpected non-Windows resolution: bin=%q args=%v", bin2, args2)
	}
}

func TestWriteTextFileNativeShellAndReadOnly(t *testing.T) {
	dir := t.TempDir()
	outsideDir := t.TempDir()
	validPath := filepath.Join(dir, "ok.txt")
	outsidePath := filepath.Join(outsideDir, "escape.txt")

	c := &acpClient{
		proc: noopProc{},
		req:  InvokeRequest{WorkDir: dir, Permission: PermNativeShell},
	}

	// PermNativeShell 允许写入工作区内合法文件，与 Initialize 的 WriteTextFile: true 一致。
	if _, err := c.WriteTextFile(t.Context(), acp.WriteTextFileRequest{Path: validPath, Content: "hello"}); err != nil {
		t.Fatalf("expected PermNativeShell WriteTextFile in workdir to succeed, got %v", err)
	}
	if data, err := os.ReadFile(validPath); err != nil || string(data) != "hello" {
		t.Fatalf("unexpected written content: data=%q err=%v", string(data), err)
	}

	// 纵深防护仍须拒绝逃逸工作区的路径。
	if _, err := c.WriteTextFile(t.Context(), acp.WriteTextFileRequest{Path: outsidePath, Content: "nope"}); err == nil {
		t.Fatalf("expected PermNativeShell WriteTextFile outside workdir to be denied")
	}

	// PermReadOnly 仍须无条件拒绝写入。
	c.req.Permission = PermReadOnly
	if _, err := c.WriteTextFile(t.Context(), acp.WriteTextFileRequest{Path: validPath, Content: "blocked"}); err == nil {
		t.Fatalf("expected PermReadOnly WriteTextFile to be denied")
	}
}

func TestAcquireACPSessionDoesNotPoisonOtherWaiters(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-perm")
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	defer pool.CloseAll(context.Background())

	dir := t.TempDir()
	prof := AgentProfile{ID: "opencode-acp", Protocol: ProtocolACP, Driver: "acp", Command: exe}
	req := SessionTurnRequest{
		SessionKey: "s-flight",
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    dir,
		Permission: PermNativeShell,
	}

	// 模拟发起方在持 flight 期间取消 ctx，随后删除 opening 并关闭 done；存活等待方应重试并成功建连。
	done := make(chan struct{})
	pool.mu.Lock()
	pool.opening["s-flight"] = &acpOpenFlight{
		done:          done,
		err:           context.Canceled,
		ownerCanceled: true,
		profileID:     prof.ID,
		workDir:       dir,
		role:          req.Role,
		guardMode:     req.effectiveGuardMode(),
		permission:    PermNativeShell,
	}
	pool.mu.Unlock()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		pool.mu.Lock()
		delete(pool.opening, "s-flight")
		close(done)
		pool.mu.Unlock()
	}()

	s, err := pool.acquireACPSession(t.Context(), "s-flight", dir, PermNativeShell, req)
	wg.Wait()
	if err != nil || s == nil {
		t.Fatalf("expected live waiter to recover from owner cancellation, got sess=%v err=%v", s, err)
	}

	// 参数不匹配的 flight 错误也不得透传给其他 profile 的并发请求。
	done2 := make(chan struct{})
	pool.mu.Lock()
	delete(pool.acp, "s-flight")
	pool.opening["s-flight"] = &acpOpenFlight{
		done:       done2,
		err:        errors.New("other profile failed"),
		profileID:  "other-profile",
		workDir:    dir,
		role:       req.Role,
		guardMode:  req.effectiveGuardMode(),
		permission: PermNativeShell,
	}
	pool.mu.Unlock()
	wg.Add(1)
	go func() {
		defer wg.Done()
		pool.mu.Lock()
		delete(pool.opening, "s-flight")
		close(done2)
		pool.mu.Unlock()
	}()

	s2, err := pool.acquireACPSession(t.Context(), "s-flight", dir, PermNativeShell, req)
	wg.Wait()
	if err != nil || s2 == nil {
		t.Fatalf("expected mismatched flight error not to poison caller, got sess=%v err=%v", s2, err)
	}
	s.close(context.Background())
}
