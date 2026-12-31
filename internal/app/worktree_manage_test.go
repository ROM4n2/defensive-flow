package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

func TestListAndRemoveRepoWorktreesWithActiveTributaryGuard(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	svc := newIsolatedTestService(t, Dependencies{})
	ctx := t.Context()

	wtActive := filepath.Join(t.TempDir(), "wt-active")
	wtIdle := filepath.Join(t.TempDir(), "wt-idle")
	runner := proc.NewOSRunner()
	if _, err := runner.Run(ctx, proc.Spec{Path: "git", Args: []string{"worktree", "add", "-b", "dfs/wb-active", wtActive}, Dir: repo}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, proc.Spec{Path: "git", Args: []string{"worktree", "add", "-b", "dfs/wb-idle", wtIdle}, Dir: repo}); err != nil {
		t.Fatal(err)
	}

	sessDir := filepath.Join(svc.resolveSessionsDir(), "sess-wt")
	tribRunDir := filepath.Join(sessDir, tributariesDirName, "trib-run")
	tribDoneDir := filepath.Join(sessDir, tributariesDirName, "trib-done")
	for _, d := range []string{sessDir, tribRunDir, tribDoneDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := saveSessionRecord(sessDir, SessionRecord{SchemaVersion: SessionSchemaVersion, ID: "sess-wt", Repo: repo, RepoName: "demo", Title: "WT", ProfileID: "coord"}); err != nil {
		t.Fatal(err)
	}
	if err := saveTributaryRecord(tribRunDir, TributaryRecord{
		SchemaVersion: TributarySchemaVersion, ID: "trib-run", SessionID: "sess-wt", Title: "运行中支流", Status: "running", WorktreePath: wtActive,
	}); err != nil {
		t.Fatal(err)
	}
	if err := saveTributaryRecord(tribDoneDir, TributaryRecord{
		SchemaVersion: TributarySchemaVersion, ID: "trib-done", SessionID: "sess-wt", Title: "已汇入支流", Status: "completed", Absorbed: true, WorktreePath: wtIdle,
	}); err != nil {
		t.Fatal(err)
	}

	listed, err := svc.ListRepoWorktrees(ctx, repo)
	if err != nil || len(listed.Worktrees) != 3 {
		t.Fatalf("expected 3 worktrees, got %+v err=%v", listed, err)
	}
	var sawActive, sawIdle bool
	for _, wt := range listed.Worktrees {
		if sameWorktreePath(wt.Path, wtActive) && !wt.Removable && wt.RefusalCode == "active_tributary" && wt.ActiveTurn {
			sawActive = true
		}
		if sameWorktreePath(wt.Path, wtIdle) && wt.Removable && wt.Absorbed && wt.ManagedByFlow {
			sawIdle = true
		}
	}
	if !sawActive || !sawIdle {
		t.Fatalf("unexpected worktree classifications: %+v", listed.Worktrees)
	}

	if _, err := svc.RemoveRepoWorktree(ctx, RemoveRepoWorktreeRequest{Repo: repo, WorktreePath: wtActive}); err == nil || !strings.Contains(err.Error(), "正在运行") {
		t.Fatalf("expected active tributary refusal, got %v", err)
	}
	after, err := svc.RemoveRepoWorktree(ctx, RemoveRepoWorktreeRequest{Repo: repo, WorktreePath: wtIdle, DeleteBranch: true})
	if err != nil || len(after.Worktrees) != 2 {
		t.Fatalf("expected idle worktree removed, got %+v err=%v", after, err)
	}
}
