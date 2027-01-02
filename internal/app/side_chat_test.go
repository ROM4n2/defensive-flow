package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestSideChatReadOnlyIsolationAndZeroMainPollution(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	var btwPrompt string
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if strings.HasSuffix(req.SessionKey, ":btw") {
			btwPrompt = req.Prompt
			if req.Permission != executor.PermReadOnly {
				t.Errorf("side chat permission = %q, want %q", req.Permission, executor.PermReadOnly)
			}
			if req.Role != workflow.RoleReviewer {
				t.Errorf("side chat role = %q, want %q", req.Role, workflow.RoleReviewer)
			}
			if req.PermissionPrompter != nil {
				t.Errorf("side chat PermissionPrompter must be nil")
			}
			if len(req.MCPServers) != 0 {
				t.Errorf("side chat MCPServers must be nil, got %d", len(req.MCPServers))
			}
			if req.OnControls != nil {
				t.Errorf("side chat OnControls must be nil")
			}
			if req.ResumeID != "" {
				t.Errorf("side chat ResumeID must be empty, got %q", req.ResumeID)
			}
			return executor.InvokeResult{Text: "旁聊回答", SessionID: "btw-remote-999"}, nil
		}
		return executor.InvokeResult{Text: "主河道回答", SessionID: "main-remote-111"}, nil
	})
	svc, sessDir := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	mainRes, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "主河道第一轮",
	})
	if err != nil {
		t.Fatalf("SendSessionMessage failed: %v", err)
	}
	if mainRes.View.Session.ProviderSessionID != "main-remote-111" {
		t.Fatalf("unexpected main ProviderSessionID: %q", mainRes.View.Session.ProviderSessionID)
	}

	rawSecret := strings.Join([]string{"sk", "1234567890abcdef123456"}, "-")
	var sideDeltas []SessionDeltaEvent
	btwRes, err := svc.SendSideChatMessage(t.Context(), SendSideChatMessageRequest{
		SessionID: created.Session.ID,
		Message:   "这里为什么用这个模式？",
		Quotes:    []SideChatQuote{{Label: "片段", Path: "a.go", StartLine: 1, EndLine: 3, Snippet: "token=" + rawSecret}},
		OnDelta:   func(ev SessionDeltaEvent) { sideDeltas = append(sideDeltas, ev) },
	})
	if err != nil {
		t.Fatalf("SendSideChatMessage failed: %v", err)
	}
	if btwRes.RuntimeKey != created.Session.ID+":btw" {
		t.Fatalf("unexpected runtime key: %q", btwRes.RuntimeKey)
	}
	if btwRes.ProviderSessionID != "btw-remote-999" {
		t.Fatalf("unexpected side chat ProviderSessionID: %q", btwRes.ProviderSessionID)
	}
	if !btwRes.ContextInjected {
		t.Fatal("expected ContextInjected=true on first side chat turn")
	}
	if strings.Contains(btwPrompt, rawSecret) {
		t.Fatalf("expected quote secret redacted in side chat prompt")
	}
	if len(sideDeltas) == 0 || sideDeltas[0].LaneID != "btw" {
		t.Fatalf("expected side deltas with LaneID=btw, got %+v", sideDeltas)
	}

	// 验证主会话元数据与磁盘消息历史零污染。
	reloaded, err := svc.InspectSession(created.Session.ID)
	if err != nil {
		t.Fatalf("InspectSession failed: %v", err)
	}
	if reloaded.Session.ProviderSessionID != "main-remote-111" {
		t.Fatalf("main ProviderSessionID polluted: %q", reloaded.Session.ProviderSessionID)
	}
	if len(reloaded.Messages) != len(mainRes.View.Messages) {
		t.Fatalf("main messages polluted: got %d want %d", len(reloaded.Messages), len(mainRes.View.Messages))
	}
	rawJSONL, err := os.ReadFile(filepath.Join(sessDir, created.Session.ID, sessionMessagesFileName))
	if err != nil {
		t.Fatalf("read messages jsonl: %v", err)
	}
	if strings.Contains(string(rawJSONL), "旁聊回答") || strings.Contains(string(rawJSONL), "这里为什么用这个模式") {
		t.Fatalf("side chat leaked into main messages.local.jsonl: %s", string(rawJSONL))
	}

	// 独立取消与重置只作用于 :btw 键。
	if !svc.CancelSideChatTurn(created.Session.ID) {
		t.Fatal("expected CancelSideChatTurn true")
	}
	if err := svc.ResetSideChat(t.Context(), created.Session.ID); err != nil {
		t.Fatalf("ResetSideChat failed: %v", err)
	}
	rt.mu.Lock()
	cancelled := append([]string(nil), rt.cancelled...)
	closed := append([]string(nil), rt.closed...)
	rt.mu.Unlock()
	if len(cancelled) != 1 || cancelled[0] != created.Session.ID+":btw" {
		t.Fatalf("unexpected cancelled keys: %v", cancelled)
	}
	if len(closed) != 1 || closed[0] != created.Session.ID+":btw" {
		t.Fatalf("unexpected closed keys: %v", closed)
	}
}

