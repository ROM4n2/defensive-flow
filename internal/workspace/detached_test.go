package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func detachedFixtureRepo(t *testing.T) (repo, head string) {
	t.Helper()
	root := t.TempDir()
	repo = filepath.Join(root, "repo")
	must(t, os.Mkdir(repo, 0o700))
	g := func(args ...string) string { return gitTest(t, repo, args...) }
	g("init", "-b", "main")
	g("config", "user.email", "test@example.org")
	g("config", "user.name", "Workspace")
	put(t, repo, "README.md", "# Detached\n")
	g("add", ".")
	g("commit", "-m", "base")
	return repo, g("rev-parse", "HEAD")
}

func TestCheckoutDetachedSameSHAWithDistinctTagsAndCleanup(t *testing.T) {
	mgr := NewGitManager(nil)
	repo, head := detachedFixtureRepo(t)
	worktreesRoot := filepath.Join(t.TempDir(), "worktrees")
	ctx := t.Context()

	co1, err := mgr.CheckoutDetached(ctx, repo, worktreesRoot, "v1-01234567", head)
	must(t, err)
	co2, err := mgr.CheckoutDetached(ctx, repo, worktreesRoot, "v2-01234567", head)
	must(t, err)
	if co1.Dir == co2.Dir {
		t.Fatalf("distinct tags must yield distinct checkout dirs, both %q", co1.Dir)
	}
	if err := co1.CheckClean(ctx); err != nil {
		t.Fatalf("fresh checkout must be clean: %v", err)
	}
	if err := co2.CheckClean(ctx); err != nil {
		t.Fatalf("fresh checkout must be clean: %v", err)
	}
	if _, err := os.Stat(filepath.Join(co1.Dir, "README.md")); err != nil {
		t.Fatalf("expected detached checkout content: %v", err)
	}
	if _, err := mgr.CheckoutDetached(ctx, repo, worktreesRoot, "v1-01234567", head); err == nil {
		t.Fatal("expected occupied detached checkout to be rejected")
	}

	// 取消上下文后仍须通过 context.WithoutCancel 清理检出目录并注销 worktree。
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := co1.Cleanup(cancelled); err != nil {
		t.Fatalf("cleanup with cancelled context failed: %v", err)
	}
	if _, err := os.Lstat(co1.Dir); !os.IsNotExist(err) {
		t.Fatalf("expected detached checkout dir removed, got %v", err)
	}
	list := gitTest(t, repo, "worktree", "list", "--porcelain")
	if strings.Contains(list, filepath.ToSlash(co1.Dir)) || strings.Contains(list, co1.Dir) {
		t.Fatalf("detached worktree still registered after cleanup:\n%s", list)
	}
	co3, err := mgr.CheckoutDetached(ctx, repo, worktreesRoot, "v1-01234567", head)
	must(t, err)
	if err := co3.Cleanup(context.Background()); err != nil {
		t.Fatalf("cleanup co3: %v", err)
	}

	put(t, co2.Dir, "drift.txt", "dirty")
	if err := co2.CheckClean(ctx); err == nil {
		t.Fatal("expected dirty detached checkout to fail CheckClean")
	}
	if err := co2.Cleanup(ctx); err != nil {
		t.Fatalf("cleanup dirty detached checkout: %v", err)
	}
}

func TestCheckoutDetachedRejectsInvalidInput(t *testing.T) {
	mgr := NewGitManager(nil)
	repo, head := detachedFixtureRepo(t)
	root := filepath.Join(t.TempDir(), "wt")
	if _, err := mgr.CheckoutDetached(t.Context(), repo, root, "../bad", head); err == nil {
		t.Fatal("expected invalid tag rejected")
	}
	if _, err := mgr.CheckoutDetached(t.Context(), repo, root, "ok", strings.Repeat("a", 40)); err == nil {
		t.Fatal("expected unknown candidate commit rejected")
	}
}
