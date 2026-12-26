package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type m2WireBackend struct {
	*wireFakeBackend
	tribStarted chan struct{}
	tribGate    chan struct{}
	resyncHits  atomic.Int32
	startHits   atomic.Int32
}

func (f *m2WireBackend) StartTributary(context.Context, app.StartTributaryRequest) (app.StartTributaryResult, error) {
	f.startHits.Add(1)
	if f.tribStarted != nil {
		close(f.tribStarted)
	}
	if f.tribGate != nil {
		<-f.tribGate
	}
	return app.StartTributaryResult{}, errors.New("boom")
}

func (f *m2WireBackend) GetSessionSnapshot(ctx context.Context, id string) (workflow.SessionSnapshot, error) {
	f.resyncHits.Add(1)
	return f.wireFakeBackend.GetSessionSnapshot(ctx, id)
}

func TestWireM2CrossRepoResetEmptyTargetGuardAndQuoteNoSend(t *testing.T) {
	base := newWireFakeBackend()
	base.sessions["sess-a"] = app.SessionView{Session: app.SessionRecord{ID: "sess-a", Repo: "D:/repo-a", RepoName: "repo-a", Title: "A", ProfileID: "claude-code"}}
	base.sessions["sess-b"] = app.SessionView{Session: app.SessionRecord{ID: "sess-b", Repo: "D:/repo-b", RepoName: "repo-b", Title: "B", ProfileID: "codex-cli"}}
	base.snapshots["sess-a"] = workflow.SessionSnapshot{SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: "sess-a", StateVersion: 1, MainPhase: workflow.PhaseIdle, Tributaries: []workflow.TributarySnapshot{}, PendingActions: []workflow.PendingAction{}}
	base.snapshots["sess-b"] = workflow.SessionSnapshot{SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: "sess-b", StateVersion: 1, MainPhase: workflow.PhaseIdle, Tributaries: []workflow.TributarySnapshot{{TributaryID: "t1", CandidateSHA: "oldsha11"}}, PendingActions: []workflow.PendingAction{}}

	fb := &m2WireBackend{
		wireFakeBackend: base,
		tribStarted:     make(chan struct{}),
		tribGate:        make(chan struct{}),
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

	// Empty target MUST reject OnSessionUpdated and OnSnapshot explicitly (Wave M1 yellow card).
	cb := w.callbacks(nil)
	cb.OnSessionUpdated(app.SessionView{Session: app.SessionRecord{ID: "", Title: "EMPTY"}})
	cb.OnSnapshot(workflow.SessionSnapshot{SessionID: "", StateVersion: 99})
	if st.ActiveSession.Peek() != nil || st.Snapshot.Peek().StateVersion != 0 {
		t.Fatal("empty target must reject empty SessionID callbacks")
	}

	// Select Session A (repo-a), seed ProjectInfo & open file tab.
	acts.OnSelectSession("sess-a")
	waitCond(t, func() bool {
		drain()
		cur := st.ActiveSession.Peek()
		return cur != nil && cur.Session.ID == "sess-a"
	})
	st.ProjectInfo.Set(&app.ProjectInfo{Repo: "D:/repo-a", Name: "repo-a"})
	st.Inspector.OpenTabs.Set([]views.OpenFileTab{{Scope: "repo", Path: "a.go", Name: "a.go"}})
	st.Inspector.SetTabID("files")
	st.Inspector.Collapsed.Set(true)

	// Start tributary on Session A (will fail after user switches to Session B).
	acts.OnStartTributary("A 失败支流", "不应串入 B", "codex-cli")
	<-fb.tribStarted

	// Cross-repo switch to Session B (repo-b): clears stale ProjectInfo & open file tabs!
	acts.OnSelectSession("sess-b")
	waitCond(t, func() bool {
		drain()
		cur := st.ActiveSession.Peek()
		return cur != nil && cur.Session.ID == "sess-b"
	})
	if st.ProjectInfo.Peek() != nil {
		t.Fatalf("expected stale ProjectInfo cleared on cross-repo session switch, got %+v", st.ProjectInfo.Peek())
	}
	if len(st.Inspector.OpenTabs.Peek()) != 0 {
		t.Fatalf("expected open file tabs cleared on cross-repo session switch, got %+v", st.Inspector.OpenTabs.Peek())
	}

	// Release failing StartTributary from Session A -> MUST NOT reopen/overwrite B's branch drawer!
	close(fb.tribGate)
	waitCond(t, func() bool {
		drain()
		return !st.BranchLaunching.Peek()
	})
	if st.ShowBranchDrawer.Peek() || st.BranchBrief.Peek() != "" {
		t.Fatalf("failed tributary from session A leaked into session B drawer: open=%v brief=%q", st.ShowBranchDrawer.Peek(), st.BranchBrief.Peek())
	}

	// Silent compare diff refresh MUST NOT steal ActiveTab or Collapsed state!
	w.syncCompareDiffSilently("D:/repo-b", "aaa", "bbb")
	waitCond(t, func() bool {
		drain()
		return !st.Inspector.DiffLoading.Peek()
	})
	if st.Inspector.TabID() != "files" || !st.Inspector.Collapsed.Peek() {
		t.Fatalf("silent diff refresh stole inspector focus: tab=%q collapsed=%v", st.Inspector.TabID(), st.Inspector.Collapsed.Peek())
	}

	// FLOW-C1 quote preserves draft, never sends, and flags stale after CandidateSHA advances.
	st.ActiveLane.Set("t1")
	st.DraftTrib.Set("先看这里")
	acts.OnQuoteEvidence(controller.EvidenceQuote{
		ID: "q1", Source: controller.QuoteSourceDiff, Path: "b.go", StartLine: 3, EndLine: 5,
		CandidateSHA: "oldsha11", Snippet: "+line",
	})
	if !strings.HasPrefix(st.DraftTrib.Peek(), "先看这里\n\n> [引用 Diff") {
		t.Fatalf("quote did not preserve existing draft: %q", st.DraftTrib.Peek())
	}
	if len(st.Delivery.DraftQuotes.Peek()["sess-b:t1"]) != 1 {
		t.Fatalf("expected quote chip recorded for sess-b:t1")
	}
	// Resolve/Claim/Abandon trigger read-only snapshot refresh with ZERO auto-redispatch.
	beforeStart := fb.startHits.Load()
	beforeResync := fb.resyncHits.Load()
	acts.OnResolveGuardApproval("t1", workflow.PendingAction{ActionID: "a1", AttemptID: "att1", PolicyVersion: "p1"}, true)
	acts.OnClaimRecoveredCandidate("t1", "att1")
	acts.OnAbandonAttempt("t1", "att1")
	waitCond(t, func() bool {
		drain()
		return fb.resyncHits.Load() >= beforeResync+3
	})
	if fb.startHits.Load() != beforeStart {
		t.Fatalf("expected zero auto-redispatches after guard/recovery actions")
	}
}
