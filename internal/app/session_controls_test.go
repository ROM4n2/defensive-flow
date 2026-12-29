package app

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func initControlsTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
		{"commit", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	return dir
}

type fakeControlsSessionRT struct {
	ensureCalls int
	lastReq     executor.SessionTurnRequest
	onCtrl      func(workflow.SessionControlsSnapshot)
	snap        workflow.SessionControlsSnapshot
}

func (f *fakeControlsSessionRT) Prompt(context.Context, executor.SessionTurnRequest) (executor.InvokeResult, error) {
	return executor.InvokeResult{Text: "ok"}, nil
}
func (f *fakeControlsSessionRT) Cancel(string) bool                  { return false }
func (f *fakeControlsSessionRT) Close(context.Context, string) error { return nil }
func (f *fakeControlsSessionRT) CloseAll(context.Context)            {}
func (f *fakeControlsSessionRT) Status(key string) executor.SessionStatus {
	return executor.SessionStatus{SessionKey: key, State: executor.SessionIdle}
}

func (f *fakeControlsSessionRT) EnsureSession(_ context.Context, req executor.SessionTurnRequest, onControls func(workflow.SessionControlsSnapshot)) (workflow.SessionControlsSnapshot, error) {
	f.ensureCalls++
	f.lastReq = req
	f.onCtrl = onControls
	f.snap = workflow.SessionControlsSnapshot{
		SessionKey: req.SessionKey,
		ProfileID:  req.Profile.ID,
		Connected:  true,
		Commands: []workflow.SlashCommand{
			{Name: "review", Description: "review diff", Source: "agent"},
		},
		ConfigOptions: []workflow.SessionConfigOption{
			{
				ID:           "model",
				Name:         "Model",
				Category:     "model",
				CurrentValue: "m-1",
				Options: []workflow.ConfigOptionChoice{
					{Value: "m-1", Name: "Model 1"},
					{Value: "m-2", Name: "Model 2"},
				},
			},
		},
	}
	return workflow.CloneSessionControls(f.snap), nil
}

func (f *fakeControlsSessionRT) SessionControls(key string) (workflow.SessionControlsSnapshot, bool) {
	if !f.snap.Connected || f.snap.SessionKey != key {
		return workflow.SessionControlsSnapshot{}, false
	}
	return workflow.CloneSessionControls(f.snap), true
}

func (f *fakeControlsSessionRT) SetSessionConfigOption(_ context.Context, _ string, configID, value string) (workflow.SessionControlsSnapshot, error) {
	for i := range f.snap.ConfigOptions {
		if f.snap.ConfigOptions[i].ID == configID {
			f.snap.ConfigOptions[i].CurrentValue = value
		}
	}
	if f.onCtrl != nil {
		f.onCtrl(workflow.CloneSessionControls(f.snap))
	}
	return workflow.CloneSessionControls(f.snap), nil
}

func (f *fakeControlsSessionRT) SetSessionMode(_ context.Context, _ string, modeID string) (workflow.SessionControlsSnapshot, error) {
	f.snap.CurrentMode = modeID
	if f.onCtrl != nil {
		f.onCtrl(workflow.CloneSessionControls(f.snap))
	}
	return workflow.CloneSessionControls(f.snap), nil
}

func TestWarmSubscribeAndSwitchSessionControls(t *testing.T) {
	repo := initControlsTestRepo(t)
	rt := &fakeControlsSessionRT{}
	reg := executor.NewProfileRegistry(executor.AgentProfile{
		ID:       "acp-test",
		Label:    "ACP Test",
		Protocol: executor.ProtocolACP,
		Driver:   "acp",
		Command:  "fake",
		Roles:    []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder},
	})
	svc := NewServiceWithDeps(Dependencies{
		Sessions:    rt,
		Profiles:    reg,
		SessionsDir: t.TempDir(),
		IndexStore:  NewFileRunIndexStore(t.TempDir() + "/idx.json"),
		AgentStore:  NewFileAgentConfigStore(t.TempDir() + "/agents.json"),
	})
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "acp-test"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	ch, unsub := svc.SubscribeSessionControls(created.Session.ID, "main")
	defer unsub()

	warmed, err := svc.WarmSessionControls(t.Context(), created.Session.ID, "main", "")
	if err != nil {
		t.Fatalf("WarmSessionControls failed: %v", err)
	}
	if !warmed.Connected || len(warmed.Commands) != 1 || rt.lastReq.SessionKey != created.Session.ID || rt.lastReq.Permission != executor.PermNativeShell || len(rt.lastReq.MCPServers) != 1 {
		t.Fatalf("unexpected warmed snapshot or request: snap=%+v req=%+v", warmed, rt.lastReq)
	}
	select {
	case got := <-ch:
		if !got.Connected || got.LaneID != "main" {
			t.Fatalf("unexpected subscribed event: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for warmed snapshot")
	}

	updated, err := svc.SetSessionConfigOption(t.Context(), created.Session.ID, "main", "model", "m-2")
	if err != nil || updated.ConfigOptions[0].CurrentValue != "m-2" {
		t.Fatalf("SetSessionConfigOption failed: snap=%+v err=%v", updated, err)
	}
	modeSnap, err := svc.SetSessionMode(t.Context(), created.Session.ID, "main", "plan")
	if err != nil || modeSnap.CurrentMode != "plan" {
		t.Fatalf("SetSessionMode failed: snap=%+v err=%v", modeSnap, err)
	}
	cached := svc.GetSessionControls(created.Session.ID, "main")
	if cached.CurrentMode != "plan" || cached.ConfigOptions[0].CurrentValue != "m-2" {
		t.Fatalf("cached snapshot mismatch: %+v", cached)
	}
}
