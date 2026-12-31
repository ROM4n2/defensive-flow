package main

import (
	"context"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

type wave2FakeBackend struct {
	*wireFakeBackend
	mu        sync.Mutex
	dfsHook   func(repo string) (app.DFSRepoStatus, error)
	sentMain  []string
	sentTrib  []string
	wroteReq  app.WriteDFSTomlRequest
	runResult app.DFSCommandResult
}

func (f *wave2FakeBackend) InspectDFSStatus(_ context.Context, repo string) (app.DFSRepoStatus, error) {
	if f.dfsHook != nil {
		return f.dfsHook(repo)
	}
	return app.DFSRepoStatus{Repo: repo, Installed: true, HasConfig: true, Receipt: app.DFSReceiptSummary{Status: "current"}}, nil
}

func (f *wave2FakeBackend) RunDFSCommand(_ context.Context, req app.RunDFSCommandRequest) (app.DFSCommandResult, error) {
	res := f.runResult
	res.Action = req.Action
	return res, nil
}

func (f *wave2FakeBackend) WriteDFSToml(_ context.Context, req app.WriteDFSTomlRequest) (app.DFSRepoStatus, error) {
	f.mu.Lock()
	f.wroteReq = req
	f.mu.Unlock()
	return app.DFSRepoStatus{Repo: req.Repo, Installed: true, HasConfig: true, Receipt: app.DFSReceiptSummary{Status: "missing"}}, nil
}

func (f *wave2FakeBackend) SendSessionMessage(_ context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
	f.mu.Lock()
	f.sentMain = append(f.sentMain, req.Message)
	f.mu.Unlock()
	return app.SendSessionMessageResult{}, nil
}

func (f *wave2FakeBackend) SendTributaryMessage(_ context.Context, req app.SendTributaryMessageRequest) (app.SendTributaryMessageResult, error) {
	f.mu.Lock()
	f.sentTrib = append(f.sentTrib, req.TributaryID+":"+req.Message)
	f.mu.Unlock()
	return app.SendTributaryMessageResult{}, nil
}

func TestWireWave2DFSStatusDropsStaleAndCommands(t *testing.T) {
	st := views.NewUIState()
	var postMu sync.Mutex
	postUI := func(fn func()) {
		postMu.Lock()
		defer postMu.Unlock()
		fn()
	}
	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var callMu sync.Mutex
	call := 0
	backend := &wave2FakeBackend{
		wireFakeBackend: newWireFakeBackend(),
		runResult: app.DFSCommandResult{
			Passed: true, ExitCode: 0, DurationMs: 42,
			Status: app.DFSRepoStatus{Repo: "repo-a", Installed: true, HasConfig: true, Receipt: app.DFSReceiptSummary{Status: "current"}},
		},
		dfsHook: func(repo string) (app.DFSRepoStatus, error) {
			callMu.Lock()
			call++
			n := call
			callMu.Unlock()
			if n == 1 {
				close(firstStarted)
				<-releaseFirst
				return app.DFSRepoStatus{Repo: repo, Installed: true, Version: "stale"}, nil
			}
			return app.DFSRepoStatus{Repo: repo, Installed: true, Version: "fresh"}, nil
		},
	}
	w.ctrl = controller.NewWorkbenchController(backend, w.callbacks(nil))
	defer w.close()

	st.SelectedRepo.Set("repo-a")
	w.loadDFSStatusAsync("repo-a")
	<-firstStarted
	w.loadDFSStatusAsync("repo-a")
	close(releaseFirst)
	w.wg.Wait()

	if got := st.DFS.Status.Peek(); got == nil || got.Version != "fresh" {
		t.Fatalf("expected fresh status to win, got %+v", got)
	}

	acts := w.actions()
	acts.OnRunDFSCommand("run")
	acts.OnWriteDFSToml("[tests]\n", false)
	w.wg.Wait()
	if !backend.wroteReq.Confirmed || backend.wroteReq.Content != "[tests]\n" {
		t.Fatalf("unexpected write request: %+v", backend.wroteReq)
	}
	if res := st.DFS.LastResult.Peek(); res == nil || !res.Passed || res.Action != "run" {
		t.Fatalf("unexpected last result: %+v", res)
	}
}

func TestWireWave2ReviewQueueFillAndSend(t *testing.T) {
	st := views.NewUIState()
	var postMu sync.Mutex
	postUI := func(fn func()) {
		postMu.Lock()
		defer postMu.Unlock()
		fn()
	}
	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	backend := &wave2FakeBackend{wireFakeBackend: newWireFakeBackend()}
	w.ctrl = controller.NewWorkbenchController(backend, w.callbacks(nil))
	defer w.close()

	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo-a", ProfileID: "codex-acp"},
	})
	st.DraftMain.Set("先看一下这个")
	st.ReviewQueue.AddComment(controller.DiffReviewComment{Path: "a.go", Comment: "检查空指针"})

	acts := w.actions()
	postUI(func() { acts.OnFillReviewToComposer("### bundle") })
	if got := st.DraftMain.Peek(); got != "先看一下这个\n\n### bundle" {
		t.Fatalf("unexpected filled draft: %q", got)
	}
	postUI(func() { acts.OnSendReviewBundle("### send bundle") })
	w.wg.Wait()

	if len(st.ReviewQueue.Comments.Peek()) != 0 {
		t.Fatal("expected queue cleared after send")
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if len(backend.sentMain) != 1 || backend.sentMain[0] != "### send bundle" {
		t.Fatalf("unexpected sent main: %+v", backend.sentMain)
	}
}

