package main

import (
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestDispatchPaletteNewCommands(t *testing.T) {
	fb := &workbenchIntegrationBackend{
		wireFakeBackend: newWireFakeBackend(),
		quotaOverview:   workflow.QuotaOverview{UpdatedAt: time.Now().UTC()},
	}
	st := views.NewUIState()
	var mu sync.Mutex
	var uiQueue []func()
	post := func(fn func()) {
		mu.Lock()
		uiQueue = append(uiQueue, fn)
		mu.Unlock()
	}
	drainUI := func() {
		for {
			mu.Lock()
			if len(uiQueue) == 0 {
				mu.Unlock()
				return
			}
			fn := uiQueue[0]
			uiQueue = uiQueue[1:]
			mu.Unlock()
			fn()
		}
	}
	w := newRuntimeWiring(st, &closeGuard{}, post)
	w.ctrl = controller.NewWorkbenchController(fb, w.callbacks(nil))
	w.quota = newQuotaRuntime(w, st.Quota)
	defer func() {
		w.close()
		drainUI()
	}()

	var copied string
	w.copyTextFn = func(s string) { copied = s }
	st.SelectedRepo.Set(t.TempDir())
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: st.SelectedRepo.Peek(), RepoName: "repo", Title: "旧标题"},
		Messages: []app.SessionMessage{
			{ID: "u1", Sender: "user", Content: "提问"},
			{ID: "a1", Sender: "assistant", Content: "助手回复内容"},
		},
	})

	// 1. side_chat.toggle 展开并切至旁聊标签，再调收起。
	w.dispatchPaletteCommand("side_chat.toggle")
	if st.Inspector.Collapsed.Peek() || st.Inspector.TabID() != views.InspectorTabSideChat {
		t.Fatalf("expected side_chat open, collapsed=%v tab=%q", st.Inspector.Collapsed.Peek(), st.Inspector.TabID())
	}
	w.dispatchPaletteCommand("side_chat.toggle")
	if !st.Inspector.Collapsed.Peek() {
		t.Fatalf("expected second side_chat.toggle to collapse inspector")
	}

	// 2. session.rename 打开重命名弹窗并预填标题。
	w.dispatchPaletteCommand("session.rename")
	if !st.Nav.RenameDialogOpen.Peek() || st.Nav.RenameTitle.Peek() != "旧标题" {
		t.Fatalf("unexpected rename dialog state: open=%v title=%q", st.Nav.RenameDialogOpen.Peek(), st.Nav.RenameTitle.Peek())
	}

	// 3. session.copy_last_reply 复制最新助手回复。
	w.dispatchPaletteCommand("session.copy_last_reply")
	if copied != "助手回复内容" {
		t.Fatalf("expected copied last reply, got %q", copied)
	}

	// 4. inspector.diff 展开右侧并切至 Diff。
	w.dispatchPaletteCommand("inspector.diff")
	if st.Inspector.Collapsed.Peek() || st.Inspector.TabID() != views.InspectorTabDiff {
		t.Fatalf("expected inspector diff open, collapsed=%v tab=%q", st.Inspector.Collapsed.Peek(), st.Inspector.TabID())
	}

	// 5. terminal.toggle 与 terminal.toggle_dock。
	w.dispatchPaletteCommand("terminal.toggle")
	if st.Terminal.Collapsed.Peek() {
		t.Fatalf("expected terminal toggled open")
	}
	w.dispatchPaletteCommand("terminal.toggle_dock")
	if workflow.NormalizeTerminalDock(st.Terminal.DockMode.Peek()) != workflow.TerminalDockRight {
		t.Fatalf("expected terminal dock switched to right, got %q", st.Terminal.DockMode.Peek())
	}
	w.dispatchPaletteCommand("terminal.toggle_dock")
	if workflow.NormalizeTerminalDock(st.Terminal.DockMode.Peek()) != workflow.TerminalDockBottom {
		t.Fatalf("expected terminal dock switched back to bottom, got %q", st.Terminal.DockMode.Peek())
	}

	// 6. quota.refresh 触发异步额度读取。
	w.dispatchPaletteCommand("quota.refresh")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainUI()
		fb.mu.Lock()
		n := len(fb.quotaCalls)
		fb.mu.Unlock()
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("expected quota.refresh to invoke ReadLocalQuotas")
}
