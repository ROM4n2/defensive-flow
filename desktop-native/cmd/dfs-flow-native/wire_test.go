package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

type wireFakeBackend struct {
	mu           sync.Mutex
	sessions     map[string]app.SessionView
	snapshots    map[string]workflow.SessionSnapshot
	deltaChans   map[string]chan workflow.StateDeltaEvent
	sendGate     map[string]chan struct{}
	sendStarted  chan string
	startTribErr error
	nextCreateID string
	inspectDelay time.Duration
	removeCalls  atomic.Int32
}

func newWireFakeBackend() *wireFakeBackend {
	return &wireFakeBackend{
		sessions:    make(map[string]app.SessionView),
		snapshots:   make(map[string]workflow.SessionSnapshot),
		deltaChans:  make(map[string]chan workflow.StateDeltaEvent),
		sendGate:    make(map[string]chan struct{}),
		sendStarted: make(chan string, 4),
	}
}

func (f *wireFakeBackend) ListProjects(context.Context, string) (app.ListProjectsResult, error) {
	return app.ListProjectsResult{}, nil
}
func (f *wireFakeBackend) AddProject(_ context.Context, p string) (app.ProjectInfo, error) {
	return app.ProjectInfo{Repo: p, Name: "repo"}, nil
}
func (f *wireFakeBackend) RemoveProject(string) (app.WorkbenchSettings, error) {
	f.removeCalls.Add(1)
	return app.WorkbenchSettings{}, nil
}
func (f *wireFakeBackend) InspectProject(_ context.Context, p string) (app.ProjectInfo, error) {
	if f.inspectDelay > 0 {
		time.Sleep(f.inspectDelay)
	}
	return app.ProjectInfo{Repo: p, Name: p, Clean: true}, nil
}
func (f *wireFakeBackend) GetSettings() (app.WorkbenchSettings, error) {
	return app.WorkbenchSettings{}, nil
}
func (f *wireFakeBackend) ProbeAgents(context.Context) []app.AgentAvailability { return nil }
func (f *wireFakeBackend) CreateSession(_ context.Context, req app.CreateSessionRequest) (app.SessionView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextCreateID
	if id == "" {
		id = "sess-c"
	}
	v := app.SessionView{Session: app.SessionRecord{ID: id, Repo: req.Repo, RepoName: "repo", Title: "会话 C", ProfileID: "claude-code"}}
	f.sessions[id] = v
	f.snapshots[id] = workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: id, StateVersion: 1,
		MainPhase: workflow.PhaseIdle, Tributaries: []workflow.TributarySnapshot{}, PendingActions: []workflow.PendingAction{},
	}
	return v, nil
}
func (f *wireFakeBackend) ListSessions(string) (app.ListSessionsResult, error) {
	return app.ListSessionsResult{}, nil
}
func (f *wireFakeBackend) InspectSession(id string) (app.SessionView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.sessions[id]
	if !ok {
		return app.SessionView{}, errors.New("not found")
	}
	return v, nil
}
func (f *wireFakeBackend) SendSessionMessage(_ context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
	f.sendStarted <- req.SessionID
	f.mu.Lock()
	g := f.sendGate[req.SessionID]
	f.mu.Unlock()
	if g != nil {
		<-g
	}
	return app.SendSessionMessageResult{}, nil
}
func (f *wireFakeBackend) CancelSessionTurn(string) bool           { return false }
func (f *wireFakeBackend) DeleteSession(context.Context, string) error { return nil }
func (f *wireFakeBackend) CloseSessions(context.Context)           {}
func (f *wireFakeBackend) InspectDFSStatus(context.Context, string) (app.DFSRepoStatus, error) {
	return app.DFSRepoStatus{}, nil
}
func (f *wireFakeBackend) RunDFSCommand(context.Context, app.RunDFSCommandRequest) (app.DFSCommandResult, error) {
	return app.DFSCommandResult{}, nil
}
func (f *wireFakeBackend) PreviewDFSToml(context.Context, string) (app.PreviewDFSTomlResult, error) {
	return app.PreviewDFSTomlResult{}, nil
}
func (f *wireFakeBackend) WriteDFSToml(context.Context, app.WriteDFSTomlRequest) (app.DFSRepoStatus, error) {
	return app.DFSRepoStatus{}, nil
}
func (f *wireFakeBackend) ListInteractiveTerminals() []workflow.InteractiveTerminalSnapshot {
	return nil
}
func (f *wireFakeBackend) InspectInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *wireFakeBackend) TakeOverInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *wireFakeBackend) HandBackInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *wireFakeBackend) CancelInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	return workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *wireFakeBackend) AttachInteractiveViewer(string) (app.InteractiveViewerConn, workflow.InteractiveTerminalSnapshot, error) {
	return nil, workflow.InteractiveTerminalSnapshot{}, nil
}
func (f *wireFakeBackend) SubscribeInteractiveTerminal(string) (<-chan workflow.InteractiveTerminalSnapshot, func(), error) {
	return nil, func() {}, nil
}
func (f *wireFakeBackend) StartTributary(context.Context, app.StartTributaryRequest) (app.StartTributaryResult, error) {
	if f.startTribErr != nil {
		return app.StartTributaryResult{}, f.startTribErr
	}
	return app.StartTributaryResult{}, nil
}
func (f *wireFakeBackend) InspectTributary(string, string) (app.TributaryView, error) {
	return app.TributaryView{}, nil
}
func (f *wireFakeBackend) SendTributaryMessage(context.Context, app.SendTributaryMessageRequest) (app.SendTributaryMessageResult, error) {
	return app.SendTributaryMessageResult{}, nil
}
func (f *wireFakeBackend) CancelTributaryTurn(string, string) bool { return false }
func (f *wireFakeBackend) RunTributaryVerify(context.Context, app.RunTributaryVerifyRequest) (app.RunTributaryVerifyResult, error) {
	return app.RunTributaryVerifyResult{}, nil
}
func (f *wireFakeBackend) AbsorbTributaryToMain(string, string) (app.AbsorbTributaryResult, error) {
	return app.AbsorbTributaryResult{}, nil
}
func (f *wireFakeBackend) UpdateBranchProposalStatus(string, string, string, string, string) (app.SessionView, error) {
	return app.SessionView{}, nil
}
func (f *wireFakeBackend) GetSessionSnapshot(_ context.Context, id string) (workflow.SessionSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return workflow.CloneSnapshot(f.snapshots[id]), nil
}
func (f *wireFakeBackend) SubscribeStateEvents(id string) (<-chan workflow.StateDeltaEvent, func()) {
	f.mu.Lock()
	ch := f.deltaChans[id]
	if ch == nil {
		ch = make(chan workflow.StateDeltaEvent, 8)
		f.deltaChans[id] = ch
	}
	f.mu.Unlock()
	return ch, func() {}
}
func (f *wireFakeBackend) OpenWorktreeTerminal(context.Context, app.OpenTerminalRequest) (app.TerminalLaunchResult, error) {
	return app.TerminalLaunchResult{}, nil
}

