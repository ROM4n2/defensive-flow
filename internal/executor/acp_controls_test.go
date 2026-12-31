package executor

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeControlsACPAgent struct {
	mode string
	conn *acp.AgentSideConnection

	mu          sync.Mutex
	promptCount int
	activeModel string
	activeMode  string
}

func runFakeControlsACPAgent(mode string) int {
	a := &fakeControlsACPAgent{mode: mode, activeModel: "m-fast", activeMode: "build"}
	conn := acp.NewAgentSideConnection(a, os.Stdout, os.Stdin)
	a.conn = conn
	<-conn.Done()
	return 0
}

func (a *fakeControlsACPAgent) Authenticate(context.Context, acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	return acp.AuthenticateResponse{}, nil
}
func (a *fakeControlsACPAgent) Logout(context.Context, acp.LogoutRequest) (acp.LogoutResponse, error) {
	return acp.LogoutResponse{}, nil
}
func (a *fakeControlsACPAgent) Cancel(context.Context, acp.CancelNotification) error { return nil }
func (a *fakeControlsACPAgent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}
func (a *fakeControlsACPAgent) DeleteSession(context.Context, acp.DeleteSessionRequest) (acp.DeleteSessionResponse, error) {
	return acp.DeleteSessionResponse{}, nil
}
func (a *fakeControlsACPAgent) ListSessions(context.Context, acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, nil
}
func (a *fakeControlsACPAgent) LoadSession(context.Context, acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	return acp.LoadSessionResponse{}, nil
}
func (a *fakeControlsACPAgent) ResumeSession(context.Context, acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	return acp.ResumeSessionResponse{}, nil
}
func (a *fakeControlsACPAgent) ExtMethod(context.Context, string, any) (any, error) {
	return nil, nil
}
func (a *fakeControlsACPAgent) ExtNotification(context.Context, string, any) error { return nil }

func (a *fakeControlsACPAgent) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	return acp.InitializeResponse{
		ProtocolVersion: acp.ProtocolVersionNumber,
		AgentCapabilities: acp.AgentCapabilities{
			SessionCapabilities: acp.SessionCapabilities{Resume: &acp.SessionResumeCapabilities{}},
		},
		AgentInfo: &acp.Implementation{Name: "fake-ctrl", Version: "1.0.0"},
	}, nil
}

func (a *fakeControlsACPAgent) buildConfigOptionsLocked() []acp.SessionConfigOption {
	modelCat := acp.SessionConfigOptionCategory("model")
	modeCat := acp.SessionConfigOptionCategory("mode")
	models := acp.SessionConfigSelectOptionsUngrouped{
		{Value: "m-fast", Name: "Fast"},
		{Value: "m-pro", Name: "Pro"},
	}
	modes := acp.SessionConfigSelectOptionsUngrouped{
		{Value: "build", Name: "Build"},
		{Value: "plan", Name: "Plan"},
	}
	return []acp.SessionConfigOption{
		{Select: &acp.SessionConfigOptionSelect{Id: "model", Name: "Model", Category: &modelCat, Type: "select", CurrentValue: acp.SessionConfigValueId(a.activeModel), Options: acp.SessionConfigSelectOptions{Ungrouped: &models}}},
		{Select: &acp.SessionConfigOptionSelect{Id: "mode", Name: "Mode", Category: &modeCat, Type: "select", CurrentValue: acp.SessionConfigValueId(a.activeMode), Options: acp.SessionConfigSelectOptions{Ungrouped: &modes}}},
	}
}

func (a *fakeControlsACPAgent) NewSession(ctx context.Context, _ acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	sid := acp.SessionId("ctrl-sess-1")
	resp := acp.NewSessionResponse{SessionId: sid}
	if a.mode == "acp-controls-legacy" {
		resp.Modes = &acp.SessionModeState{
			CurrentModeId: "default",
			AvailableModes: []acp.SessionMode{
				{Id: "default", Name: "Default"},
				{Id: "plan", Name: "Plan"},
			},
		}
		a.mu.Lock()
		a.activeMode = "default"
		a.mu.Unlock()
	} else {
		a.mu.Lock()
		resp.ConfigOptions = a.buildConfigOptionsLocked()
		a.mu.Unlock()
	}
	go func() {
		time.Sleep(15 * time.Millisecond)
		hint := "query"
		nctx := context.Background()
		_ = a.conn.SessionUpdate(nctx, acp.SessionNotification{
			SessionId: sid,
			Update: acp.SessionUpdate{
				AvailableCommandsUpdate: &acp.SessionAvailableCommandsUpdate{
					SessionUpdate: "available_commands_update",
					AvailableCommands: []acp.AvailableCommand{
						{Name: "review", Description: "review diff", Input: &acp.AvailableCommandInput{Unstructured: &acp.UnstructuredCommandInput{Hint: hint}}},
						{Name: "/compact", Description: "compact history"},
					},
				},
			},
		})
		_ = a.conn.SessionUpdate(nctx, acp.SessionNotification{
			SessionId: sid,
			Update: acp.SessionUpdate{
				UsageUpdate: &acp.SessionUsageUpdate{
					SessionUpdate: "usage_update",
					Used:          1200,
					Size:          100000,
				},
			},
		})
	}()
	return resp, nil
}

