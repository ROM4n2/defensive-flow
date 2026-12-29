package executor

import (
	"context"
	"os"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeAudioACPAgent struct {
	audioCap bool
	conn     *acp.AgentSideConnection
}

func runFakeAudioACPAgent(audioCap bool) int {
	a := &fakeAudioACPAgent{audioCap: audioCap}
	conn := acp.NewAgentSideConnection(a, os.Stdout, os.Stdin)
	a.conn = conn
	<-conn.Done()
	return 0
}

func (a *fakeAudioACPAgent) Authenticate(context.Context, acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	return acp.AuthenticateResponse{}, nil
}
func (a *fakeAudioACPAgent) Logout(context.Context, acp.LogoutRequest) (acp.LogoutResponse, error) {
	return acp.LogoutResponse{}, nil
}
func (a *fakeAudioACPAgent) Cancel(context.Context, acp.CancelNotification) error { return nil }
func (a *fakeAudioACPAgent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}
func (a *fakeAudioACPAgent) DeleteSession(context.Context, acp.DeleteSessionRequest) (acp.DeleteSessionResponse, error) {
	return acp.DeleteSessionResponse{}, nil
}
func (a *fakeAudioACPAgent) ListSessions(context.Context, acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, nil
}
func (a *fakeAudioACPAgent) LoadSession(context.Context, acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	return acp.LoadSessionResponse{}, nil
}
func (a *fakeAudioACPAgent) ResumeSession(context.Context, acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	return acp.ResumeSessionResponse{}, nil
}
func (a *fakeAudioACPAgent) ExtMethod(context.Context, string, any) (any, error) { return nil, nil }
func (a *fakeAudioACPAgent) ExtNotification(context.Context, string, any) error  { return nil }

func (a *fakeAudioACPAgent) Initialize(context.Context, acp.InitializeRequest) (acp.InitializeResponse, error) {
	return acp.InitializeResponse{
		ProtocolVersion: acp.ProtocolVersionNumber,
		AgentCapabilities: acp.AgentCapabilities{
			PromptCapabilities: acp.PromptCapabilities{Audio: a.audioCap},
		},
		AgentInfo: &acp.Implementation{Name: "fake-audio", Version: "1.0.0"},
	}, nil
}

func (a *fakeAudioACPAgent) NewSession(context.Context, acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	return acp.NewSessionResponse{SessionId: "audio-sess-1"}, nil
}

func (a *fakeAudioACPAgent) SetSessionMode(context.Context, acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	return acp.SetSessionModeResponse{}, nil
}

func (a *fakeAudioACPAgent) SetSessionConfigOption(context.Context, acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	return acp.SetSessionConfigOptionResponse{}, nil
}

func (a *fakeAudioACPAgent) Prompt(ctx context.Context, req acp.PromptRequest) (acp.PromptResponse, error) {
	hasAudio := false
	for _, blk := range req.Prompt {
		if blk.Audio != nil && blk.Audio.MimeType == "audio/wav" && blk.Audio.Data != "" {
			hasAudio = true
		}
	}
	reply := "missing audio block"
	if hasAudio {
		reply = "帮我重构 diff_tab.go 的对比栏"
	}
	_ = a.conn.SessionUpdate(ctx, acp.SessionNotification{
		SessionId: req.SessionId,
		Update:    acp.UpdateAgentMessageText(reply),
	})
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
}

func TestACPAudioCapabilityAndIsolatedTranscribe(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pool := NewSessionPool(proc.NewOSRunner(), proc.NewOSStarter())
	defer pool.CloseAll(context.Background())

	okProf := AgentProfile{
		ID:       "agy-fake",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  exe,
		Env:      map[string]string{"DFS_EXEC_TEST_CHILD": "acp-audio-ok"},
		Roles:    []workflow.Role{workflow.RolePlanner},
	}
	offProf := AgentProfile{
		ID:       "codex-fake",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  exe,
		Env:      map[string]string{"DFS_EXEC_TEST_CHILD": "acp-audio-off"},
		Roles:    []workflow.Role{workflow.RolePlanner},
	}
	workDir := t.TempDir()

	// Audio capability propagates to SessionControlsSnapshot.
	snapOK, err := pool.EnsureSession(t.Context(), SessionTurnRequest{
		SessionKey: "s-ok",
		Role:       workflow.RolePlanner,
		Profile:    okProf,
		WorkDir:    workDir,
		Permission: PermNativeShell,
	}, nil)
	if err != nil {
		t.Fatalf("EnsureSession ok failed: %v", err)
	}
	if !snapOK.AudioInputSupported {
		t.Fatal("expected AudioInputSupported=true for audio-capable ACP agent")
	}
	beforeStatus := pool.Status("s-ok")

	text, err := pool.TranscribeAudio(t.Context(), SessionTurnRequest{
		SessionKey: "s-ok",
		Profile:    okProf,
		WorkDir:    workDir,
	}, []byte("RIFFxxxxWAVE"), "audio/wav", "zh")
	if err != nil {
		t.Fatalf("TranscribeAudio failed: %v", err)
	}
	if text != "帮我重构 diff_tab.go 的对比栏" {
		t.Fatalf("unexpected transcript: %q", text)
	}
	// Active conversation session turn counter must remain untouched.
	if after := pool.Status("s-ok"); after.Turns != beforeStatus.Turns || after.SessionID != beforeStatus.SessionID {
		t.Fatalf("TranscribeAudio mutated active session: before=%+v after=%+v", beforeStatus, after)
	}

	// Agent without audio capability reports false and fails closed.
	snapOff, err := pool.EnsureSession(t.Context(), SessionTurnRequest{
		SessionKey: "s-off",
		Role:       workflow.RolePlanner,
		Profile:    offProf,
		WorkDir:    workDir,
		Permission: PermNativeShell,
	}, nil)
	if err != nil {
		t.Fatalf("EnsureSession off failed: %v", err)
	}
	if snapOff.AudioInputSupported {
		t.Fatal("expected AudioInputSupported=false for non-audio ACP agent")
	}
	if _, err := pool.TranscribeAudio(t.Context(), SessionTurnRequest{
		SessionKey: "s-off",
		Profile:    offProf,
		WorkDir:    workDir,
	}, []byte("RIFFxxxxWAVE"), "audio/wav", "auto"); err == nil || !strings.Contains(err.Error(), "audio=false") {
		t.Fatalf("expected fail-closed error for non-audio ACP agent, got %v", err)
	}
}
