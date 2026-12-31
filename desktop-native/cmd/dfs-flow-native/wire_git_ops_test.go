package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type gitOpsFakeBackend struct {
	*wireFakeBackend
	mu           sync.Mutex
	stageCalls   []string
	unstageCalls []string
	commitMsgs   []string
	savedLayout  *workflow.WindowLayoutConfig
	metaReqs     []app.UpdateSessionMetaRequest
	startCmds    [][]string
	wtReads      atomic.Int32
	conn         *fakeInteractiveConn
}

func (f *gitOpsFakeBackend) StageWorkingTreeFile(_ context.Context, req app.WorkingTreeFileActionRequest) error {
	f.mu.Lock()
	f.stageCalls = append(f.stageCalls, req.Path)
	f.mu.Unlock()
	return nil
}
func (f *gitOpsFakeBackend) UnstageWorkingTreeFile(_ context.Context, req app.WorkingTreeFileActionRequest) error {
	f.mu.Lock()
	f.unstageCalls = append(f.unstageCalls, req.Path)
	f.mu.Unlock()
	return nil
}
func (f *gitOpsFakeBackend) CommitStagedChanges(_ context.Context, req app.CommitWorkingTreeRequest) (app.CommitWorkingTreeResult, error) {
	f.mu.Lock()
	f.commitMsgs = append(f.commitMsgs, req.Message)
	f.mu.Unlock()
	return app.CommitWorkingTreeResult{SHA: "0123456789012345678901234567890123456789", Short: "0123456", Message: req.Message}, nil
}
func (f *gitOpsFakeBackend) ReadWorkingTreeDiff(context.Context, app.WorkingTreeDiffRequest) (app.WorkingTreeDiffResult, error) {
	f.wtReads.Add(1)
	return app.WorkingTreeDiffResult{Repo: "repo", Branch: "main"}, nil
}
func (f *gitOpsFakeBackend) UpdateSettings(req app.UpdateSettingsRequest) (app.WorkbenchSettings, error) {
	if req.WindowLayout != nil {
		cp := *req.WindowLayout
		f.mu.Lock()
		f.savedLayout = &cp
		f.mu.Unlock()
	}
	return app.WorkbenchSettings{}, nil
}
func (f *gitOpsFakeBackend) UpdateSessionMeta(req app.UpdateSessionMetaRequest) (app.SessionView, error) {
	f.mu.Lock()
	f.metaReqs = append(f.metaReqs, req)
	f.mu.Unlock()
	return app.SessionView{Session: app.SessionRecord{ID: req.SessionID, Repo: "repo"}}, nil
}
func (f *gitOpsFakeBackend) StartInteractiveCommand(_ context.Context, req app.StartInteractiveCommandRequest) (workflow.InteractiveTerminalSnapshot, error) {
	f.mu.Lock()
	f.startCmds = append(f.startCmds, req.Command)
	f.mu.Unlock()
	return workflow.InteractiveTerminalSnapshot{
		ID:          "it-b1",
		TaskTitle:   req.TaskTitle,
		WorktreeDir: req.WorktreeDir,
		Phase:       workflow.InteractivePhaseRunningAgent,
		Owner:       workflow.TerminalOwnerAgent,
	}, nil
}
func (f *gitOpsFakeBackend) AttachInteractiveViewer(string) (app.InteractiveViewerConn, workflow.InteractiveTerminalSnapshot, error) {
	return f.conn, workflow.InteractiveTerminalSnapshot{
		ID:          "it-b1",
		TaskTitle:   "gh auth",
		WorktreeDir: "repo",
		Phase:       workflow.InteractivePhaseRunningAgent,
		Owner:       workflow.TerminalOwnerAgent,
	}, nil
}
func (f *gitOpsFakeBackend) SubscribeInteractiveTerminal(string) (<-chan workflow.InteractiveTerminalSnapshot, func(), error) {
	ch := make(chan workflow.InteractiveTerminalSnapshot)
	return ch, func() {}, nil
}

func newGitOpsWiring(t *testing.T, fb *gitOpsFakeBackend) (*runtimeWiring, *views.UIState, *sync.Mutex) {
	t.Helper()
	st := views.NewUIState()
	var uiMu sync.Mutex
	post := func(fn func()) {
		uiMu.Lock()
		defer uiMu.Unlock()
		fn()
	}
	w := newRuntimeWiring(st, &closeGuard{}, post)
	w.ctrl = controller.NewWorkbenchController(fb, controller.ControllerCallbacks{Post: post})
	w.newConnTermPaneFn = func(c app.InteractiveViewerConn, _ func()) (views.TerminalPane, error) {
		var cnt atomic.Int32
		return &closableConnPane{conn: c, closed: &cnt}, nil
	}
	return w, st, &uiMu
}

func TestWireGitOpsFocusDebounceLayoutMetaAndInteractiveLaunch(t *testing.T) {
	fb := &gitOpsFakeBackend{wireFakeBackend: newWireFakeBackend(), conn: &fakeInteractiveConn{}}
	w, st, uiMu := newGitOpsWiring(t, fb)
	defer w.close()

	uiMu.Lock()
	st.SelectedRepo.Set("repo")
	st.ActiveSession.Set(&app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "repo"}})
	w.setTargetSession("s1")
	w.applyStartupLayout(workflow.WindowLayoutConfig{LeftCollapsed: true, SidebarWidth: 310, InspectorCollapsed: true})
	uiMu.Unlock()

	if !st.LeftCollapsed.Peek() || st.SidebarWidth.Peek() != 310 || !st.Inspector.Collapsed.Peek() {
		t.Fatalf("startup layout not applied: left=%v width=%v insp=%v", st.LeftCollapsed.Peek(), st.SidebarWidth.Peek(), st.Inspector.Collapsed.Peek())
	}

	gitActs := w.gitOpsActions()
	navActs := w.navigationActions()
	termActs := w.terminalActions()
	gitActs.OnStageFile("a.go")
	gitActs.OnUnstageFile("b.go")
	gitActs.OnCommitStaged("feat: p1")
	navActs.OnTogglePinSession("s1", true)
	termActs.OnStartInteractiveCommand("repo", `gh auth status`)
	waitWiring(t, uiMu, "git ops async actions", func() bool {
		fb.mu.Lock()
		defer fb.mu.Unlock()
		return len(fb.stageCalls) == 1 && len(fb.unstageCalls) == 1 && len(fb.commitMsgs) == 1 && len(fb.metaReqs) == 1 && len(st.Terminal.Tabs.Peek()) == 1 && fb.wtReads.Load() >= 3
	})

	// 聚焦刷新在 2s 冷却内只触发一次。
	before := fb.wtReads.Load()
	w.refreshActiveRepoOnFocus()
	w.refreshActiveRepoOnFocus()
	waitWiring(t, uiMu, "focus refresh read", func() bool {
		return fb.wtReads.Load() >= before+1
	})
	time.Sleep(20 * time.Millisecond)
	if delta := fb.wtReads.Load() - before; delta != 1 {
		t.Fatalf("expected focus refresh debounced to 1 read, got %d", delta)
	}

	// 布局持久化仅落盘一次且包含最后上下文。
	w.persistCurrentLayout()
	fb.mu.Lock()
	saved := fb.savedLayout
	fb.mu.Unlock()
	if saved == nil || saved.LastSessionID != "s1" || saved.LastRepo != "repo" || !saved.LeftCollapsed {
		t.Fatalf("unexpected saved layout: %+v", saved)
	}
}
