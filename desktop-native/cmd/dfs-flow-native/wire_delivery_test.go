package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type hookedM2Backend struct {
	*wireFakeBackend
	sendMsgHits    atomic.Int32
	writeFileFn    func(app.WriteFileRequest) (app.FileContentView, error)
	listFilesFn    func(app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error)
	readDiffFn     func(app.RepoDiffRequest) (app.DiffView, error)
	previewFn      func(app.PreviewHandoffRequest) (app.PreviewHandoffResult, error)
	acceptFn       func(app.AcceptHandoffRequest) (app.AcceptHandoffResult, error)
	listHandoffsFn func(string, string) (app.ListHandoffsResult, error)
	inspectAccFn   func(app.InspectAcceptanceRequest) (app.AcceptanceView, error)
}

func (f *hookedM2Backend) SendSessionMessage(ctx context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
	f.sendMsgHits.Add(1)
	return f.wireFakeBackend.SendSessionMessage(ctx, req)
}
func (f *hookedM2Backend) WriteWorkspaceFile(req app.WriteFileRequest) (app.FileContentView, error) {
	if f.writeFileFn != nil {
		return f.writeFileFn(req)
	}
	return app.FileContentView{}, nil
}
func (f *hookedM2Backend) ListWorkspaceFiles(req app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error) {
	if f.listFilesFn != nil {
		return f.listFilesFn(req)
	}
	return app.WorkspaceFilesResult{}, nil
}
func (f *hookedM2Backend) ReadRepoDiff(_ context.Context, req app.RepoDiffRequest) (app.DiffView, error) {
	if f.readDiffFn != nil {
		return f.readDiffFn(req)
	}
	return app.DiffView{}, nil
}
func (f *hookedM2Backend) PreviewHandoffEnvelope(_ context.Context, req app.PreviewHandoffRequest) (app.PreviewHandoffResult, error) {
	if f.previewFn != nil {
		return f.previewFn(req)
	}
	return app.PreviewHandoffResult{}, nil
}
func (f *hookedM2Backend) AcceptHandoffEnvelope(_ context.Context, req app.AcceptHandoffRequest) (app.AcceptHandoffResult, error) {
	if f.acceptFn != nil {
		return f.acceptFn(req)
	}
	return app.AcceptHandoffResult{}, nil
}
func (f *hookedM2Backend) ListHandoffEnvelopes(sid, tid string) (app.ListHandoffsResult, error) {
	if f.listHandoffsFn != nil {
		return f.listHandoffsFn(sid, tid)
	}
	return app.ListHandoffsResult{}, nil
}
func (f *hookedM2Backend) InspectAcceptance(req app.InspectAcceptanceRequest) (app.AcceptanceView, error) {
	if f.inspectAccFn != nil {
		return f.inspectAccFn(req)
	}
	return app.AcceptanceView{}, nil
}

