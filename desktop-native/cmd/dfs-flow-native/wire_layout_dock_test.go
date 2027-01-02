package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type dockFakeBackend struct {
	*wireFakeBackend
	mu          sync.Mutex
	savedLayout *workflow.WindowLayoutConfig
	graphReads  atomic.Int32
}

func (f *dockFakeBackend) ReadRepoGitGraph(context.Context, string, int) (app.GitGraphView, error) {
	f.graphReads.Add(1)
	return app.GitGraphView{Repo: "repo"}, nil
}

func (f *dockFakeBackend) UpdateSettings(req app.UpdateSettingsRequest) (app.WorkbenchSettings, error) {
	if req.WindowLayout != nil {
		cp := *req.WindowLayout
		f.mu.Lock()
		f.savedLayout = &cp
		f.mu.Unlock()
	}
	return app.WorkbenchSettings{}, nil
}

func TestWireTerminalDockPersistenceNoGraphAndPaneReuse(t *testing.T) {
	repoDir := t.TempDir()
	fb := &dockFakeBackend{wireFakeBackend: newWireFakeBackend()}
	st := views.NewUIState()
	var uiMu sync.Mutex
	post := func(fn func()) {
		uiMu.Lock()
		defer uiMu.Unlock()
		fn()
	}
	w := newRuntimeWiring(st, &closeGuard{}, post)
	w.ctrl = controller.NewWorkbenchController(fb, controller.ControllerCallbacks{Post: post})
	defer w.close()

	var spawned []*wireFakeTerminalPane
	w.newTermPaneFn = func(cfg terminalPaneConfig) (views.TerminalPane, error) {
		p := &wireFakeTerminalPane{cfg: cfg}
		spawned = append(spawned, p)
		return p, nil
	}

	uiMu.Lock()
	st.SelectedRepo.Set(repoDir)
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: repoDir, RepoName: "alpha"},
	})
	w.applyStartupLayout(workflow.WindowLayoutConfig{TerminalDock: workflow.TerminalDockRight})
	uiMu.Unlock()

	if st.Terminal.DockMode.Peek() != workflow.TerminalDockRight {
		t.Fatalf("expected startup TerminalDock=right, got %q", st.Terminal.DockMode.Peek())
	}

	// 新标签（side_chat/preview/terminal）严禁误触发 ReadRepoGitGraph。
	inspActs := w.inspectorActions()
	for _, tabID := range []string{views.InspectorTabSideChat, views.InspectorTabPreview, views.InspectorTabTerminal} {
		inspActs.OnChangeInspectorTab(tabID)
	}
	if got := fb.graphReads.Load(); got != 0 {
		t.Fatalf("expected zero ReadRepoGitGraph calls for non-graph tabs, got %d", got)
	}

	// 在右侧停靠位展开终端并切换至 bottom 再切回 right：绝不关闭或重建终端实例。
	termActs := w.terminalActions()
	st.Inspector.SetTabID(views.InspectorTabFiles)
	termActs.OnToggleTerminalDrawer()
	if len(spawned) != 1 || st.Inspector.TabID() != views.InspectorTabTerminal || st.Inspector.Collapsed.Peek() {
		t.Fatalf("expected right-docked terminal revealed, spawned=%d tab=%q collapsed=%v", len(spawned), st.Inspector.TabID(), st.Inspector.Collapsed.Peek())
	}
	tabID := st.Terminal.Tabs.Peek()[0].ID

	termActs.OnSetTerminalDock(workflow.TerminalDockBottom)
	waitWiring(t, &uiMu, "persist bottom dock", func() bool {
		fb.mu.Lock()
		defer fb.mu.Unlock()
		return fb.savedLayout != nil && fb.savedLayout.TerminalDock == workflow.TerminalDockBottom
	})
	if spawned[0].closed != 0 || len(spawned) != 1 {
		t.Fatalf("switching dock to bottom must reuse live pane, closed=%d spawned=%d", spawned[0].closed, len(spawned))
	}
	if st.Inspector.TabID() != views.InspectorTabFiles {
		t.Fatalf("expected inspector restored to files after docking bottom, got %q", st.Inspector.TabID())
	}

	termActs.OnSetTerminalDock(workflow.TerminalDockRight)
	waitWiring(t, &uiMu, "persist right dock", func() bool {
		fb.mu.Lock()
		defer fb.mu.Unlock()
		return fb.savedLayout != nil && fb.savedLayout.TerminalDock == workflow.TerminalDockRight
	})
	if spawned[0].closed != 0 || len(spawned) != 1 || st.Inspector.TabID() != views.InspectorTabTerminal {
		t.Fatalf("switching dock back to right must reuse live pane, closed=%d spawned=%d tab=%q", spawned[0].closed, len(spawned), st.Inspector.TabID())
	}

	// 再次切换抽屉隐藏右侧终端，并切回时复用；关闭最后一个标签切离 terminal。
	termActs.OnToggleTerminalDrawer()
	if !st.Terminal.Collapsed.Peek() || st.Inspector.TabID() != views.InspectorTabFiles {
		t.Fatalf("expected toggle off hides right terminal, collapsed=%v tab=%q", st.Terminal.Collapsed.Peek(), st.Inspector.TabID())
	}
	termActs.OnToggleTerminalDrawer()
	if st.Terminal.Collapsed.Peek() || st.Inspector.TabID() != views.InspectorTabTerminal || len(spawned) != 1 {
		t.Fatalf("expected toggle on re-reveals existing pane, collapsed=%v tab=%q spawned=%d", st.Terminal.Collapsed.Peek(), st.Inspector.TabID(), len(spawned))
	}
	termActs.OnCloseTerminalTab(tabID)
	if spawned[0].closed != 1 || st.Inspector.TabsState().TerminalVisible.Peek() || st.Inspector.TabID() != views.InspectorTabFiles {
		t.Fatalf("closing last tab must hide terminal tab and fallback to files, closed=%d visible=%v tab=%q", spawned[0].closed, st.Inspector.TabsState().TerminalVisible.Peek(), st.Inspector.TabID())
	}

	// 验证 mygoTerminalPane 单次聚焦标记消费语义（默认 false，不无条件抢焦）。
	p := &mygoTerminalPane{}
	if p.pendingFocus.Swap(false) {
		t.Fatal("new mygoTerminalPane must not steal focus before explicit request")
	}
	requestTerminalFocus(p)
	if !p.pendingFocus.Swap(false) {
		t.Fatal("expected pendingFocus=true after requestTerminalFocus")
	}
	if p.pendingFocus.Swap(false) {
		t.Fatal("expected pendingFocus cleared after single consumption")
	}
}
