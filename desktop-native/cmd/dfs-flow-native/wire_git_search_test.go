package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

type wireGitSearchFake struct {
	*wireFakeBackend
	mu        sync.Mutex
	searchFn  func(ctx context.Context, req app.SearchSessionsRequest) (app.SearchSessionsResult, error)
	branchRes app.ListBranchesResult
	stashRes  app.ListStashesResult
	wtRes     app.ListRepoWorktreesResult
	inspected string
}

func (f *wireGitSearchFake) SearchSessions(ctx context.Context, req app.SearchSessionsRequest) (app.SearchSessionsResult, error) {
	if f.searchFn != nil {
		return f.searchFn(ctx, req)
	}
	return app.SearchSessionsResult{}, nil
}

func (f *wireGitSearchFake) ListBranches(context.Context, string) (app.ListBranchesResult, error) {
	return f.branchRes, nil
}

func (f *wireGitSearchFake) ListStashes(context.Context, string) (app.ListStashesResult, error) {
	return f.stashRes, nil
}

func (f *wireGitSearchFake) ListRepoWorktrees(context.Context, string) (app.ListRepoWorktreesResult, error) {
	return f.wtRes, nil
}

func (f *wireGitSearchFake) RemoveRepoWorktree(context.Context, app.RemoveRepoWorktreeRequest) (app.ListRepoWorktreesResult, error) {
	return f.wtRes, nil
}

func (f *wireGitSearchFake) InspectSession(id string) (app.SessionView, error) {
	f.mu.Lock()
	f.inspected = id
	f.mu.Unlock()
	return app.SessionView{Session: app.SessionRecord{ID: id, Repo: "repo", RepoName: "demo", Title: "命中会话", ProfileID: "coord"}}, nil
}

func TestWireGitWorktreeAndSearchCancelJump(t *testing.T) {
	st := views.NewUIState()
	st.SelectedRepo.Set("repo")
	var postMu sync.Mutex
	w := newRuntimeWiring(st, nil, func(fn func()) {
		postMu.Lock()
		defer postMu.Unlock()
		fn()
	})
	defer w.close()

	fb := &wireGitSearchFake{
		wireFakeBackend: &wireFakeBackend{},
		branchRes:       app.ListBranchesResult{Repo: "repo", Current: "main", Branches: []app.BranchEntry{{Name: "main", Current: true}}},
		stashRes:        app.ListStashesResult{Repo: "repo", Stashes: []app.StashEntry{{Ref: "stash@{0}", Message: "wip"}}},
		wtRes:           app.ListRepoWorktreesResult{Repo: "repo", Worktrees: []app.ManagedWorktree{{Removable: false, RefusalCode: "main_worktree"}}},
	}
	firstStarted := make(chan struct{})
	firstCancelled := make(chan struct{})
	fb.searchFn = func(ctx context.Context, req app.SearchSessionsRequest) (app.SearchSessionsResult, error) {
		if req.Query == "slow" {
			close(firstStarted)
			<-ctx.Done()
			close(firstCancelled)
			return app.SearchSessionsResult{}, ctx.Err()
		}
		return app.SearchSessionsResult{
			Query: req.Query,
			Hits:  []app.SessionSearchHit{{SessionID: "sess-hit", LaneID: "trib-9", SessionTitle: "命中会话", MatchCount: 1}},
		}, nil
	}
	w.ctrl = controller.NewWorkbenchController(fb, w.callbacks(nil))

	w.loadBranchesAsync("repo")
	w.loadStashesAsync("repo")
	w.openWorktreesAsync()
	w.searchSessionsAsync("slow", false)
	<-firstStarted
	w.searchSessionsAsync("fast", false)

	select {
	case <-firstCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected first in-flight search canceled by newer query")
	}
	w.wg.Wait()

	if len(st.GitOps.Branches.Peek()) != 1 || len(st.GitOps.Stashes.Peek()) != 1 || len(st.GitOps.Worktrees.Peek()) != 1 {
		t.Fatalf("expected branches/stashes/worktrees populated, got b=%d s=%d w=%d",
			len(st.GitOps.Branches.Peek()), len(st.GitOps.Stashes.Peek()), len(st.GitOps.Worktrees.Peek()))
	}
	if hits := st.Nav.SessionSearchHits.Peek(); len(hits) != 1 || hits[0].SessionID != "sess-hit" {
		t.Fatalf("expected latest search hit retained, got %+v", hits)
	}

	st.Nav.SessionSearchQuery.Set("fast")
	w.jumpToSearchHit(app.SessionSearchHit{SessionID: "sess-hit", LaneID: "trib-9"})
	w.wg.Wait()
	if st.ActiveLane.Peek() != "trib-9" || !st.ChatFlow.ChatSearchOpen.Peek() || st.ChatFlow.ChatSearchQuery.Peek() != "fast" {
		t.Fatalf("expected jump to land on trib-9 with ChatSearch open, lane=%q open=%v q=%q",
			st.ActiveLane.Peek(), st.ChatFlow.ChatSearchOpen.Peek(), st.ChatFlow.ChatSearchQuery.Peek())
	}
}
