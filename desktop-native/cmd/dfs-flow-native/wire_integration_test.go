package main

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type workbenchIntegrationBackend struct {
	*wireFakeBackend
	mu            sync.Mutex
	sideCalls     []app.SendSideChatMessageRequest
	quotaCalls    []app.ReadLocalQuotasRequest
	quotaOverview workflow.QuotaOverview
	graphReads    atomic.Int32
}

func (f *workbenchIntegrationBackend) ReadLocalQuotas(_ context.Context, req app.ReadLocalQuotasRequest) (workflow.QuotaOverview, error) {
	f.mu.Lock()
	f.quotaCalls = append(f.quotaCalls, req)
	ov := workflow.CloneQuotaOverview(f.quotaOverview)
	f.mu.Unlock()
	return ov, nil
}

func (f *workbenchIntegrationBackend) SendSideChatMessage(_ context.Context, req app.SendSideChatMessageRequest) (app.SendSideChatMessageResult, error) {
	f.mu.Lock()
	f.sideCalls = append(f.sideCalls, req)
	f.mu.Unlock()
	return app.SendSideChatMessageResult{
		SessionID:  req.SessionID,
		RuntimeKey: req.SessionID + ":btw",
		User:       app.SideChatMessage{ID: "su1", Sender: "user", Content: req.Message, Status: "completed"},
		Message:    app.SideChatMessage{ID: "sa1", Sender: "assistant", ProfileID: "codex-cli", Content: "只读旁聊结果", Status: "completed"},
	}, nil
}

func (f *workbenchIntegrationBackend) CancelSideChatTurn(string) bool { return true }
func (f *workbenchIntegrationBackend) ResetSideChat(context.Context, string) error {
	return nil
}

func (f *workbenchIntegrationBackend) ReadRepoGitGraph(context.Context, string, int) (app.GitGraphView, error) {
	f.graphReads.Add(1)
	return app.GitGraphView{Repo: "repo"}, nil
}

