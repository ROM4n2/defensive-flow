package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

func TestStageUnstageAndCommitStagedChanges(t *testing.T) {
	ctx := t.Context()
	repo := t.TempDir()
	gitTest(t, repo, "init")
	gitTest(t, repo, "config", "core.autocrlf", "false")
	gitTest(t, repo, "config", "user.name", "Test")
	gitTest(t, repo, "config", "user.email", "test@example.com")
	put(t, repo, "seed.txt", "seed\n")
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "init")
	mgr := NewGitManager(proc.NewOSRunner())

	f1 := filepath.Join(repo, "a.txt")
	f2 := filepath.Join(repo, "b.txt")
	if err := os.WriteFile(f1, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("world\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := mgr.CommitStagedChanges(ctx, repo, "empty"); err == nil {
		t.Fatal("expected error committing with no staged files")
	}
	if err := mgr.StageWorkingTreeFile(ctx, repo, ".git/HEAD"); err == nil {
		t.Fatal("expected refusal for .git metadata")
	}

	if err := mgr.StageWorkingTreeFile(ctx, repo, "a.txt"); err != nil {
		t.Fatalf("StageWorkingTreeFile: %v", err)
	}
	wt, err := mgr.ReadWorkingTreeDiff(ctx, repo, DiffOptions{StatOnly: true})
	if err != nil {
		t.Fatalf("ReadWorkingTreeDiff: %v", err)
	}
	stagedCount := 0
	for _, f := range wt.Files {
		if f.Path == "a.txt" && f.Staged {
			stagedCount++
		}
	}
	if stagedCount != 1 {
		t.Fatalf("expected a.txt staged, got %+v", wt.Files)
	}

	if err := mgr.UnstageWorkingTreeFile(ctx, repo, "a.txt"); err != nil {
		t.Fatalf("UnstageWorkingTreeFile: %v", err)
	}
	if _, err := os.Stat(f1); err != nil {
		t.Fatalf("unstage must preserve working tree file: %v", err)
	}

	if err := mgr.StageAllWorkingTree(ctx, repo); err != nil {
		t.Fatalf("StageAllWorkingTree: %v", err)
	}
	res, err := mgr.CommitStagedChanges(ctx, repo, "feat: add a and b")
	if err != nil {
		t.Fatalf("CommitStagedChanges: %v", err)
	}
	if len(res.SHA) != 40 || res.Short == "" {
		t.Fatalf("unexpected commit result: %+v", res)
	}
	after, err := mgr.ReadWorkingTreeStatus(ctx, repo)
	if err != nil || len(after) != 0 {
		t.Fatalf("expected clean working tree after commit, got files=%+v err=%v", after, err)
	}
}