func TestWireM2DeliveryFilesAndSeqGuards(t *testing.T) {
	base := newWireFakeBackend()
	base.sessions["s1"] = app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "D:/repo-a", RepoName: "repo-a"}}
	base.snapshots["s1"] = workflow.SessionSnapshot{SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: "s1", StateVersion: 1, MainPhase: workflow.PhaseIdle, Tributaries: []workflow.TributarySnapshot{{TributaryID: "t1", CandidateSHA: "oldsha11"}}, PendingActions: []workflow.PendingAction{}}
	fb := &hookedM2Backend{wireFakeBackend: base}

	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) { qMu.Lock(); queue = append(queue, fn); qMu.Unlock() }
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
	cb := w.callbacks(nil)
	cb.PickEnvelopeFile = func(string) (string, error) { return "C:/ext/handoff.json", nil }
	w.ctrl = controller.NewWorkbenchController(fb, cb)
	defer w.close()
	acts := w.actions()

	acts.OnSelectSession("s1")
	waitCond(t, func() bool { drain(); return st.ActiveSession.Peek() != nil })

	// 1. OnSelectProject cross-repo reset clears WTDiff, Diff, Graph, OpenTabs, and MdDraft.
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{Repo: "D:/repo-a"})
	st.Inspector.Diff.Set(&app.DiffView{FromSHA: "a", ToSHA: "b"})
	st.Inspector.Graph.Set(&app.GitGraphView{Repo: "D:/repo-a"})
	st.Inspector.OpenTabs.Set([]views.OpenFileTab{{Scope: "repo", Path: "README.md", Name: "README.md"}})
	st.Inspector.MdDraft.Set("repo-a-edit")
	acts.OnSelectProject("D:/repo-b")
	if st.Inspector.WTDiff.Peek() != nil || st.Inspector.Diff.Peek() != nil || st.Inspector.Graph.Peek() != nil ||
		len(st.Inspector.OpenTabs.Peek()) != 0 || st.Inspector.MdDraft.Peek() != "" {
		t.Fatal("OnSelectProject must completely reset Inspector state for new repo")
	}

	// Re-select s1 (repo-a).
	acts.OnSelectSession("s1")
	waitCond(t, func() bool { drain(); return st.ActiveSession.Peek() != nil })

	// 2. Offline handoff import preserves EnvelopePath through AcceptHandoff, and rejection resets HandoffConfirmed.
	var gotAccept app.AcceptHandoffRequest
	fb.previewFn = func(req app.PreviewHandoffRequest) (app.PreviewHandoffResult, error) {
		return app.PreviewHandoffResult{
			Envelope: &workflow.HandoffEnvelope{HandoffID: "h-ext"},
			Preview:  workflow.HandoffPreview{HandoffID: "h-ext", Verdict: "ready", CanAccept: true, RequiresExplicitApproval: false},
		}, nil
	}
	fb.acceptFn = func(req app.AcceptHandoffRequest) (app.AcceptHandoffResult, error) {
		gotAccept = req
		return app.AcceptHandoffResult{
			Preview: workflow.HandoffPreview{HandoffID: "h-ext", Verdict: "needs_confirmation", CanAccept: true, RequiresExplicitApproval: true},
		}, errors.New("approval required")
	}
	acts.OnImportOfflineHandoff("s1", "t1")
	waitCond(t, func() bool { drain(); return st.Delivery.HandoffPreviewOpen.Peek() })
	ps := st.Delivery.HandoffPreview.Peek()
	if ps == nil || ps.EnvelopePath != "C:/ext/handoff.json" {
		t.Fatalf("expected EnvelopePath stored in HandoffPreviewState, got %+v", ps)
	}
	st.Delivery.HandoffConfirmed.Set(true)
	acts.OnAcceptHandoff("s1", "t1", "h-ext", ps.EnvelopePath, "codex-cli", true, "dig")
	waitCond(t, func() bool { drain(); return !st.Delivery.HandoffBusy.Peek() })
	if gotAccept.EnvelopePath != "C:/ext/handoff.json" {
		t.Fatalf("expected EnvelopePath forwarded to AcceptHandoff, got %+v", gotAccept)
	}
	if st.Delivery.HandoffConfirmed.Peek() {
		t.Fatal("rejection escalating RequiresExplicitApproval must reset HandoffConfirmed=false")
	}

	// 3. Mid-save typing preserves MdDirty=true.
	saveStarted := make(chan struct{})
	saveGate := make(chan struct{})
	fb.writeFileFn = func(req app.WriteFileRequest) (app.FileContentView, error) {
		close(saveStarted)
		<-saveGate
		return app.FileContentView{Scope: "repo", Path: req.Path, Kind: "markdown", Content: req.Content}, nil
	}
	st.Inspector.ActiveFileKey.Set("repo:a.md")
	st.Inspector.MdDraft.Set("v1")
	st.Inspector.MdDirty.Set(true)
	acts.OnSaveFile("D:/repo-a", "a.md", "v1")
	<-saveStarted
	st.Inspector.MdDraft.Set("v1+typed")
	close(saveGate)
	waitCond(t, func() bool { drain(); return !st.Inspector.SavingFile.Peek() })
	if !st.Inspector.MdDirty.Peek() {
		t.Fatal("mid-save typing must keep MdDirty=true after older save completes")
	}

	// 4. Out-of-order searchFilesAsync drops older query results.
	firstGate := make(chan struct{})
	firstStarted := make(chan struct{})
	fb.listFilesFn = func(req app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error) {
		if req.Query == "a" {
			close(firstStarted)
			<-firstGate
			return app.WorkspaceFilesResult{Entries: []app.WorkspaceFileEntry{{Path: "old.go", Name: "old.go"}}}, nil
		}
		return app.WorkspaceFilesResult{Entries: []app.WorkspaceFileEntry{{Path: "new.go", Name: "new.go"}}}, nil
	}
	acts.OnSearchFiles("D:/repo-a", "a")
	<-firstStarted
	acts.OnSearchFiles("D:/repo-a", "auth")
	waitCond(t, func() bool {
		drain()
		e := st.Inspector.SearchEntries.Peek()
		return len(e) == 1 && e[0].Path == "new.go"
	})
	close(firstGate)
	waitCond(t, func() bool { drain(); return !st.Inspector.SearchLoading.Peek() })
	if got := st.Inspector.SearchEntries.Peek(); len(got) != 1 || got[0].Path != "new.go" {
		t.Fatalf("stale search overwrote newer results: %+v", got)
	}

	// 5. OnOpenAcceptance clears stale AcceptanceView immediately.
	st.Delivery.AcceptanceView.Set(&app.AcceptanceView{HasSpec: true, SpecVersion: 99})
	acts.OnOpenAcceptance("s1", "t2", "T2")
	if st.Delivery.AcceptanceView.Peek() != nil {
		t.Fatal("OnOpenAcceptance must clear stale AcceptanceView before refresh")
	}
	drain()

	// 6. FLOW-C1 quote: zero send, duplicate skipped, stale after SHA advance without mutating original SHA.
	st.ActiveLane.Set("t1")
	q := controller.EvidenceQuote{ID: "q-dup", Source: controller.QuoteSourceDiff, Path: "b.go", CandidateSHA: "oldsha11", Snippet: "+x"}
	beforeDraft := st.DraftTrib.Peek()
	acts.OnQuoteEvidence(q)
	afterFirst := st.DraftTrib.Peek()
	acts.OnQuoteEvidence(q) // duplicate ID must not append markdown twice
	if st.DraftTrib.Peek() != afterFirst || afterFirst == beforeDraft {
		t.Fatal("duplicate quote ID must not append duplicate markdown block")
	}
	if fb.sendMsgHits.Load() != 0 {
		t.Fatalf("quoting must never send message, hits=%d", fb.sendMsgHits.Load())
	}
	if !controller.IsQuoteStale(q, "newsha22") || q.CandidateSHA != "oldsha11" {
		t.Fatal("expected quote flagged stale on candidate SHA change with original SHA unchanged")
	}
}