func (a *fakeControlsACPAgent) SetSessionConfigOption(_ context.Context, req acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if req.ValueId != nil {
		switch string(req.ValueId.ConfigId) {
		case "model":
			a.activeModel = string(req.ValueId.Value)
		case "mode":
			a.activeMode = string(req.ValueId.Value)
		}
	}
	return acp.SetSessionConfigOptionResponse{ConfigOptions: a.buildConfigOptionsLocked()}, nil
}

func (a *fakeControlsACPAgent) SetSessionMode(_ context.Context, req acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	a.mu.Lock()
	a.activeMode = string(req.ModeId)
	a.mu.Unlock()
	return acp.SetSessionModeResponse{}, nil
}

func (a *fakeControlsACPAgent) Prompt(ctx context.Context, req acp.PromptRequest) (acp.PromptResponse, error) {
	a.mu.Lock()
	a.promptCount++
	n := a.promptCount
	a.mu.Unlock()
	_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: req.SessionId,
		Update: acp.SessionUpdate{
			UsageUpdate: &acp.SessionUsageUpdate{
				SessionUpdate: "usage_update",
				Used:          2500,
				Size:          100000,
			},
		},
	})
	_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: req.SessionId,
		Update: acp.SessionUpdate{
			AgentMessageChunk: &acp.SessionUpdateAgentMessageChunk{
				SessionUpdate: "agent_message_chunk",
				Content:       acp.TextBlock(fmt.Sprintf("turn-%d", n)),
			},
		},
	})
	cached := int64(320)
	thought := int64(180)
	return acp.PromptResponse{
		StopReason: acp.StopReasonEndTurn,
		Usage: &acp.Usage{
			InputTokens:      1500,
			OutputTokens:     420,
			CachedReadTokens: &cached,
			ThoughtTokens:    &thought,
			TotalTokens:      2420,
		},
	}, nil
}

