package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCandidateCheckoutRejectsInvalidOrMissingCommit(t *testing.T) {
	runParallel(t)
	repo, _, task := fixtureRepo(t, nil)
	m := NewGitManager(nil)
	for _, bad := range []string{"", task.BaseSHA[:8], strings.Repeat("0", 40)} {
		called := false
		err := m.WithCandidateCheckout(t.Context(), repo, bad, func(string) error {
			called = true
			return nil
		})
		if err == nil || called {
			t.Fatalf("invalid candidate %q accepted or executed: err=%v called=%t", bad, err, called)
		}
	}
}

func TestCandidateCheckoutCleansUpAfterVerificationFailure(t *testing.T) {
	runParallel(t)
	repo, _, task := fixtureRepo(t, nil)
	m := NewGitManager(nil)
	var checkoutDir string
	err := m.WithCandidateCheckout(t.Context(), repo, task.BaseSHA, func(dir string) error {
		checkoutDir = dir
		if gitTest(t, dir, "rev-parse", "HEAD") != task.BaseSHA || dir == repo {
			return fmt.Errorf("wrong candidate checkout")
		}
		return fmt.Errorf("synthetic verification failure")
	})
	if err == nil || !strings.Contains(err.Error(), "synthetic verification failure") {
		t.Fatalf("callback failure not preserved: %v", err)
	}
	if checkoutDir == "" {
		t.Fatal("callback never ran")
	}
	if _, err := os.Stat(filepath.Dir(checkoutDir)); !os.IsNotExist(err) {
		t.Fatalf("temporary checkout directory left behind: %v", err)
	}
	if listing := gitTest(t, repo, "worktree", "list", "--porcelain"); strings.Contains(listing, filepath.ToSlash(checkoutDir)) {
		t.Fatalf("temporary Git worktree registration left behind: %s", listing)
	}
}
