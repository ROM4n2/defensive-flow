package main

import (
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeInteractiveConn struct {
	closed atomic.Int32
}

func (c *fakeInteractiveConn) Read([]byte) (int, error)  { return 0, io.EOF }
func (c *fakeInteractiveConn) Write(p []byte) (int, error) { return len(p), nil }
func (c *fakeInteractiveConn) Resize(int, int) error     { return nil }
func (c *fakeInteractiveConn) Close() error              { c.closed.Add(1); return nil }

type interactiveWireBackend struct {
	wireFakeBackend
	conn      *fakeInteractiveConn
	takeCount atomic.Int32
	handCount atomic.Int32
	cancCount atomic.Int32
	subCh     chan workflow.InteractiveTerminalSnapshot
	unsubHit  atomic.Int32
}

func (b *interactiveWireBackend) AttachInteractiveViewer(string) (app.InteractiveViewerConn, workflow.InteractiveTerminalSnapshot, error) {
	return b.conn, workflow.InteractiveTerminalSnapshot{
		ID:          "it-1",
		TaskTitle:   "夹具终端",
		WorktreeDir: "wt/c2",
		PID:         4321,
		Phase:       workflow.InteractivePhaseAwaitingHuman,
		Owner:       workflow.TerminalOwnerAgent,
	}, nil
}

func (b *interactiveWireBackend) SubscribeInteractiveTerminal(string) (<-chan workflow.InteractiveTerminalSnapshot, func(), error) {
	return b.subCh, func() { b.unsubHit.Add(1) }, nil
}

func (b *interactiveWireBackend) TakeOverInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	b.takeCount.Add(1)
	return workflow.InteractiveTerminalSnapshot{
		ID:          "it-1",
		TaskTitle:   "夹具终端",
		WorktreeDir: "wt/c2",
		PID:         4321,
		Phase:       workflow.InteractivePhaseHumanActive,
		Owner:       workflow.TerminalOwnerHuman,
	}, nil
}

func (b *interactiveWireBackend) HandBackInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	b.handCount.Add(1)
	return workflow.InteractiveTerminalSnapshot{
		ID:          "it-1",
		TaskTitle:   "夹具终端",
		WorktreeDir: "wt/c2",
		PID:         4321,
		Phase:       workflow.InteractivePhaseResumedAgent,
		Owner:       workflow.TerminalOwnerAgent,
	}, nil
}

func (b *interactiveWireBackend) CancelInteractiveTerminal(string) (workflow.InteractiveTerminalSnapshot, error) {
	b.cancCount.Add(1)
	return workflow.InteractiveTerminalSnapshot{
		ID:          "it-1",
		TaskTitle:   "夹具终端",
		WorktreeDir: "wt/c2",
		PID:         4321,
		Phase:       workflow.InteractivePhaseCancelled,
		Owner:       workflow.TerminalOwnerAgent,
		Succeeded:   false,
	}, nil
}

func TestWireInteractiveTerminalAttachDetachAndActions(t *testing.T) {
	conn := &fakeInteractiveConn{}
	subCh := make(chan workflow.InteractiveTerminalSnapshot, 4)
	fb := &interactiveWireBackend{conn: conn, subCh: subCh}
	st := views.NewUIState()
	var uiMu sync.Mutex
	post := func(fn func()) {
		uiMu.Lock()
		defer uiMu.Unlock()
		fn()
	}
	w := newRuntimeWiring(st, &closeGuard{}, post)
	w.ctrl = controller.NewWorkbenchController(fb, controller.ControllerCallbacks{Post: post})
	var paneClosed atomic.Int32
	w.newConnTermPaneFn = func(c app.InteractiveViewerConn, _ func()) (views.TerminalPane, error) {
		return &closableConnPane{conn: c, closed: &paneClosed}, nil
	}

	w.attachInteractiveTerminalTab("it-1")
	uiMu.Lock()
	tabsLen := len(st.Terminal.Tabs.Peek())
	collapsed := st.Terminal.Collapsed.Peek()
	uiMu.Unlock()
	if tabsLen != 1 || collapsed {
		t.Fatalf("expected interactive tab opened, tabs=%d collapsed=%v", tabsLen, collapsed)
	}

	waitCond := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			uiMu.Lock()
			ok := cond()
			uiMu.Unlock()
			if ok {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", desc)
	}

	acts := w.terminalActions()
	acts.OnTakeOverInteractive("it-1")
	waitCond("human takeover synced", func() bool {
		tabs := st.Terminal.Tabs.Peek()
		return fb.takeCount.Load() == 1 && len(tabs) == 1 && tabs[0].Interactive != nil && tabs[0].Interactive.Owner == workflow.TerminalOwnerHuman
	})

	acts.OnHandBackInteractive("it-1")
	waitCond("handback synced", func() bool {
		tabs := st.Terminal.Tabs.Peek()
		return fb.handCount.Load() == 1 && len(tabs) == 1 && tabs[0].Interactive != nil && tabs[0].Interactive.Phase == workflow.InteractivePhaseResumedAgent
	})

	// 关闭 UI 标签仅解绑 viewer 与取消订阅，绝不触发 CancelInteractiveTerminal；
	// 即使 backend unsub 未关闭 subCh，stopCh 也须让订阅协程立即退出。
	acts.OnCloseTerminalTab("interactive:it-1")
	w.wg.Wait()
	close(subCh)
	if paneClosed.Load() != 1 || conn.closed.Load() != 1 || fb.unsubHit.Load() != 1 {
		t.Fatalf("expected pane/conn closed and unsubscribed: pane=%d conn=%d unsub=%d", paneClosed.Load(), conn.closed.Load(), fb.unsubHit.Load())
	}
	if fb.cancCount.Load() != 0 {
		t.Fatalf("closing UI tab must NOT cancel backend interactive process, got %d", fb.cancCount.Load())
	}
}

type closableConnPane struct {
	conn   app.InteractiveViewerConn
	closed *atomic.Int32
}

func (p *closableConnPane) Render()              {}
func (p *closableConnPane) SelectedText() string { return "" }
func (p *closableConnPane) ClearScreen()         {}
func (p *closableConnPane) Close() error {
	p.closed.Add(1)
	return p.conn.Close()
}
