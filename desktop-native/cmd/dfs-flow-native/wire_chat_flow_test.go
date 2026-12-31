package main

import (
	"context"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

type uxFakeBackend struct {
	*wireFakeBackend
	mu        sync.Mutex
	sentMain  []app.SendSessionMessageRequest
	sentTrib  []app.SendTributaryMessageRequest
	filesHook func(app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error)
}

func (f *uxFakeBackend) ListWorkspaceFiles(req app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error) {
	if f.filesHook != nil {
		return f.filesHook(req)
	}
	return app.WorkspaceFilesResult{
		Root: req.Repo,
		Entries: []app.WorkspaceFileEntry{
			{Path: "cmd/dfs-flow/main.go", Name: "main.go", IsDir: false},
		},
	}, nil
}

func (f *uxFakeBackend) SendSessionMessage(_ context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
	f.mu.Lock()
	f.sentMain = append(f.sentMain, req)
	f.mu.Unlock()
	return app.SendSessionMessageResult{
		View: app.SessionView{Session: app.SessionRecord{ID: req.SessionID, Repo: "repo-a"}},
	}, nil
}

func (f *uxFakeBackend) SendTributaryMessage(_ context.Context, req app.SendTributaryMessageRequest) (app.SendTributaryMessageResult, error) {
	f.mu.Lock()
	f.sentTrib = append(f.sentTrib, req)
	f.mu.Unlock()
	return app.SendTributaryMessageResult{
		View: app.TributaryView{Tributary: app.TributaryRecord{ID: req.TributaryID, SessionID: req.SessionID}},
	}, nil
}

func TestWireUXMentionSearchDropsStaleResponses(t *testing.T) {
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
	backend := &uxFakeBackend{
		wireFakeBackend: newWireFakeBackend(),
		filesHook: func(req app.WorkspaceFilesRequest) (app.WorkspaceFilesResult, error) {
			callMu.Lock()
			call++
			n := call
			callMu.Unlock()
			if n == 1 {
				close(firstStarted)
				<-releaseFirst
				return app.WorkspaceFilesResult{
					Root:    req.Repo,
					Entries: []app.WorkspaceFileEntry{{Path: "stale.go", Name: "stale.go"}},
				}, nil
			}
			return app.WorkspaceFilesResult{
				Root:    req.Repo,
				Entries: []app.WorkspaceFileEntry{{Path: "fresh.go", Name: "fresh.go"}},
			}, nil
		},
	}
	w.ctrl = controller.NewWorkbenchController(backend, w.callbacks(nil))
	defer w.close()
	st.SelectedRepo.Set("repo-a")

	acts := w.actions()
	acts.OnMentionFileSearch("st")
	<-firstStarted
	acts.OnMentionFileSearch("fr")
	close(releaseFirst)
	w.wg.Wait()

	got := st.ChatFlow.MentionFiles.Peek()
	if len(got) != 1 || got[0].Path != "fresh.go" {
		t.Fatalf("expected fresh.go to win over stale response, got %+v", got)
	}
}

func TestWireUXDraftIsolationAndRetryMessage(t *testing.T) {
	st := views.NewUIState()
	var postMu sync.Mutex
	postUI := func(fn func()) {
		postMu.Lock()
		defer postMu.Unlock()
		fn()
	}
	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	backend := &uxFakeBackend{wireFakeBackend: newWireFakeBackend()}
	w.ctrl = controller.NewWorkbenchController(backend, w.callbacks(nil))
	defer w.close()

	st.SelectedRepo.Set("repo-a")
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo-a", ProfileID: "codex-acp"},
	})
	st.DraftMain.Set("draft-s1")
	w.switchSessionDraft("s2")
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s2", Repo: "repo-a", ProfileID: "codex-acp"},
	})
	if got := st.DraftMain.Peek(); got != "" {
		t.Fatalf("expected clean draft on s2, got %q", got)
	}
	w.switchSessionDraft("s1")
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo-a", ProfileID: "codex-acp"},
	})
	if got := st.DraftMain.Peek(); got != "draft-s1" {
		t.Fatalf("expected restored s1 draft, got %q", got)
	}

	acts := w.actions()
	acts.OnRetryMessage("main", "retry main")
	acts.OnRetryMessage("t-1", "retry trib")
	w.wg.Wait()

	backend.mu.Lock()
	defer backend.mu.Unlock()
	if len(backend.sentMain) != 1 || backend.sentMain[0].Message != "retry main" {
		t.Fatalf("unexpected main retries: %+v", backend.sentMain)
	}
	if len(backend.sentTrib) != 1 || backend.sentTrib[0].TributaryID != "t-1" || backend.sentTrib[0].Message != "retry trib" {
		t.Fatalf("unexpected trib retries: %+v", backend.sentTrib)
	}
}
