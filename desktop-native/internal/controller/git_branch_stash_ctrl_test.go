package controller

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestFilterBranchesFuzzy(t *testing.T) {
	branches := []app.BranchEntry{
		{Name: "main", Current: true},
		{Name: "feat/worktree-cleanup", Upstream: "origin/feat/worktree-cleanup"},
		{Name: "fix/session-search", Subject: "handle cancel"},
	}
	all := FilterBranches(branches, "")
	if len(all) != 3 {
		t.Fatalf("expected all 3 branches, got %+v", all)
	}
	wt := FilterBranches(branches, "wtcl")
	if len(wt) != 1 || wt[0].Name != "feat/worktree-cleanup" {
		t.Fatalf("expected fuzzy match feat/worktree-cleanup, got %+v", wt)
	}
	sr := FilterBranches(branches, "cancel")
	if len(sr) != 1 || sr[0].Name != "fix/session-search" {
		t.Fatalf("expected subject match fix/session-search, got %+v", sr)
	}
}

func TestGitBranchStashWorktreeAndSearchController(t *testing.T) {
	fb := newFakeBackend()
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{})
	if _, err := ctrl.ListBranches("repo"); err != nil {
		t.Fatalf("ListBranches: %v", err)
	}
	if _, _, err := ctrl.SwitchBranch(app.SwitchBranchRequest{Repo: "repo", Branch: "main"}); err != nil {
		t.Fatalf("SwitchBranch: %v", err)
	}
	if _, _, err := ctrl.CreateBranch(app.CreateBranchRequest{Repo: "repo", Name: "feat/x"}); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	if _, _, err := ctrl.PushStash(app.PushStashRequest{Repo: "repo", Message: "wip"}); err != nil {
		t.Fatalf("PushStash: %v", err)
	}
	if _, _, err := ctrl.ApplyStash(app.StashActionRequest{Repo: "repo", Ref: "stash@{0}"}); err != nil {
		t.Fatalf("ApplyStash: %v", err)
	}
	if _, _, err := ctrl.PopStash(app.StashActionRequest{Repo: "repo", Ref: "stash@{0}"}); err != nil {
		t.Fatalf("PopStash: %v", err)
	}
	if _, err := ctrl.DropStash(app.StashActionRequest{Repo: "repo", Ref: "stash@{0}"}); err != nil {
		t.Fatalf("DropStash: %v", err)
	}
	if _, err := ctrl.ListRepoWorktrees("repo"); err != nil {
		t.Fatalf("ListRepoWorktrees: %v", err)
	}
	if _, err := ctrl.RemoveRepoWorktree(app.RemoveRepoWorktreeRequest{Repo: "repo", WorktreePath: "wt"}); err != nil {
		t.Fatalf("RemoveRepoWorktree: %v", err)
	}
	if _, _, err := ctrl.PruneRepoWorktrees("repo"); err != nil {
		t.Fatalf("PruneRepoWorktrees: %v", err)
	}
	if _, err := ctrl.SearchSessions(nil, app.SearchSessionsRequest{Query: "q"}); err != nil {
		t.Fatalf("SearchSessions: %v", err)
	}
}
