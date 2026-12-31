package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

type fakeACPForkRuntime struct {
	executor.SessionRuntime
	sessions []workflow.RemoteACPSession
	listErr  error
	forkID   string
	forkErr  error
	forkedOf string
}

func (f *fakeACPForkRuntime) Status(key string) executor.SessionStatus {
	return executor.SessionStatus{SessionKey: key, State: executor.SessionIdle}
}

func (f *fakeACPForkRuntime) ListACPSessions(context.Context, executor.AgentProfile, string) ([]workflow.RemoteACPSession, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.sessions, nil
}

func (f *fakeACPForkRuntime) ForkACPSession(_ context.Context, _ string, req executor.SessionTurnRequest) (string, error) {
	f.forkedOf = req.ResumeID
	if f.forkErr != nil {
		return "", f.forkErr
	}
	return f.forkID, nil
}

type stubForkWorkspaceMgr struct {
	workspace.Manager
	inspectRes workspace.RepoHead
}

func (m *stubForkWorkspaceMgr) InspectRepo(context.Context, string) (workspace.RepoHead, error) {
	return m.inspectRes, nil
}

func TestForkSessionNativeAndSummaryFallback(t *testing.T) {
	repo := t.TempDir()
	now := time.Now().UTC()
	rt := &fakeACPForkRuntime{forkID: "remote-fork-2"}
	ws := &stubForkWorkspaceMgr{inspectRes: workspace.RepoHead{Root: repo, Branch: "main", Clean: true}}
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: filepath.Join(t.TempDir(), "sessions"),
		Workspaces:  ws,
		Sessions:    rt,
		IndexStore:  NewFileRunIndexStore(filepath.Join(t.TempDir(), "index.json")),
		AgentStore:  NewFileAgentConfigStore(filepath.Join(t.TempDir(), "agents.json")),
		DiagLog:     NewFileDiagLogStore(filepath.Join(t.TempDir(), "diag.jsonl")),
	})
	_ = svc.profiles.Register(executor.AgentProfile{
		ID: "acp-coord", Label: "ACP Coord", Protocol: executor.ProtocolACP, Driver: "acp", Command: "acp-coord",
		Roles: []workflow.Role{workflow.RolePlanner},
	})

	sess, err := svc.CreateSession(context.Background(), CreateSessionRequest{Repo: repo, Title: "Main Chat", ProfileID: "acp-coord"})
	if err != nil {
		t.Fatal(err)
	}
	sDir, _ := svc.sessionDirPath(sess.Session.ID)
	sess.Session.ProviderSessionID = "remote-src-1"
	if err := saveSessionRecord(sDir, sess.Session); err != nil {
		t.Fatal(err)
	}
	m1 := SessionMessage{ID: "msg-1", Sender: "user", Content: "first question", CreatedAt: now}
	m2 := SessionMessage{ID: "msg-2", Sender: "assistant", Content: "first answer", Status: "completed", CreatedAt: now}
	m3 := SessionMessage{ID: "msg-3", Sender: "user", Content: "second question", CreatedAt: now}
	for _, m := range []SessionMessage{m1, m2, m3} {
		if err := appendSessionMessage(sDir, m); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Fork at latest -> ACP native fork.
	native, err := svc.ForkSession(context.Background(), ForkSessionRequest{SessionID: sess.Session.ID})
	if err != nil {
		t.Fatalf("native ForkSession failed: %v", err)
	}
	if native.ForkMode != workflow.ForkModeACPNative || native.View.Session.ProviderSessionID != "remote-fork-2" {
		t.Fatalf("expected acp_native fork, got mode=%s pid=%s reason=%s", native.ForkMode, native.View.Session.ProviderSessionID, native.FallbackReason)
	}
	if len(native.View.Messages) != 3 || rt.forkedOf != "remote-src-1" {
		t.Fatalf("unexpected native fork msgs=%d forkedOf=%q", len(native.View.Messages), rt.forkedOf)
	}
	if native.View.Session.ParentSessionID != sess.Session.ID {
		t.Fatalf("expected parent=%s got %s", sess.Session.ID, native.View.Session.ParentSessionID)
	}

	// 2. Fork at historical middle message -> summary fallback with sliced history.
	mid, err := svc.ForkSession(context.Background(), ForkSessionRequest{SessionID: sess.Session.ID, UpToMessageID: "msg-2", Title: "Mid Branch"})
	if err != nil {
		t.Fatalf("mid ForkSession failed: %v", err)
	}
	if mid.ForkMode != workflow.ForkModeSummaryFallback || mid.View.Session.ProviderSessionID != "" {
		t.Fatalf("expected summary_fallback for mid fork, got mode=%s pid=%s", mid.ForkMode, mid.View.Session.ProviderSessionID)
	}
	if len(mid.View.Messages) != 3 || mid.View.Messages[1].ID != "msg-2" || !strings.Contains(mid.View.Messages[2].Content, "分叉") {
		t.Fatalf("unexpected mid fork messages: %+v", mid.View.Messages)
	}

	// 3. Fork at latest when ACP reports unsupported -> graceful fallback.
	rt.forkErr = executor.ErrACPForkUnsupported
	fb, err := svc.ForkSession(context.Background(), ForkSessionRequest{SessionID: sess.Session.ID})
	if err != nil {
		t.Fatalf("fallback ForkSession failed: %v", err)
	}
	if fb.ForkMode != workflow.ForkModeSummaryFallback || !strings.Contains(fb.FallbackReason, "session/fork") {
		t.Fatalf("unexpected fallback result: %+v", fb)
	}
}