func TestSideChatFirstTurnContextAndProfileSwitchRebuild(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	var prompts []string
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		prompts = append(prompts, req.Prompt)
		return executor.InvokeResult{Text: "ok", SessionID: "btw-" + req.Profile.ID}, nil
	})
	svc, sessDir := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	targetDir := filepath.Join(sessDir, created.Session.ID)
	for i := range 12 {
		if err := appendSessionMessage(targetDir, SessionMessage{
			ID:      newMessageID(),
			Sender:  "user",
			Content: "历史消息-" + string(rune('A'+i)) + " " + strings.Repeat("x", 900),
		}); err != nil {
			t.Fatalf("append history: %v", err)
		}
	}

	// 首轮应注入最近 10 条（不含 A/B），且每条经截断与禁止派支流系统指令约束。
	r1, err := svc.SendSideChatMessage(t.Context(), SendSideChatMessageRequest{
		SessionID: created.Session.ID,
		Message:   "第一问",
	})
	if err != nil || !r1.ContextInjected {
		t.Fatalf("turn 1 failed: err=%v injected=%v", err, r1.ContextInjected)
	}
	p1 := prompts[0]
	for _, want := range []string{"禁止修改文件", "禁止派生支流", "dfs-branch", "历史消息-C", "历史消息-L"} {
		if !strings.Contains(p1, want) {
			t.Fatalf("first turn prompt missing %q", want)
		}
	}
	if strings.Contains(p1, "历史消息-A") || strings.Contains(p1, "历史消息-B") {
		t.Fatalf("expected only last 10 messages injected, got A/B in prompt")
	}

	// 第二轮同 Profile 不应重复注入历史摘要。
	r2, err := svc.SendSideChatMessage(t.Context(), SendSideChatMessageRequest{
		SessionID: created.Session.ID,
		Message:   "第二问",
	})
	if err != nil || r2.ContextInjected {
		t.Fatalf("turn 2 unexpected: err=%v injected=%v", err, r2.ContextInjected)
	}
	if strings.Contains(prompts[1], "历史消息-L") {
		t.Fatalf("turn 2 must not re-inject history summary")
	}

	// 切换 Profile 后应关闭旧 :btw 运行时并重新注入上下文摘要。
	r3, err := svc.SendSideChatMessage(t.Context(), SendSideChatMessageRequest{
		SessionID:       created.Session.ID,
		Message:         "换模型问",
		OverrideProfile: "codex-cli",
	})
	if err != nil || !r3.ContextInjected {
		t.Fatalf("turn 3 after profile switch unexpected: err=%v injected=%v", err, r3.ContextInjected)
	}
	if !strings.Contains(prompts[2], "历史消息-L") {
		t.Fatalf("expected context rebuilt after profile switch")
	}
	rt.mu.Lock()
	closed := append([]string(nil), rt.closed...)
	rt.mu.Unlock()
	if len(closed) != 1 || closed[0] != created.Session.ID+":btw" {
		t.Fatalf("expected old :btw session closed on profile switch, got %v", closed)
	}
}

func TestSideChatDetectsUnexpectedDirtyFiles(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if strings.HasSuffix(req.SessionKey, ":btw") {
			dirtyPath := filepath.Join(repo, "unexpected_side_write.txt")
			if err := os.WriteFile(dirtyPath, []byte("drift"), 0o644); err != nil {
				t.Errorf("write dirty file: %v", err)
			}
			return executor.InvokeResult{Text: "回答", SessionID: "btw-dirty"}, nil
		}
		return executor.InvokeResult{Text: "主回答", SessionID: "main-clean"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	mainRes, err := svc.SendSessionMessage(t.Context(), SendSessionMessageRequest{
		SessionID: created.Session.ID,
		Message:   "主河道提问",
	})
	if err != nil {
		t.Fatalf("SendSessionMessage failed: %v", err)
	}
	btwRes, err := svc.SendSideChatMessage(t.Context(), SendSideChatMessageRequest{
		SessionID: created.Session.ID,
		Message:   "旁聊触发意外改动",
	})
	if err != nil {
		t.Fatalf("SendSideChatMessage failed: %v", err)
	}
	if len(btwRes.Message.UnexpectedDirtyFiles) == 0 {
		t.Fatalf("expected UnexpectedDirtyFiles non-empty, got %+v", btwRes.Message.UnexpectedDirtyFiles)
	}
	var found bool
	for _, f := range btwRes.Message.UnexpectedDirtyFiles {
		if strings.Contains(f, "unexpected_side_write.txt") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected unexpected_side_write.txt in %v", btwRes.Message.UnexpectedDirtyFiles)
	}
	reloaded, err := svc.InspectSession(created.Session.ID)
	if err != nil {
		t.Fatalf("InspectSession failed: %v", err)
	}
	if len(reloaded.Messages) != len(mainRes.View.Messages) {
		t.Fatalf("main messages polluted: got %d want %d", len(reloaded.Messages), len(mainRes.View.Messages))
	}
}
