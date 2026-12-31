package executor

import (
	"context"
	"errors"
	"fmt"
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

type fakeCompactionACPAgent struct {
	conn *acp.AgentSideConnection

	mu                sync.Mutex
	sawCompactionCap  bool
	promptCount       int
	writeErr          string
	permOutcome       string
	readRevokedErr    string
}

func runFakeCompactionACPAgent() int {
	a := &fakeCompactionACPAgent{}
	conn := acp.NewAgentSideConnection(a, os.Stdout, os.Stdin)
	a.conn = conn
	<-conn.Done()
	return 0
}

func (a *fakeCompactionACPAgent) Authenticate(context.Context, acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	return acp.AuthenticateResponse{}, nil
}
func (a *fakeCompactionACPAgent) Logout(context.Context, acp.LogoutRequest) (acp.LogoutResponse, error) {
	return acp.LogoutResponse{}, nil
}
func (a *fakeCompactionACPAgent) Cancel(context.Context, acp.CancelNotification) error { return nil }
func (a *fakeCompactionACPAgent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}
func (a *fakeCompactionACPAgent) DeleteSession(context.Context, acp.DeleteSessionRequest) (acp.DeleteSessionResponse, error) {
	return acp.DeleteSessionResponse{}, nil
}
func (a *fakeCompactionACPAgent) ListSessions(context.Context, acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, nil
}
func (a *fakeCompactionACPAgent) LoadSession(context.Context, acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	return acp.LoadSessionResponse{}, nil
}
func (a *fakeCompactionACPAgent) ResumeSession(context.Context, acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	return acp.ResumeSessionResponse{}, nil
}
func (a *fakeCompactionACPAgent) ExtMethod(context.Context, string, any) (any, error) { return nil, nil }
func (a *fakeCompactionACPAgent) ExtNotification(context.Context, string, any) error  { return nil }
func (a *fakeCompactionACPAgent) SetSessionConfigOption(context.Context, acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	return acp.SetSessionConfigOptionResponse{}, nil
}
func (a *fakeCompactionACPAgent) SetSessionMode(context.Context, acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	return acp.SetSessionModeResponse{}, nil
}

func (a *fakeCompactionACPAgent) Initialize(_ context.Context, req acp.InitializeRequest) (acp.InitializeResponse, error) {
	a.mu.Lock()
	a.sawCompactionCap = req.ClientCapabilities.Session != nil && req.ClientCapabilities.Session.Compaction != nil
	a.mu.Unlock()
	return acp.InitializeResponse{
		ProtocolVersion: acp.ProtocolVersionNumber,
		AgentInfo:       &acp.Implementation{Name: "fake-compact", Version: "1.0.0"},
	}, nil
}

func (a *fakeCompactionACPAgent) NewSession(context.Context, acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	return acp.NewSessionResponse{SessionId: "cmp-sess-1"}, nil
}

func (a *fakeCompactionACPAgent) Prompt(ctx context.Context, req acp.PromptRequest) (acp.PromptResponse, error) {
	text := ""
	if len(req.Prompt) > 0 && req.Prompt[0].Text != nil {
		text = req.Prompt[0].Text.Text
	}
	a.mu.Lock()
	a.promptCount++
	capOK := a.sawCompactionCap
	a.mu.Unlock()

	if !capOK {
		return acp.PromptResponse{}, errors.New("missing client session.compaction capability")
	}
	switch text {
	case "compact-ok":
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				CompactionUpdate: &acp.SessionCompactionUpdate{
					SessionUpdate: "compaction_update",
					CompactionId:  "cmp-1",
					Status:        acp.CompactionStatusInProgress,
				},
			},
		})
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				CompactionSummaryChunk: &acp.SessionUpdateCompactionSummaryChunk{
					SessionUpdate: "compaction_summary_chunk",
					CompactionId:  "cmp-1",
					Content:       acp.TextBlock("chunk-1 "),
				},
			},
		})
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				CompactionSummaryChunk: &acp.SessionUpdateCompactionSummaryChunk{
					SessionUpdate: "compaction_summary_chunk",
					CompactionId:  "cmp-1",
					Content:       acp.TextBlock("chunk-2"),
				},
			},
		})
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				CompactionUpdate: &acp.SessionCompactionUpdate{
					SessionUpdate: "compaction_update",
					CompactionId:  "cmp-1",
					Status:        acp.CompactionStatusCompleted,
					Summary:       acp.PatchSet([]acp.ContentBlock{acp.TextBlock("replaced sk-secret-compact-12345678")}),
				},
			},
		})
	case "compact-clear":
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				CompactionUpdate: &acp.SessionCompactionUpdate{
					SessionUpdate: "compaction_update",
					CompactionId:  "cmp-clr",
					Status:        acp.CompactionStatusInProgress,
					Summary:       acp.PatchSet([]acp.ContentBlock{acp.TextBlock("initial")}),
				},
			},
		})
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				CompactionUpdate: &acp.SessionCompactionUpdate{
					SessionUpdate: "compaction_update",
					CompactionId:  "cmp-clr",
					Status:        acp.CompactionStatusCompleted,
					Summary:       acp.PatchNull[[]acp.ContentBlock](),
				},
			},
		})
	case "compact-unknown":
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				CompactionUpdate: &acp.SessionCompactionUpdate{
					SessionUpdate: "compaction_update",
					CompactionId:  "cmp-unk",
					Status:        acp.CompactionStatus("_vendor_pending"),
				},
			},
		})
	case "compact-unclosed":
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				CompactionUpdate: &acp.SessionCompactionUpdate{
					SessionUpdate: "compaction_update",
					CompactionId:  "cmp-open",
					Status:        acp.CompactionStatusInProgress,
				},
			},
		})
	case "compact-cancel-wait":
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update: acp.SessionUpdate{
				CompactionUpdate: &acp.SessionCompactionUpdate{
					SessionUpdate: "compaction_update",
					CompactionId:  "cmp-wait",
					Status:        acp.CompactionStatusInProgress,
				},
			},
		})
		<-ctx.Done()
		return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
	case "compact-deny-writes":
		_, wErr := a.conn.WriteTextFile(ctx, acp.WriteTextFileRequest{
			SessionId: req.SessionId,
			Path:      "src/blocked.txt",
			Content:   "nope",
		})
		pResp, _ := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: req.SessionId,
			ToolCall: acp.ToolCallUpdate{
				ToolCallId: "tc-exec-1",
				Kind:       acp.PatchSet(acp.ToolKindExecute),
				Title:      acp.PatchSet("run shell"),
			},
			Options: []acp.PermissionOption{
				{OptionId: "allow", Kind: acp.PermissionOptionKindAllowOnce},
				{OptionId: "deny", Kind: acp.PermissionOptionKindRejectOnce},
			},
		})
		_, rErr := a.conn.ReadTextFile(ctx, acp.ReadTextFileRequest{
			SessionId: req.SessionId,
			Path:      "src/revoked.txt",
		})
		permID := ""
		if pResp.Outcome.Selected != nil {
			permID = string(pResp.Outcome.Selected.OptionId)
		}
		wMsg := ""
		if wErr != nil {
			wMsg = wErr.Error()
		}
		rMsg := ""
		if rErr != nil {
			rMsg = rErr.Error()
		}
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update:    acp.UpdateAgentMessageText(fmt.Sprintf("pid=%d write=%s perm=%s read=%s", os.Getpid(), wMsg, permID, rMsg)),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	case "pid":
		_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
			SessionId: req.SessionId,
			Update:    acp.UpdateAgentMessageText(fmt.Sprintf("pid=%d", os.Getpid())),
		})
		return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
	case "stop-refusal":
		return acp.PromptResponse{StopReason: acp.StopReasonRefusal}, nil
	case "stop-limit":
		return acp.PromptResponse{StopReason: acp.StopReasonMaxTokens}, nil
	case "stop-unknown":
		return acp.PromptResponse{StopReason: acp.StopReason("mystery")}, nil
	}
	_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: req.SessionId,
		Update:    acp.UpdateAgentMessageText(fmt.Sprintf("pid=%d", os.Getpid())),
	})
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}