func TestListAndAttachRemoteACPSessions(t *testing.T) {
	repo := t.TempDir()
	rt := &fakeACPForkRuntime{
		sessions: []workflow.RemoteACPSession{{SessionID: "rem-42", Cwd: repo, Title: "Remote Debug"}},
	}
	ws := &stubForkWorkspaceMgr{inspectRes: workspace.RepoHead{Root: repo, Branch: "main", Clean: true}}
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: filepath.Join(t.TempDir(), "sessions"),
		Workspaces:  ws,
		Sessions:    rt,
		IndexStore:  NewFileRunIndexStore(filepath.Join(t.TempDir(), "index.json")),
		AgentStore:  NewFileAgentConfigStore(filepath.Join(t.TempDir(), "agents.json")),
		DiagLog:     NewFileDiagLogStore(filepath.Join(t.TempDir(), "diag.jsonl")),
	})
	_ = svc.profiles.Register(executor.AgentProfile{
		ID: "acp-coord", Label: "ACP Coord", Protocol: executor.ProtocolACP, Driver: "acp", Command: "acp-coord",
		Roles: []workflow.Role{workflow.RolePlanner},
	})

	listed, err := svc.ListRemoteACPSessions(context.Background(), ListRemoteACPSessionsRequest{Repo: repo, ProfileID: "acp-coord"})
	if err != nil {
		t.Fatal(err)
	}
	if !listed.Supported || len(listed.Sessions) != 1 || listed.Sessions[0].SessionID != "rem-42" {
		t.Fatalf("unexpected listed result: %+v", listed)
	}

	rt.listErr = executor.ErrACPListUnsupported
	unsup, err := svc.ListRemoteACPSessions(context.Background(), ListRemoteACPSessionsRequest{Repo: repo, ProfileID: "acp-coord"})
	if err != nil || unsup.Supported {
		t.Fatalf("expected unsupported graceful result, got err=%v res=%+v", err, unsup)
	}

	attached, err := svc.AttachRemoteACPSession(context.Background(), AttachRemoteACPSessionRequest{
		Repo: repo, ProfileID: "acp-coord", RemoteSessionID: "rem-42", Title: "Remote Debug",
	})
	if err != nil {
		t.Fatal(err)
	}
	if attached.Session.ProviderSessionID != "rem-42" || attached.Session.Title != "Remote Debug" {
		t.Fatalf("unexpected attached session: %+v", attached.Session)
	}
}