func TestWorkbenchIntegrationQuotaBTWInspectorAndDock(t *testing.T) {
	now := time.Now().UTC()
	fb := &workbenchIntegrationBackend{
		wireFakeBackend: newWireFakeBackend(),
		quotaOverview: workflow.QuotaOverview{
			UpdatedAt: now,
			Providers: []workflow.ProviderQuotaSnapshot{
				{
					Provider:    workflow.QuotaProviderCodex,
					DisplayName: "Codex",
					Status:      workflow.QuotaStatusOK,
					Source:      workflow.QuotaSourceLocalJSONL,
					Windows: []workflow.QuotaWindow{
						{ID: "primary", Label: "5h", WindowKind: workflow.QuotaWindow5h, RemainingPct: 68, ResetsAt: now.Add(time.Hour), Available: true},
					},
				},
			},
		},
	}

	st := views.NewUIState()
	var uiMu sync.Mutex
	post := func(fn func()) {
		uiMu.Lock()
		defer uiMu.Unlock()
		fn()
	}
	w := newRuntimeWiring(st, &closeGuard{}, post)
	w.initSideChatWiring(fb, nil)
	w.ctrl = controller.NewWorkbenchController(fb, w.callbacks(nil))
	defer w.close()

	var copied string
	w.copyTextFn = func(s string) { copied = s }

	repoDir := t.TempDir()
	st.SelectedRepo.Set(repoDir)
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s-int", Repo: repoDir, RepoName: "alpha", Title: "集成测试", ProfileID: "opencode-acp"},
		Messages: []app.SessionMessage{
			{ID: "m1", Sender: "assistant", ProfileID: "opencode-acp", Content: "主河道答复内容"},
		},
	})

	// 验证额度胶囊默认展示并在 HideSubscriptionQuotas=true 时隐藏。
	w.quota.LoadInitialAsync()
	waitWiring(t, &uiMu, "initial quota loaded", func() bool {
		return len(st.Quota.Overview.Peek().Providers) == 1
	})
	fb.mu.Lock()
	if len(fb.quotaCalls) != 1 || fb.quotaCalls[0].IncludeCLIProbe {
		fb.mu.Unlock()
		t.Fatalf("expected default quota probe IncludeCLIProbe=false, got %+v", fb.quotaCalls)
	}
	fb.mu.Unlock()

	sh := views.NewWorkbenchShell(st, w.actions())
	tt := ui.NewTester(sh.Render, 1280, 860)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("Codex 68%") {
		t.Fatalf("expected quota capsule visible in sidebar, got %v", tt.Texts())
	}
	w.applySettingsCallback(app.WorkbenchSettings{HideSubscriptionQuotas: true, EnableCLIQuotaProbe: false})
	tt.Frame()
	if tt.HasText("Codex 68%") {
		t.Fatalf("expected quota capsule hidden after HideSubscriptionQuotas=true")
	}

	// 验证 /btw 调起旁聊且不污染主草稿，也不误触发 ReadRepoGitGraph。
	handled, next := st.SideChat.HandleSlashCommand("s-int", "/btw 解释架构", w.actions().SideChatActions)
	if !handled || next != "" {
		t.Fatalf("expected /btw handled cleanly, got handled=%v next=%q", handled, next)
	}
	waitWiring(t, &uiMu, "side chat reply arrived", func() bool {
		return len(st.SideChat.SideMessages.Peek()["s-int"]) == 2
	})
	tt.Frame()
	if st.Inspector.TabID() != views.InspectorTabSideChat || st.Inspector.Collapsed.Peek() {
		t.Fatalf("expected side_chat inspector opened, tab=%q collapsed=%v", st.Inspector.TabID(), st.Inspector.Collapsed.Peek())
	}
	if !tt.HasText("只读旁聊结果") {
		t.Fatalf("expected side chat reply rendered in inspector, got %v", tt.Texts())
	}
	if st.DraftMain.Peek() != "" {
		t.Fatalf("expected DraftMain untouched, got %q", st.DraftMain.Peek())
	}
	if fb.graphReads.Load() != 0 {
		t.Fatalf("expected 0 ReadRepoGitGraph calls, got %d", fb.graphReads.Load())
	}

	// 验证整条消息「旁聊」按钮与 copyTextFn 延迟闭包。
	if err := tt.Click("旁聊:m1"); err != nil {
		t.Fatalf("click ask side chat on message failed: %v", err)
	}
	tt.Frame()
	if len(st.SideChat.SideQuotes.Peek()["s-int"]) != 1 {
		t.Fatalf("expected quote added from message m1")
	}
	w.sideChat.Actions.OnCopySideText("hello-copy", "已复制")
	if copied != "hello-copy" {
		t.Fatalf("expected lazy copyTextFn closure to forward text, got %q", copied)
	}
	if u, ow := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(ow) != 0 {
		t.Fatalf("reactivity leak in wired shell: untracked=%v owned=%v", u, ow)
	}
}

func TestChatMDOptionsDynamicStreamingCodeBlock(t *testing.T) {
	var previewed *controller.PreviewArtifact
	chatOpts := BuildChatMDOptions(markdown.Options{}, ChatMarkdownHooks{
		OnPreviewBlock: func(art controller.PreviewArtifact) {
			cp := art
			previewed = &cp
		},
	})
	src := ui.NewSignal("```mermaid\nflowchart TD\nA-->B\n")
	tt := ui.NewTester(func() {
		markdown.Stream(src.Get, func() bool { return false }, &chatOpts)
	}, 640, 400)
	defer tt.Close()
	tt.Frame()

	// 流式未闭合代码块不得展示「预览」按钮。
	if tt.HasText("预览") {
		t.Fatalf("streaming unclosed code block must not show preview button, got %v", tt.Texts())
	}

	// 闭合代码块（含换行结束围栏，并推进动画帧以完成默认平滑 Reveal）后，ui.Dynamic 必须响应 b.Open()/b.Code() 变化并出现「预览」按钮。
	src.Set("```mermaid\nflowchart TD\nA-->B\n```\n")
	tt.Advance(2 * time.Second)
	tt.Frame()
	if !tt.HasText("预览") {
		t.Fatalf("closed mermaid code block must reveal preview button, got %v", tt.Texts())
	}
	if err := tt.Click("预览代码块"); err != nil {
		t.Fatalf("click preview button failed: %v", err)
	}
	if previewed == nil || previewed.Kind != controller.ArtifactKindMermaid || !strings.Contains(previewed.Content, "A-->B") {
		t.Fatalf("unexpected previewed artifact: %+v", previewed)
	}
}
