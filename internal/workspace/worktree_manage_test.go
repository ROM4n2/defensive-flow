package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

func TestListRemoveAndPruneWorktreesSafety(t *testing.T) {
	runParallel(t)
	ctx := t.Context()
	repo := copyEmptyGitRepo(t)
	put(t, repo, "seed.txt", "seed\n")
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "init")
	mgr := NewGitManager(proc.NewOSRunner())

	base := t.TempDir()
	wtClean := filepath.Join(base, "wt-clean")
	wtDirty := filepath.Join(base, "wt-dirty")
	wtMissing := filepath.Join(base, "wt-missing")
	wtOutside := filepath.Join(base, "wt-outside")
	if err := os.MkdirAll(wtOutside, 0o755); err != nil {
		t.Fatal(err)
	}

	gitTest(t, repo, "worktree", "add", "-b", "dfs/wb-clean", wtClean)
	gitTest(t, repo, "worktree", "add", "-b", "feat/user-dirty", wtDirty)
	gitTest(t, repo, "worktree", "add", "-b", "dfs/wb-miss", wtMissing)
	put(t, wtDirty, "uncommitted.txt", "dirty\n")
	if err := os.RemoveAll(wtMissing); err != nil {
		t.Fatal(err)
	}

	list, err := mgr.ListWorktrees(ctx, repo)
	if err != nil {
		t.Fatalf("ListWorktrees: %v", err)
	}
	if len(list) != 4 || !list[0].IsMain {
		t.Fatalf("expected 4 worktrees with main first, got %+v", list)
	}
	var sawDirty, sawMissing bool
	for _, wt := range list {
		if sameDirectory(wt.Path, wtDirty) && wt.Dirty && wt.DirtyFiles == 1 {
			sawDirty = true
		}
		if normalizePathForMatch(wt.Path) == normalizePathForMatch(wtMissing) && wt.Missing {
			sawMissing = true
		}
	}
	if !sawDirty || !sawMissing {
		t.Fatalf("expected dirty and missing detected: %+v", list)
	}

	var refErr *WorktreeRefusalError
	if err := mgr.RemoveWorktree(ctx, repo, repo, WorktreeRemoveOptions{}); !errors.As(err, &refErr) || refErr.Code != "main_worktree" {
		t.Fatalf("expected main_worktree refusal, got %v", err)
	}
	if err := mgr.RemoveWorktree(ctx, repo, wtOutside, WorktreeRemoveOptions{}); !errors.As(err, &refErr) || refErr.Code != "outside_repo" {
		t.Fatalf("expected outside_repo refusal, got %v", err)
	}
	if err := mgr.RemoveWorktree(ctx, repo, wtDirty, WorktreeRemoveOptions{}); !errors.As(err, &refErr) || refErr.Code != "dirty" {
		t.Fatalf("expected dirty refusal, got %v", err)
	}

	if err := mgr.RemoveWorktree(ctx, repo, wtClean, WorktreeRemoveOptions{DeleteBranch: true}); err != nil {
		t.Fatalf("RemoveWorktree clean: %v", err)
	}
	pruned, err := mgr.PruneWorktrees(ctx, repo)
	if err != nil || pruned.PrunedCount == 0 {
		t.Fatalf("expected missing worktree pruned, got %+v err=%v", pruned, err)
	}
	if err := mgr.RemoveWorktree(ctx, repo, wtDirty, WorktreeRemoveOptions{Force: true}); err != nil {
		t.Fatalf("RemoveWorktree dirty force: %v", err)
	}
	if _, err := os.Stat(wtDirty); !os.IsNotExist(err) {
		t.Fatal("expected dirty worktree deleted after force remove")
	}
}