func TestWireM2AsyncCrossRepoLoadsGraphAndWTDiff(t *testing.T) {
	base := newWireFakeBackend()
	base.sessions["s1"] = app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "D:/repo-a", RepoName: "repo-a"}}
	base.snapshots["s1"] = workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: "s1", StateVersion: 1,
		MainPhase: workflow.PhaseIdle, Tributaries: []workflow.TributarySnapshot{}, PendingActions: []workflow.PendingAction{},
	}
	fb := &hookedM2Backend{wireFakeBackend: base}

	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) { qMu.Lock(); queue = append(queue, fn); qMu.Unlock() }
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
	st.SelectedRepo.Set("D:/repo-other")
	st.Inspector.FilesRepo.Set("D:/repo-other")
	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	w.ctrl = controller.NewWorkbenchController(fb, w.callbacks(nil))
	defer w.close()
	acts := w.actions()

	// Cross-repo OnSelectSession under queued async postUI must not drop Graph/WTDiff loads.
	acts.OnSelectSession("s1")
	waitCond(t, func() bool {
		drain()
		g := st.Inspector.Graph.Peek()
		wt := st.Inspector.WTDiff.Peek()
		return g != nil && wt != nil && g.Repo == "D:/repo-a" && wt.Repo == "D:/repo-a"
	})

	// Cross-repo OnNewSession under queued async postUI must not drop Graph/WTDiff loads.
	base.nextCreateID = "s2"
	acts.OnNewSession("D:/repo-c", "")
	waitCond(t, func() bool {
		drain()
		g := st.Inspector.Graph.Peek()
		wt := st.Inspector.WTDiff.Peek()
		return g != nil && wt != nil && g.Repo == "D:/repo-c" && wt.Repo == "D:/repo-c"
	})

	// Cross-repo OnAddProject under queued async postUI must not drop Graph/WTDiff loads.
	w = newRuntimeWiring(st, &closeGuard{}, postUI)
	w.ctrl = controller.NewWorkbenchController(fb, w.callbacks(func(string) (string, error) {
		return "D:/repo-added", nil
	}))
	defer w.close()
	acts = w.actions()
	acts.OnAddProject()
	waitCond(t, func() bool {
		drain()
		g := st.Inspector.Graph.Peek()
		wt := st.Inspector.WTDiff.Peek()
		return g != nil && wt != nil && g.Repo == "D:/repo-added" && wt.Repo == "D:/repo-added"
	})
}