func waitCond(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestWireSessionSwitchingIsolationAndBranchRestore(t *testing.T) {
	fb := newWireFakeBackend()
	fb.sessions["sess-a"] = app.SessionView{Session: app.SessionRecord{ID: "sess-a", Repo: "D:/repo", RepoName: "repo", Title: "会话 A", ProfileID: "claude-code"}}
	fb.sessions["sess-b"] = app.SessionView{Session: app.SessionRecord{ID: "sess-b", Repo: "D:/repo", RepoName: "repo", Title: "会话 B", ProfileID: "codex-cli"}}
	fb.snapshots["sess-a"] = workflow.SessionSnapshot{SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: "sess-a", StateVersion: 1, MainPhase: workflow.PhaseIdle, Tributaries: []workflow.TributarySnapshot{}, PendingActions: []workflow.PendingAction{}}
	fb.snapshots["sess-b"] = workflow.SessionSnapshot{SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: "sess-b", StateVersion: 2, MainPhase: workflow.PhaseIdle, Tributaries: []workflow.TributarySnapshot{}, PendingActions: []workflow.PendingAction{}}
	gateA := make(chan struct{})
	fb.sendGate["sess-a"] = gateA
	fb.startTribErr = errors.New("worktree failed")

	// Serialize UI updates onto a mutex-guarded queue drained on the test thread.
	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) {
		qMu.Lock()
		queue = append(queue, fn)
		qMu.Unlock()
	}
	drain := func() {
		for {
			qMu.Lock()
			if len(queue) == 0 {
				qMu.Unlock()
				return
			}
			fns := queue
			queue = nil
			qMu.Unlock()
			for _, fn := range fns {
				fn()
			}
		}
	}

	st := views.NewUIState()
	guard := &closeGuard{}
	w := newRuntimeWiring(st, guard, postUI)
	w.ctrl = controller.NewWorkbenchController(fb, w.callbacks(nil))
	defer w.close()
	acts := w.actions()

	// Select Session A, start a blocking send on A.
	acts.OnSelectSession("sess-a")
	waitCond(t, func() bool {
		drain()
		cur := st.ActiveSession.Peek()
		return cur != nil && cur.Session.ID == "sess-a"
	})
	acts.OnSendMain("来自 A 的消息", "")
	<-fb.sendStarted

	// Switch to Session B while A is still sending.
	acts.OnSelectSession("sess-b")
	waitCond(t, func() bool {
		drain()
		cur := st.ActiveSession.Peek()
		return cur != nil && cur.Session.ID == "sess-b" && st.Snapshot.Peek().SessionID == "sess-b"
	})
	// A's optimistic bubble and sending lock must NOT leak into B.
	if st.OptimisticMain.Peek()["sess-b"] != "" || st.MainSending.Peek()["sess-b"] {
		t.Fatalf("session A send state leaked into B: sending=%v opt=%v", st.MainSending.Peek(), st.OptimisticMain.Peek())
	}
	// Stale snapshot/session callbacks for A must be ignored.
	cb := w.callbacks(nil)
	cb.OnSnapshot(workflow.SessionSnapshot{SessionID: "sess-a", StateVersion: 99})
	if st.Snapshot.Peek().SessionID != "sess-b" {
		t.Fatalf("stale snapshot from A overwrote B: %+v", st.Snapshot.Peek())
	}
	// Create Session C while B is active.
	fb.nextCreateID = "sess-c"
	acts.OnNewSession("D:/repo", "")
	waitCond(t, func() bool {
		drain()
		cur := st.ActiveSession.Peek()
		return cur != nil && cur.Session.ID == "sess-c"
	})
	close(gateA)

	// StartTributary failure restores drawer draft and reopens drawer.
	acts.OnStartTributary("失败支流", "保留这段描述", "codex-cli")
	waitCond(t, func() bool {
		drain()
		return st.ShowBranchDrawer.Peek() && st.BranchBrief.Peek() == "保留这段描述" && st.BranchTitle.Peek() == "失败支流"
	})

	// Concurrent OnRemoveProject background goroutines + main-thread OnSelectProject must be race-free.
	var rwg sync.WaitGroup
	for range 10 {
		rwg.Add(1)
		go func() {
			defer rwg.Done()
			acts.OnRemoveProject("D:/repo-old")
		}()
		acts.OnSelectProject("D:/repo-new")
		drain()
	}
	rwg.Wait()
	drain()
}

