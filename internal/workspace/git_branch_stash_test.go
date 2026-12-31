package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

func TestListSwitchCreateBranchesAndValidation(t *testing.T) {
	runParallel(t)
	ctx := t.Context()
	repo := copyEmptyGitRepo(t)
	put(t, repo, "seed.txt", "seed\n")
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "init")
	mgr := NewGitManager(proc.NewOSRunner())

	if err := mgr.CreateBranch(ctx, repo, "feat/alpha", ""); err != nil {
		t.Fatalf("CreateBranch: %v", err)
	}
	branches, err := mgr.ListBranches(ctx, repo)
	if err != nil {
		t.Fatalf("ListBranches: %v", err)
	}
	if len(branches) < 2 || !branches[0].Current || branches[0].Name != "feat/alpha" {
		t.Fatalf("expected feat/alpha current first, got %+v", branches)
	}

	if err := mgr.SwitchBranch(ctx, repo, "-bad"); err == nil {
		t.Fatal("expected leading-dash branch rejected")
	}
	if err := mgr.CreateBranch(ctx, repo, "bad..name", ""); err == nil {
		t.Fatal("expected double-dot branch rejected")
	}

	defaultBranch := branches[1].Name
	if err := mgr.SwitchBranch(ctx, repo, defaultBranch); err != nil {
		t.Fatalf("SwitchBranch(%s): %v", defaultBranch, err)
	}
	after, err := mgr.ListBranches(ctx, repo)
	if err != nil || !after[0].Current || after[0].Name != defaultBranch {
		t.Fatalf("expected %s current after switch, got %+v err=%v", defaultBranch, after, err)
	}
}

func TestStashPushListApplyPopDropAndRefValidation(t *testing.T) {
	runParallel(t)
	ctx := t.Context()
	repo := copyEmptyGitRepo(t)
	put(t, repo, "tracked.txt", "v1\n")
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "init")
	mgr := NewGitManager(proc.NewOSRunner())

	if err := mgr.PushStash(ctx, repo, "empty", true); err == nil {
		t.Fatal("expected error stashing clean tree")
	}
	if err := mgr.DropStash(ctx, repo, "--all"); err == nil {
		t.Fatal("expected invalid stash ref rejected")
	}
	if err := mgr.ApplyStash(ctx, repo, "HEAD~1", false); err == nil {
		t.Fatal("expected non-stash ref rejected")
	}

	put(t, repo, "tracked.txt", "v2\n")
	put(t, repo, "extra.txt", "untracked\n")
	if err := mgr.PushStash(ctx, repo, "wip-save", true); err != nil {
		t.Fatalf("PushStash: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "extra.txt")); !os.IsNotExist(err) {
		t.Fatal("expected untracked file stashed away")
	}

	list, err := mgr.ListStashes(ctx, repo)
	if err != nil || len(list) != 1 || list[0].Ref != "stash@{0}" {
		t.Fatalf("unexpected stash list: %+v err=%v", list, err)
	}

	if err := mgr.ApplyStash(ctx, repo, "stash@{0}", false); err != nil {
		t.Fatalf("ApplyStash: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "extra.txt")); err != nil {
		t.Fatalf("expected extra.txt restored after apply: %v", err)
	}
	if err := mgr.DropStash(ctx, repo, "stash@{0}"); err != nil {
		t.Fatalf("DropStash: %v", err)
	}
	list2, err := mgr.ListStashes(ctx, repo)
	if err != nil || len(list2) != 0 {
		t.Fatalf("expected empty stash list after drop, got %+v err=%v", list2, err)
	}

	if err := mgr.PushStash(ctx, repo, "pop-me", true); err != nil {
		t.Fatalf("PushStash pop-me: %v", err)
	}
	if err := mgr.ApplyStash(ctx, repo, "stash@{0}", true); err != nil {
		t.Fatalf("PopStash: %v", err)
	}
	list3, err := mgr.ListStashes(ctx, repo)
	if err != nil || len(list3) != 0 {
		t.Fatalf("expected empty stash list after pop, got %+v err=%v", list3, err)
	}
}
