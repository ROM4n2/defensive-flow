package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type gatedCreateBackend struct {
	*wireFakeBackend
	createStarted chan struct{}
	createGate    chan struct{}
}

func (f *gatedCreateBackend) CreateSession(ctx context.Context, req app.CreateSessionRequest) (app.SessionView, error) {
	close(f.createStarted)
	<-f.createGate
	return f.wireFakeBackend.CreateSession(ctx, req)
}

func TestWireNewSessionRaceDoesNotCorruptTargetAndIsolatesCallbacks(t *testing.T) {
	base := newWireFakeBackend()
	base.sessions["sess-a"] = app.SessionView{Session: app.SessionRecord{ID: "sess-a", Repo: "D:/repo", RepoName: "repo", Title: "A", ProfileID: "claude-code"}}
	base.sessions["sess-b"] = app.SessionView{Session: app.SessionRecord{ID: "sess-b", Repo: "D:/repo", RepoName: "repo", Title: "B", ProfileID: "codex-cli"}}
	base.snapshots["sess-a"] = workflow.SessionSnapshot{SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: "sess-a", StateVersion: 1, MainPhase: workflow.PhaseIdle, Tributaries: []workflow.TributarySnapshot{}, PendingActions: []workflow.PendingAction{}}
	base.snapshots["sess-b"] = workflow.SessionSnapshot{SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: "sess-b", StateVersion: 2, MainPhase: workflow.PhaseIdle, Tributaries: []workflow.TributarySnapshot{}, PendingActions: []workflow.PendingAction{}}
	base.nextCreateID = "sess-c"
	fb := &gatedCreateBackend{
		wireFakeBackend: base,
		createStarted:   make(chan struct{}),
		createGate:      make(chan struct{}),
	}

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
	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	w.ctrl = controller.NewWorkbenchController(fb, w.callbacks(nil))
	defer w.close()
	acts := w.actions()

	// Start OnNewSession (reserves seq=1), block inside CreateSession.
	acts.OnNewSession("D:/repo", "hi")
	<-fb.createStarted

	// While CreateSession is pending, user explicitly switches to Session B (seq=2, target=sess-b).
	acts.OnSelectSession("sess-b")
	waitCond(t, func() bool {
		drain()
		cur := st.ActiveSession.Peek()
		return cur != nil && cur.Session.ID == "sess-b"
	})

	// Release CreateSession returning sess-c; targetSessionID MUST remain sess-b.
	close(fb.createGate)
	waitCond(t, func() bool {
		drain()
		return !st.CreatingSession.Peek()
	})
	drain()
	if got := w.targetSession(); got != "sess-b" {
		t.Fatalf("targetSession corrupted by stale OnNewSession: got %q want %q", got, "sess-b")
	}
	if cur := st.ActiveSession.Peek(); cur == nil || cur.Session.ID != "sess-b" {
		t.Fatalf("ActiveSession corrupted by stale OnNewSession: %+v", cur)
	}

	// Verify OnSessionUpdated and OnTributaryUpdated isolate stale/empty SessionID.
	cb := w.callbacks(nil)
	cb.OnSessionUpdated(app.SessionView{Session: app.SessionRecord{ID: "sess-c", Title: "WRONG"}})
	if cur := st.ActiveSession.Peek(); cur.Session.ID != "sess-b" {
		t.Fatalf("OnSessionUpdated leaked sess-c into sess-b: %+v", cur)
	}
	cb.OnTributaryUpdated(app.TributaryView{Tributary: app.TributaryRecord{ID: "t-empty", SessionID: "", Title: "EMPTY"}})
	cb.OnTributaryUpdated(app.TributaryView{Tributary: app.TributaryRecord{ID: "t-c", SessionID: "sess-c", Title: "C"}})
	if len(st.TributaryViews.Peek()) != 0 {
		t.Fatalf("expected empty/other-session tributary updates ignored, got %+v", st.TributaryViews.Peek())
	}
	cb.OnTributaryUpdated(app.TributaryView{Tributary: app.TributaryRecord{ID: "t-b", SessionID: "sess-b", Title: "B"}})
	if _, ok := st.TributaryViews.Peek()["t-b"]; !ok {
		t.Fatal("expected sess-b tributary update applied")
	}

	// Deleting unrelated sess-a while sess-b is active must NOT clear sess-b.
	acts.OnDeleteSession("sess-a")
	time.Sleep(20 * time.Millisecond)
	drain()
	if got := w.targetSession(); got != "sess-b" {
		t.Fatalf("deleting sess-a cleared targetSession sess-b: got %q", got)
	}
	if cur := st.ActiveSession.Peek(); cur == nil || cur.Session.ID != "sess-b" {
		t.Fatalf("deleting sess-a cleared ActiveSession sess-b: %+v", cur)
	}
}
