package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
)

type fakeSessionRuntime struct {
	mu          sync.Mutex
	prompts     []executor.SessionTurnRequest
	cancelled   []string
	closed      []string
	closedAll   int
	statusByKey map[string]executor.SessionStatus
	handler     func(ctx context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error)
}

func newFakeSessionRuntime(handler func(context.Context, executor.SessionTurnRequest) (executor.InvokeResult, error)) *fakeSessionRuntime {
	return &fakeSessionRuntime{
		statusByKey: make(map[string]executor.SessionStatus),
		handler:     handler,
	}
}

func (f *fakeSessionRuntime) Prompt(ctx context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
	f.mu.Lock()
	f.prompts = append(f.prompts, req)
	f.mu.Unlock()
	res, err := f.handler(ctx, req)
	f.mu.Lock()
	st := f.statusByKey[req.SessionKey]
	st.SessionKey = req.SessionKey
	st.State = executor.SessionIdle
	st.ProfileID = req.Profile.ID
	if res.SessionID != "" {
		st.SessionID = res.SessionID
	}
	if err == nil {
		st.Turns++
	}
	f.statusByKey[req.SessionKey] = st
	f.mu.Unlock()
	return res, err
}

func (f *fakeSessionRuntime) Cancel(key string) bool {
	f.mu.Lock()
	f.cancelled = append(f.cancelled, key)
	f.mu.Unlock()
	return true
}

func (f *fakeSessionRuntime) Close(_ context.Context, key string) error {
	f.mu.Lock()
	f.closed = append(f.closed, key)
	delete(f.statusByKey, key)
	f.mu.Unlock()
	return nil
}

func (f *fakeSessionRuntime) CloseAll(context.Context) {
	f.mu.Lock()
	f.closedAll++
	f.statusByKey = make(map[string]executor.SessionStatus)
	f.mu.Unlock()
}

func (f *fakeSessionRuntime) Status(key string) executor.SessionStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.statusByKey[key]; ok {
		return st
	}
	return executor.SessionStatus{SessionKey: key, State: executor.SessionClosed}
}

func newSessionTestService(t *testing.T, rt executor.SessionRuntime) (*Service, string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	sessDir := filepath.Join(base, "sessions")
	svc := NewServiceWithDeps(Dependencies{
		Sessions:    rt,
		SessionsDir: sessDir,
	})
	return svc, sessDir
}

func TestSessionCreateMultiTurnPersistAndReload(t *testing.T) {
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if req.OnEvent != nil {
			req.OnEvent(executor.StreamEvent{Kind: executor.StreamThinking, Title: "推理", Detail: "先分析仓库"})
			req.OnEvent(executor.StreamEvent{Kind: executor.StreamToolCall, Title: "read README.md", Summary: "read", Status: "completed"})
			req.OnEvent(executor.StreamEvent{Kind: executor.StreamTextDelta, Title: "输出", Detail: "你好，这是回复"})
		}
		return executor.InvokeResult{Text: "你好，这是回复", SessionID: "acp-sess-1"}, nil
	})
	svc, _ := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if created.Session.Title != defaultSessionTitle || created.Session.MessageCount != 0 {
		t.Fatalf("unexpected initial session: %+v", created.Session)
	}

	var deltas []SessionDeltaEvent
	res1, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "介绍一下项目",
		OnDelta:   func(ev SessionDeltaEvent) { deltas = append(deltas, ev) },
	})
	if err != nil {
		t.Fatalf("turn 1 failed: %v", err)
	}
	if res1.Message.Status != "completed" || res1.Message.Thinking != "先分析仓库" || len(res1.Message.Tools) != 1 {
		t.Fatalf("unexpected turn 1 message: %+v", res1.Message)
	}
	if res1.View.Session.Title != "介绍一下项目" || res1.View.Session.ProviderSessionID != "acp-sess-1" {
		t.Fatalf("unexpected updated session record: %+v", res1.View.Session)
	}
	if len(deltas) < 4 {
		t.Fatalf("expected streaming deltas (thinking/tool/text/done), got %+v", deltas)
	}

	// 第二轮应复用活跃会话，直接发送原始用户消息（不重复注入系统前缀）。
	if _, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "继续看目录结构",
	}); err != nil {
		t.Fatalf("turn 2 failed: %v", err)
	}
	if got := rt.prompts[1].Prompt; got != "继续看目录结构" {
		t.Fatalf("expected raw follow-up prompt on live session, got %q", got)
	}

	reloaded, err := svc.InspectSession(created.Session.ID)
	if err != nil {
		t.Fatalf("InspectSession failed: %v", err)
	}
	if reloaded.Session.MessageCount != 4 || len(reloaded.Messages) != 4 {
		t.Fatalf("expected 4 persisted messages, got count=%d len=%d", reloaded.Session.MessageCount, len(reloaded.Messages))
	}
}

func TestSessionProfileSwitchPreservesHistory(t *testing.T) {
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		return executor.InvokeResult{Text: "reply-from-" + req.Profile.ID, SessionID: "sid-" + req.Profile.ID}, nil
	})
	svc, _ := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "第一轮问题",
	}); err != nil {
		t.Fatal(err)
	}
	res2, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID:       created.Session.ID,
		Message:         "换 codex 继续聊",
		OverrideProfile: "codex-cli",
	})
	if err != nil {
		t.Fatalf("profile switch turn failed: %v", err)
	}
	if res2.View.Session.ProfileID != "codex-cli" || res2.View.Session.ProviderSessionID != "sid-codex-cli" {
		t.Fatalf("expected switched profile metadata, got %+v", res2.View.Session)
	}
	if !strings.Contains(rt.prompts[1].Prompt, "第一轮问题") {
		t.Fatalf("expected prior conversation context passed on profile switch, got %q", rt.prompts[1].Prompt)
	}
	if rt.prompts[1].ResumeID != "" {
		t.Fatalf("expected empty ResumeID when switching profile, got %q", rt.prompts[1].ResumeID)
	}
}

func TestSessionCancelledTurnPersistsPartialAndStaysValid(t *testing.T) {
	repo, _, _ := makeRepoFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	rt := newFakeSessionRuntime(func(turnCtx context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if req.OnEvent != nil {
			req.OnEvent(executor.StreamEvent{Kind: executor.StreamTextDelta, Detail: "partial answer"})
		}
		cancel()
		return executor.InvokeResult{Text: "partial answer"}, turnCtx.Err()
	})
	svc, _ := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.SendSessionMessage(ctx, SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "长回答",
	})
	if err != nil {
		t.Fatalf("cancelled turn should persist partial cleanly without hard error, got: %v", err)
	}
	if res.Message.Status != "cancelled" || res.Message.Content != "partial answer" {
		t.Fatalf("unexpected cancelled message: %+v", res.Message)
	}
	reloaded, err := svc.InspectSession(created.Session.ID)
	if err != nil || len(reloaded.Messages) != 2 {
		t.Fatalf("expected 2 valid messages after cancel, err=%v len=%d", err, len(reloaded.Messages))
	}
}

func TestSessionDeleteClosesRuntimeAndRemovesDir(t *testing.T) {
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
		return executor.InvokeResult{Text: "ok"}, nil
	})
	svc, sessDir := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSession(t.Context(), created.Session.ID); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	if len(rt.closed) != 1 || rt.closed[0] != created.Session.ID {
		t.Fatalf("expected runtime Close called for %s, got %+v", created.Session.ID, rt.closed)
	}
	if _, err := os.Stat(filepath.Join(sessDir, created.Session.ID)); !os.IsNotExist(err) {
		t.Fatalf("expected session directory removed, err=%v", err)
	}
}
