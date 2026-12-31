package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGitBranchAndStashServiceFlow(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	svc := newIsolatedTestService(t, Dependencies{})
	ctx := t.Context()

	branches, err := svc.CreateBranch(ctx, CreateBranchRequest{Repo: repo, Name: "feat/svc-test"})
	if err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	if branches.Current != "feat/svc-test" {
		t.Fatalf("expected current=feat/svc-test, got %+v", branches)
	}
	if _, err := svc.CreateBranch(ctx, CreateBranchRequest{Repo: repo, Name: ""}); err == nil {
		t.Fatal("expected input error on empty branch name")
	}

	target := filepath.Join(repo, "wip.txt")
	if err := os.WriteFile(target, []byte("stash-body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stashes, err := svc.PushStash(ctx, PushStashRequest{Repo: repo, Message: "save wip", IncludeUntracked: true})
	if err != nil || len(stashes.Stashes) != 1 {
		t.Fatalf("PushStash: %+v err=%v", stashes, err)
	}
	if _, err := svc.ApplyStash(ctx, StashActionRequest{Repo: repo, Ref: "stash@{0}"}); err != nil {
		t.Fatalf("ApplyStash: %v", err)
	}
	if _, err := svc.DropStash(ctx, StashActionRequest{Repo: repo, Ref: "stash@{0}"}); err != nil {
		t.Fatalf("DropStash: %v", err)
	}
	if _, err := svc.PushStash(ctx, PushStashRequest{Repo: repo, Message: "save pop", IncludeUntracked: true}); err != nil {
		t.Fatalf("PushStash 2: %v", err)
	}
	popped, err := svc.PopStash(ctx, StashActionRequest{Repo: repo, Ref: "stash@{0}"})
	if err != nil || len(popped.Stashes) != 0 {
		t.Fatalf("PopStash: %+v err=%v", popped, err)
	}
	if len(branches.Branches) >= 2 {
		prev := branches.Branches[1].Name
		switched, err := svc.SwitchBranch(ctx, SwitchBranchRequest{Repo: repo, Branch: prev})
		if err != nil || switched.Current != prev {
			t.Fatalf("SwitchBranch(%s): %+v err=%v", prev, switched, err)
		}
	}
}