func TestACPStopReasonSentinels(t *testing.T) {
	if err := acpPromptStopError(acp.StopReasonEndTurn); err != nil {
		t.Fatalf("end_turn should return nil, got %v", err)
	}
	if err := acpPromptStopError(acp.StopReasonRefusal); !errors.Is(err, ErrACPRefusal) {
		t.Fatalf("refusal should wrap ErrACPRefusal, got %v", err)
	}
	if err := acpPromptStopError(acp.StopReasonCancelled); !errors.Is(err, ErrACPCancelled) || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled should wrap ErrACPCancelled and context.Canceled, got %v", err)
	}
	if err := acpPromptStopError(acp.StopReasonMaxTokens); !errors.Is(err, ErrACPStoppedLimit) {
		t.Fatalf("max_tokens should wrap ErrACPStoppedLimit, got %v", err)
	}
	if err := acpPromptStopError(acp.StopReason("weird")); !errors.Is(err, ErrACPUnverifiable) || !errors.Is(err, errACPInvalidStopReason) {
		t.Fatalf("unknown stop reason should wrap ErrACPUnverifiable, got %v", err)
	}
}

func TestACPCompactionLifecycleAndDenyWritesSamePID(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-compaction")
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	defer pool.CloseAll(context.Background())

	dir := t.TempDir()
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "revoked.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	var deniedLogs []string
	var denyMu sync.Mutex
	guardCfg := &StrictGuardConfig{
		Mode:          workflow.GuardModeStrict,
		Platform:      "windows",
		TributaryID:   "trib-cmp",
		AttemptID:     "att-1",
		PolicyVersion: "strict-v1",
		RevocationCheck: func(capName, targetPath, _ string) bool {
			return capName == "read_file" && strings.Contains(targetPath, "revoked.txt")
		},
		OnDecision: func(rec workflow.GuardDecisionRecord) {
			if rec.Decision == workflow.GuardDecisionDeny {
				denyMu.Lock()
				deniedLogs = append(deniedLogs, rec.Operation+":"+rec.TargetPath)
				denyMu.Unlock()
			}
		},
	}
	prof := AgentProfile{
		ID:          "fake-compact",
		Protocol:    ProtocolACP,
		Driver:      "acp",
		Command:     exe,
		AuthEnvKeys: []string{"DFS_EXEC_TEST_CHILD"},
	}

	// 1. Complete compaction with patch replacement + secret redaction.
	res, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey:   "s-cmp",
		Role:         workflow.RoleBuilder,
		Profile:      prof,
		WorkDir:      dir,
		Permission:   PermWorktreeWrite,
		AllowedScope: []string{"src"},
		Guard:        guardCfg,
		Prompt:       "compact-ok",
	})
	if err != nil {
		t.Fatalf("compact-ok failed: %v", err)
	}
	if res.Compaction == nil || res.Compaction.CompactionID != "cmp-1" || res.Compaction.Status != workflow.CompactionStatusCompleted || res.Compaction.ClosedByHost {
		t.Fatalf("unexpected compaction event: %+v", res.Compaction)
	}
	if strings.Contains(res.Compaction.Summary, "sk-secret-compact-12345678") || !strings.Contains(res.Compaction.Summary, "[REDACTED]") {
		t.Fatalf("expected redacted replacement summary, got %q", res.Compaction.Summary)
	}
	pid1 := res.Text

	// 2. Patch null clears summary.
	resClr, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey:   "s-cmp",
		Role:         workflow.RoleBuilder,
		Profile:      prof,
		WorkDir:      dir,
		Permission:   PermWorktreeWrite,
		AllowedScope: []string{"src"},
		Guard:        guardCfg,
		Prompt:       "compact-clear",
	})
	if err != nil || resClr.Compaction == nil || resClr.Compaction.Summary != "" {
		t.Fatalf("expected cleared summary, got res=%+v err=%v", resClr.Compaction, err)
	}

	// 3. Unknown open-enum status preserved opaquely.
	resUnk, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey:   "s-cmp",
		Role:         workflow.RoleBuilder,
		Profile:      prof,
		WorkDir:      dir,
		Permission:   PermWorktreeWrite,
		AllowedScope: []string{"src"},
		Guard:        guardCfg,
		Prompt:       "compact-unknown",
	})
	if err != nil || resUnk.Compaction == nil || resUnk.Compaction.Status != "_vendor_pending" {
		t.Fatalf("expected opaque unknown status preserved, got res=%+v err=%v", resUnk.Compaction, err)
	}

	// 4. Unclosed in_progress marked ClosedByHost on end_turn.
	resOpen, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey:   "s-cmp",
		Role:         workflow.RoleBuilder,
		Profile:      prof,
		WorkDir:      dir,
		Permission:   PermWorktreeWrite,
		AllowedScope: []string{"src"},
		Guard:        guardCfg,
		Prompt:       "compact-unclosed",
	})
	if err != nil || resOpen.Compaction == nil || !resOpen.Compaction.ClosedByHost || resOpen.Compaction.Status != workflow.CompactionStatusInProgress {
		t.Fatalf("expected host-closed in_progress, got res=%+v err=%v", resOpen.Compaction, err)
	}

	// 5. DenyWrites blocks write & execute AND still denies revoked read, WITHOUT evicting the ACP process.
	resDeny, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey:   "s-cmp",
		Role:         workflow.RoleBuilder,
		Profile:      prof,
		WorkDir:      dir,
		Permission:   PermWorktreeWrite,
		AllowedScope: []string{"src"},
		Guard:        guardCfg,
		DenyWrites:   true,
		Prompt:       "compact-deny-writes",
	})
	if err != nil {
		t.Fatalf("compact-deny-writes failed: %v", err)
	}
	if !strings.Contains(resDeny.Text, pid1+" ") {
		t.Fatalf("DenyWrites must reuse same ACP PID (%s), got %q", pid1, resDeny.Text)
	}
	if !strings.Contains(resDeny.Text, "perm=deny") || !strings.Contains(resDeny.Text, "write denied") || !strings.Contains(resDeny.Text, "read denied") {
		t.Fatalf("expected write, execute, and revoked read all denied, got %q", resDeny.Text)
	}
	if _, statErr := os.Stat(filepath.Join(srcDir, "blocked.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("blocked.txt must not be created during DenyWrites turn")
	}
	if resDeny.DeniedRequests != 3 {
		t.Fatalf("expected DeniedRequests=3, got %d", resDeny.DeniedRequests)
	}
	denyMu.Lock()
	gotLogs := len(deniedLogs)
	denyMu.Unlock()
	if gotLogs < 3 {
		t.Fatalf("expected >=3 guard deny decision records, got %v", deniedLogs)
	}

	// 6. StopReasonCancelled closes unclosed in_progress as cancelled.
	ctxCancel, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
	defer cancel()
	resCancel, cancelErr := pool.Prompt(ctxCancel, SessionTurnRequest{
		SessionKey:   "s-cmp",
		Role:         workflow.RoleBuilder,
		Profile:      prof,
		WorkDir:      dir,
		Permission:   PermWorktreeWrite,
		AllowedScope: []string{"src"},
		Guard:        guardCfg,
		DenyWrites:   true,
		Prompt:       "compact-cancel-wait",
	})
	if cancelErr == nil || !errors.Is(cancelErr, context.DeadlineExceeded) {
		t.Fatalf("expected deadline cancel, got err=%v", cancelErr)
	}
	if resCancel.Compaction == nil || !resCancel.Compaction.ClosedByHost || resCancel.Compaction.Status != workflow.CompactionStatusCancelled {
		t.Fatalf("expected host-closed cancelled compaction, got %+v", resCancel.Compaction)
	}
}

