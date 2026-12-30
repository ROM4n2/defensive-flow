package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkingTreeStageUnstageAndCommit(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	svc := newIsolatedTestService(t, Dependencies{})
	ctx := t.Context()

	target := filepath.Join(repo, "note.txt")
	if err := os.WriteFile(target, []byte("wave-b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := svc.StageWorkingTreeFile(ctx, WorkingTreeFileActionRequest{Repo: repo, Path: "note.txt"}); err != nil {
		t.Fatalf("StageWorkingTreeFile: %v", err)
	}
	if err := svc.UnstageWorkingTreeFile(ctx, WorkingTreeFileActionRequest{Repo: repo, Path: "note.txt"}); err != nil {
		t.Fatalf("UnstageWorkingTreeFile: %v", err)
	}
	if err := svc.StageAllWorkingTree(ctx, repo); err != nil {
		t.Fatalf("StageAllWorkingTree: %v", err)
	}
	if _, err := svc.CommitStagedChanges(ctx, CommitWorkingTreeRequest{Repo: repo, Message: "   "}); err == nil {
		t.Fatal("expected input error on blank commit message")
	}
	res, err := svc.CommitStagedChanges(ctx, CommitWorkingTreeRequest{Repo: repo, Message: "chore: add note"})
	if err != nil {
		t.Fatalf("CommitStagedChanges: %v", err)
	}
	if len(res.SHA) != 40 || res.Message != "chore: add note" {
		t.Fatalf("unexpected commit result: %+v", res)
	}
	wt, err := svc.ReadWorkingTreeDiff(ctx, WorkingTreeDiffRequest{Repo: repo, StatOnly: true})
	if err != nil || len(wt.Files) != 0 {
		t.Fatalf("expected clean working tree after commit, got files=%+v err=%v", wt.Files, err)
	}
}