func TestSessionPoolEnsureControlsAndSwitching(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-controls")
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	defer pool.CloseAll(context.Background())

	dir := t.TempDir()
	prof := AgentProfile{ID: "fake-ctrl", Protocol: ProtocolACP, Driver: "acp", Command: exe}

	var (
		mu       sync.Mutex
		gotCmds  int
		gotUsage int64
	)
	onCtrl := func(snap workflow.SessionControlsSnapshot) {
		mu.Lock()
		gotCmds = len(snap.Commands)
		if snap.Usage != nil {
			gotUsage = snap.Usage.Used
		}
		mu.Unlock()
	}

	req := SessionTurnRequest{
		SessionKey: "s-ctrl",
		Role:       workflow.RoleBuilder,
		Profile:    prof,
		WorkDir:    dir,
		Permission: PermWorktreeWrite,
	}
	snap, err := pool.EnsureSession(t.Context(), req, onCtrl)
	if err != nil {
		t.Fatalf("EnsureSession failed: %v", err)
	}
	if !snap.Connected || len(snap.ConfigOptions) != 2 {
		t.Fatalf("unexpected initial snap: %+v", snap)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ok := gotCmds == 2 && gotUsage == 1200
		mu.Unlock()
		if ok {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	cur, ok := pool.SessionControls("s-ctrl")
	if !ok || len(cur.Commands) != 2 || cur.Commands[0].InputHint != "query" || cur.Commands[1].Name != "compact" {
		t.Fatalf("expected 2 commands with trimmed slash & input hint, got %+v", cur.Commands)
	}
	if cur.Usage == nil || cur.Usage.Used != 1200 || cur.Usage.Size != 100000 {
		t.Fatalf("expected usage 1200/100000, got %+v", cur.Usage)
	}

	updated, err := pool.SetSessionConfigOption(t.Context(), "s-ctrl", "model", "m-pro")
	if err != nil {
		t.Fatalf("SetSessionConfigOption failed: %v", err)
	}
	if updated.ConfigOptions[0].CurrentValue != "m-pro" {
		t.Fatalf("expected model m-pro, got %+v", updated.ConfigOptions[0])
	}

	modeSnap, err := pool.SetSessionMode(t.Context(), "s-ctrl", "plan")
	if err != nil {
		t.Fatalf("SetSessionMode failed: %v", err)
	}
	if modeSnap.CurrentMode != "plan" || modeSnap.ConfigOptions[1].CurrentValue != "plan" {
		t.Fatalf("expected mode plan synced, got %+v", modeSnap)
	}

	// Verify UsageUpdate overwrites (does not sum) on Prompt and reuses same session.
	res, err := pool.Prompt(t.Context(), SessionTurnRequest{
		SessionKey: "s-ctrl",
		Role:       workflow.RoleBuilder,
		Profile:    prof,
		WorkDir:    dir,
		Permission: PermWorktreeWrite,
		Prompt:     "hi",
		OnControls: onCtrl,
	})
	if err != nil || res.SessionID != "ctrl-sess-1" {
		t.Fatalf("Prompt should reuse ctrl-sess-1, got sid=%q err=%v", res.SessionID, err)
	}
	after, _ := pool.SessionControls("s-ctrl")
	if after.Usage == nil || after.Usage.Used != 2500 {
		t.Fatalf("expected usage overwritten to 2500, got %+v", after.Usage)
	}
	if after.Telemetry == nil || after.Telemetry.Protocol != "acp" || after.Telemetry.Turns != 1 {
		t.Fatalf("expected telemetry initialized with acp & turns=1, got %+v", after.Telemetry)
	}
	if after.Telemetry.InputTokens != 1500 || after.Telemetry.OutputTokens != 420 ||
		after.Telemetry.CachedReadTokens != 320 || after.Telemetry.ThoughtTokens != 180 ||
		after.Telemetry.TotalTokens != 2420 {
		t.Fatalf("unexpected telemetry token counts: %+v", after.Telemetry)
	}
}

func TestSessionPoolEnsureBusyRejectsAndCLISkips(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-controls-legacy")
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	defer pool.CloseAll(context.Background())

	// CLI profile returns Connected=false with nil error.
	cliSnap, err := pool.EnsureSession(t.Context(), SessionTurnRequest{
		SessionKey: "s-cli",
		Profile:    AgentProfile{ID: "codex-cli", Protocol: ProtocolCLI, Driver: "codex", Command: "codex"},
		WorkDir:    t.TempDir(),
	}, nil)
	if err != nil || cliSnap.Connected {
		t.Fatalf("expected CLI skip, got snap=%+v err=%v", cliSnap, err)
	}

	// Legacy mode SetSessionMode works and turnMu busy returns error without blocking.
	req := SessionTurnRequest{
		SessionKey: "s-leg",
		Role:       workflow.RoleBuilder,
		Profile:    AgentProfile{ID: "fake-leg", Protocol: ProtocolACP, Driver: "acp", Command: exe},
		WorkDir:    t.TempDir(),
		Permission: PermWorktreeWrite,
	}
	snap, err := pool.EnsureSession(t.Context(), req, nil)
	if err != nil || len(snap.AvailableModes) != 2 {
		t.Fatalf("legacy EnsureSession failed: snap=%+v err=%v", snap, err)
	}
	updated, err := pool.SetSessionMode(t.Context(), "s-leg", "plan")
	if err != nil || updated.CurrentMode != "plan" {
		t.Fatalf("legacy SetSessionMode failed: snap=%+v err=%v", updated, err)
	}

	pool.mu.Lock()
	sess := pool.acp["s-leg"]
	pool.mu.Unlock()
	sess.turnMu.Lock()
	_, busyErr := pool.SetSessionMode(t.Context(), "s-leg", "default")
	sess.turnMu.Unlock()
	if busyErr == nil {
		t.Fatalf("expected busy error when turnMu is held")
	}
}

func TestSessionPoolConcurrentEnsureAndPromptSingleFlight(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "acp-controls")
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	defer pool.CloseAll(context.Background())

	dir := t.TempDir()
	prof := AgentProfile{ID: "fake-ctrl", Protocol: ProtocolACP, Driver: "acp", Command: exe}
	var wg sync.WaitGroup
	wg.Add(2)
	var err1, err2 error
	go func() {
		defer wg.Done()
		_, err1 = pool.EnsureSession(t.Context(), SessionTurnRequest{
			SessionKey: "s-sf", Role: workflow.RoleBuilder, Profile: prof, WorkDir: dir, Permission: PermWorktreeWrite,
		}, nil)
	}()
	go func() {
		defer wg.Done()
		_, err2 = pool.Prompt(t.Context(), SessionTurnRequest{
			SessionKey: "s-sf", Role: workflow.RoleBuilder, Profile: prof, WorkDir: dir, Permission: PermWorktreeWrite, Prompt: "go",
		})
	}()
	wg.Wait()
	if err1 != nil || err2 != nil {
		t.Fatalf("concurrent errors: err1=%v err2=%v", err1, err2)
	}
}

func TestACPClientRecordTurnTelemetrySplitAndDedup(t *testing.T) {
	c := &acpClient{}
	c.initControls("s-tel", "fake-acp", nil)
	c.controlsMu.Lock()
	c.controls.ConfigOptions = []workflow.SessionConfigOption{
		{ID: "model", Category: "model", CurrentValue: "claude-sonnet-4"},
	}
	c.controlsMu.Unlock()

	cached := int64(200)
	thought := int64(50)
	// 第 1 轮：上报完整用量（含缓存）
	c.recordTurnTelemetry(1200, 1, &acp.Usage{
		InputTokens:      1000,
		OutputTokens:     300,
		CachedReadTokens: &cached,
		ThoughtTokens:    &thought,
		TotalTokens:      1550,
	})
	// 同轮次重复回调：必须幂等，不可重复累加
	c.recordTurnTelemetry(9999, 1, &acp.Usage{
		InputTokens:  5000,
		OutputTokens: 5000,
		TotalTokens:  10000,
	})
	s1 := c.controlsSnapshot()
	if s1.Telemetry == nil || s1.Telemetry.Model != "claude-sonnet-4" || s1.Telemetry.Source != "acp_prompt_response" {
		t.Fatalf("unexpected turn 1 meta: %+v", s1.Telemetry)
	}
	if !s1.Telemetry.CacheReported || s1.Telemetry.CumulativeTotalTokens != 1550 || s1.Telemetry.CumulativeDurationMs != 1200 || s1.Telemetry.UsageTurns != 1 {
		t.Fatalf("duplicate turn 1 should not double-count: %+v", s1.Telemetry)
	}

	// 第 2 轮：无缓存字段上报，本轮 CacheReported=false 且不残留旧缓存值，累计正确叠加
	c.recordTurnTelemetry(800, 2, &acp.Usage{
		InputTokens:  400,
		OutputTokens: 100,
		TotalTokens:  500,
	})
	s2 := c.controlsSnapshot()
	if s2.Telemetry.CacheReported || s2.Telemetry.CachedReadTokens != 0 || s2.Telemetry.ThoughtTokens != 0 {
		t.Fatalf("turn 2 should clear unreported cache/thought fields: %+v", s2.Telemetry)
	}
	if s2.Telemetry.CumulativeInputTokens != 1400 || s2.Telemetry.CumulativeOutputTokens != 400 ||
		s2.Telemetry.CumulativeCachedReadTokens != 200 || s2.Telemetry.CumulativeThoughtTokens != 50 ||
		s2.Telemetry.CumulativeTotalTokens != 2050 || s2.Telemetry.CumulativeDurationMs != 2000 || s2.Telemetry.UsageTurns != 2 {
		t.Fatalf("unexpected cumulative totals after turn 2: %+v", s2.Telemetry)
	}

	// 第 3 轮：仅耗时无 usage（usage == nil）
	c.recordTurnTelemetry(500, 3, nil)
	s3 := c.controlsSnapshot()
	if s3.Telemetry.Source != "acp_timing_only" || s3.Telemetry.Turns != 3 || s3.Telemetry.UsageTurns != 2 {
		t.Fatalf("unexpected timing-only turn 3: %+v", s3.Telemetry)
	}
	if s3.Telemetry.InputTokens != 0 || s3.Telemetry.OutputTokens != 0 || s3.Telemetry.TotalTokens != 0 || s3.Telemetry.CacheReported {
		t.Fatalf("timing-only turn must zero per-turn tokens: %+v", s3.Telemetry)
	}
	if s3.Telemetry.CumulativeTotalTokens != 2050 || s3.Telemetry.CumulativeDurationMs != 2500 {
		t.Fatalf("timing-only turn must preserve cumulative totals and add duration: %+v", s3.Telemetry)
	}
}