func TestSessionPool_Turn1CtxCancelDoesNotKillPersistentProcess(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-compaction")
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	defer pool.CloseAll(context.Background())

	prof := AgentProfile{
		ID:          "fake-compact",
		Protocol:    ProtocolACP,
		Driver:      "acp",
		Command:     exe,
		AuthEnvKeys: []string{"DFS_EXEC_TEST_CHILD"},
	}
	workDir := t.TempDir()

	turn1Ctx, turn1Cancel := context.WithTimeout(t.Context(), 10*time.Second)
	r1, err := pool.Prompt(turn1Ctx, SessionTurnRequest{
		SessionKey: "s-life",
		Role:       workflow.RoleBuilder,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermWorktreeWrite,
		Prompt:     "pid",
	})
	if err != nil {
		turn1Cancel()
		t.Fatalf("turn1 failed: %v", err)
	}
	// Turn 1 结束后立即取消其超时上下文，不得误杀长驻 ACP 子进程。
	turn1Cancel()
	time.Sleep(80 * time.Millisecond)

	r2, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "s-life",
		Role:       workflow.RoleBuilder,
		Profile:    prof,
		WorkDir:    workDir,
		Permission: PermWorktreeWrite,
		Prompt:     "pid",
	})
	if err != nil {
		t.Fatalf("turn2 failed after turn1 ctx cancel: %v", err)
	}
	if r1.Text != r2.Text {
		t.Fatalf("expected persistent ACP process reused after turn1 cancel: pid1=%q pid2=%q", r1.Text, r2.Text)
	}
}