func TestCloseGuardEscapeReopensAndConfirmRunsOnce(t *testing.T) {
	var active atomic.Bool
	active.Store(true)
	var cancelCalls, closeCalls, quitCalls atomic.Int32
	st := views.NewUIState()
	guard := &closeGuard{
		hasActive:      active.Load,
		openConfirm:    func() { st.CloseConfirmOpen.Set(true) },
		cancelAndClose: func(time.Duration) bool { cancelCalls.Add(1); return true },
		closeResources: func() { closeCalls.Add(1) },
		quit:           func() { quitCalls.Add(1) },
	}
	sh := views.NewWorkbenchShell(st, views.Actions{
		OnCancelClose:  guard.cancelWait,
		OnConfirmClose: func() { guard.confirmAbortAndClose(100 * time.Millisecond) },
	})
	tt := ui.NewTester(sh.Render, 1024, 720)
	defer tt.Close()
	tt.Frame()

	// Trigger close -> dialog opens -> press Escape -> dialog closes AND guard unlocks.
	if guard.handleCloseRequest(nil) {
		t.Fatal("expected close prevented with active step")
	}
	tt.Frame()
	if !st.CloseConfirmOpen.Peek() {
		t.Fatal("expected CloseConfirmOpen true")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.CloseConfirmOpen.Peek() {
		t.Fatal("expected Escape to close AlertDialog")
	}

	// Second close attempt MUST reopen the dialog (no deadlock).
	if guard.handleCloseRequest(nil) {
		t.Fatal("expected second close still prevented with active step")
	}
	tt.Frame()
	if !st.CloseConfirmOpen.Peek() {
		t.Fatal("expected close confirm dialog to reopen after Escape dismissal")
	}

	// Confirm abort twice -> cleanup & quit run strictly once.
	guard.confirmAbortAndClose(100 * time.Millisecond)
	guard.confirmAbortAndClose(100 * time.Millisecond)
	if cancelCalls.Load() != 1 || closeCalls.Load() != 1 || quitCalls.Load() != 1 {
		t.Fatalf("expected cancel/close/quit=1/1/1, got %d/%d/%d", cancelCalls.Load(), closeCalls.Load(), quitCalls.Load())
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