func TestWireWave2DFSSingleFlightCoalescing(t *testing.T) {
	st := views.NewUIState()
	var postMu sync.Mutex
	postUI := func(fn func()) {
		postMu.Lock()
		defer postMu.Unlock()
		fn()
	}
	w := newRuntimeWiring(st, &closeGuard{}, postUI)

	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var mu sync.Mutex
	inFlight, maxConcurrent, calls := 0, 0, 0

	backend := &wave2FakeBackend{
		wireFakeBackend: newWireFakeBackend(),
		dfsHook: func(repo string) (app.DFSRepoStatus, error) {
			mu.Lock()
			calls++
			n := calls
			inFlight++
			if inFlight > maxConcurrent {
				maxConcurrent = inFlight
			}
			mu.Unlock()
			defer func() {
				mu.Lock()
				inFlight--
				mu.Unlock()
			}()
			if n == 1 {
				close(firstStarted)
				<-releaseFirst
				return app.DFSRepoStatus{Repo: repo, Installed: true, Version: "stale"}, nil
			}
			return app.DFSRepoStatus{Repo: repo, Installed: true, Version: "fresh"}, nil
		},
	}
	w.ctrl = controller.NewWorkbenchController(backend, w.callbacks(nil))
	defer w.close()

	st.SelectedRepo.Set("repo-a")
	w.loadDFSStatusAsync("repo-a")
	<-firstStarted
	// 在首个调用在途期间连续触发 2 次刷新，应合并为 1 次脏槽重试。
	w.loadDFSStatusAsync("repo-a")
	w.loadDFSStatusAsync("repo-a")
	close(releaseFirst)
	w.wg.Wait()

	mu.Lock()
	gotCalls, gotMax := calls, maxConcurrent
	mu.Unlock()
	if gotMax != 1 {
		t.Fatalf("expected max concurrent == 1, got %d", gotMax)
	}
	if gotCalls != 2 {
		t.Fatalf("expected coalesced total calls == 2, got %d", gotCalls)
	}
	if got := st.DFS.Status.Peek(); got == nil || got.Version != "fresh" {
		t.Fatalf("expected fresh status to win, got %+v", got)
	}
}
