package workspace

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestInspectWorktreeOwnershipMatchedTrailers(t *testing.T) {
	repo, out, task := fixtureRepo(t, nil)
	mgr := NewGitManager(nil)
	sess, err := mgr.Prepare(t.Context(), repo, out, "own-match", task)
	must(t, err)

	wantBranch := "refs/heads/dfs/wb-own-match"
	if got := sess.BranchRef(); got != wantBranch {
		t.Fatalf("BranchRef() = %q, want %q", got, wantBranch)
	}

	put(t, sess.BuilderDir(), "src/app.ts", "export const v = 1;\n")
	msg := FormatCommitMessageWithTrailers("dfs-flow(trib-01): update app", []CommitTrailer{
		{Key: TrailerTributaryID, Value: "trib-01"},
		{Key: TrailerAttemptID, Value: "att-0001-abc"},
	})
	candSHA, err := sess.Commit(t.Context(), task.BaseSHA, msg)
	must(t, err)

	own, err := mgr.InspectWorktreeOwnership(t.Context(), OwnershipCheckRequest{
		Repo:         repo,
		WorktreePath: sess.BuilderDir(),
		BranchRef:    sess.BranchRef(),
		StartSHA:     task.BaseSHA,
		TributaryID:  "trib-01",
		AttemptID:    "att-0001-abc",
	})
	must(t, err)

	if !own.Exists || !own.PathMatched || !own.CommonDirMatched || own.DetachedHEAD || !own.Clean ||
		own.BranchRef != wantBranch || own.HeadSHA != candSHA || !own.StartIsAncestor ||
		!own.AttemptIDMatched || !own.TributaryMatched {
		t.Fatalf("unexpected matched ownership result: %+v", own)
	}
	obs := workflow.DecideRecoveryDisposition(own.ToProbeFacts())
	if obs.Disposition != workflow.RecoveryRecoveredCandidate || !obs.CanClaimCandidate {
		t.Fatalf("expected recovered_candidate from probe facts, got %+v", obs)
	}
}

func TestInspectWorktreeOwnershipTrailerlessAndDuplicateTrailers(t *testing.T) {
	repo, out, task := fixtureRepo(t, nil)
	mgr := NewGitManager(nil)
	sess, err := mgr.Prepare(t.Context(), repo, out, "own-notrailer", task)
	must(t, err)

	put(t, sess.BuilderDir(), "src/app.ts", "export const v = 2;\n")
	gitTest(t, sess.BuilderDir(), "config", "user.email", "builder@example.org")
	gitTest(t, sess.BuilderDir(), "config", "user.name", "Builder")
	gitTest(t, sess.BuilderDir(), "add", "src/app.ts")
	gitTest(t, sess.BuilderDir(), "commit", "-m", "self commit without trailer")
	headSHA := gitTest(t, sess.BuilderDir(), "rev-parse", "HEAD")

	own, err := mgr.InspectWorktreeOwnership(t.Context(), OwnershipCheckRequest{
		Repo:         repo,
		WorktreePath: sess.BuilderDir(),
		BranchRef:    sess.BranchRef(),
		StartSHA:     task.BaseSHA,
		TributaryID:  "trib-01",
		AttemptID:    "att-0001-abc",
	})
	must(t, err)
	if own.HeadSHA != headSHA || !own.Clean || !own.StartIsAncestor || own.AttemptIDMatched || own.TributaryMatched {
		t.Fatalf("expected clean trailerless commit without match, got %+v", own)
	}
	obs := workflow.DecideRecoveryDisposition(own.ToProbeFacts())
	if obs.Disposition != workflow.RecoveryNeedsConfirmation || !obs.CanClaimCandidate {
		t.Fatalf("expected needs_confirmation with claim allowed, got %+v", obs)
	}

	// 重复冲突的 DFS-Attempt-ID trailer 绝不得误匹配。
	put(t, sess.BuilderDir(), "src/app.ts", "export const v = 3;\n")
	gitTest(t, sess.BuilderDir(), "add", "src/app.ts")
	dupMsg := FormatCommitMessageWithTrailers("dup trailers", []CommitTrailer{
		{Key: TrailerTributaryID, Value: "trib-01"},
		{Key: TrailerAttemptID, Value: "att-0001-abc"},
		{Key: TrailerAttemptID, Value: "att-0002-other"},
	})
	gitTest(t, sess.BuilderDir(), "commit", "-m", dupMsg)
	ownDup, err := mgr.InspectWorktreeOwnership(t.Context(), OwnershipCheckRequest{
		Repo:         repo,
		WorktreePath: sess.BuilderDir(),
		BranchRef:    sess.BranchRef(),
		StartSHA:     task.BaseSHA,
		TributaryID:  "trib-01",
		AttemptID:    "att-0001-abc",
	})
	must(t, err)
	if ownDup.AttemptIDMatched {
		t.Fatalf("duplicate conflicting DFS-Attempt-ID trailers must not match: %+v", ownDup)
	}
}

func TestInspectWorktreeOwnershipDirtyDetachedWrongBranchMissingAndNonAncestor(t *testing.T) {
	t.Run("dirty-readonly", func(t *testing.T) {
		repo, out, task := fixtureRepo(t, nil)
		mgr := NewGitManager(nil)
		sess, err := mgr.Prepare(t.Context(), repo, out, "own-dirty", task)
		must(t, err)
		put(t, sess.BuilderDir(), "src/app.ts", "dirty\n")
		put(t, sess.BuilderDir(), "extra.txt", "untracked\n")
		before := gitTest(t, sess.BuilderDir(), "status", "--porcelain=v1")

		own, err := mgr.InspectWorktreeOwnership(t.Context(), OwnershipCheckRequest{
			Repo:         repo,
			WorktreePath: sess.BuilderDir(),
			BranchRef:    sess.BranchRef(),
			StartSHA:     task.BaseSHA,
			TributaryID:  "trib-01",
			AttemptID:    "att-01",
		})
		must(t, err)
		after := gitTest(t, sess.BuilderDir(), "status", "--porcelain=v1")
		if before != after {
			t.Fatalf("ownership probe mutated git status:\nbefore=%q\nafter=%q", before, after)
		}
		if own.Clean || !slices.Equal(own.DirtyPaths, []string{"extra.txt", "src/app.ts"}) {
			t.Fatalf("expected dirty paths [extra.txt src/app.ts], got %+v", own)
		}
	})

	t.Run("detached-and-wrong-branch", func(t *testing.T) {
		repo, out, task := fixtureRepo(t, nil)
		mgr := NewGitManager(nil)
		sess, err := mgr.Prepare(t.Context(), repo, out, "own-branch", task)
		must(t, err)

		gitTest(t, sess.BuilderDir(), "checkout", "--detach", task.BaseSHA)
		ownDetached, err := mgr.InspectWorktreeOwnership(t.Context(), OwnershipCheckRequest{
			Repo:         repo,
			WorktreePath: sess.BuilderDir(),
			BranchRef:    sess.BranchRef(),
			StartSHA:     task.BaseSHA,
		})
		must(t, err)
		if !ownDetached.DetachedHEAD || ownDetached.BranchRef != "HEAD" {
			t.Fatalf("expected detached HEAD, got %+v", ownDetached)
		}

		gitTest(t, sess.BuilderDir(), "checkout", "-b", "other-branch")
		ownWrong, err := mgr.InspectWorktreeOwnership(t.Context(), OwnershipCheckRequest{
			Repo:         repo,
			WorktreePath: sess.BuilderDir(),
			BranchRef:    sess.BranchRef(),
			StartSHA:     task.BaseSHA,
		})
		must(t, err)
		if ownWrong.DetachedHEAD || ownWrong.BranchRef != "refs/heads/other-branch" {
			t.Fatalf("expected wrong branch refs/heads/other-branch, got %+v", ownWrong)
		}
	})

	t.Run("missing-worktree", func(t *testing.T) {
		repo, _, task := fixtureRepo(t, nil)
		mgr := NewGitManager(nil)
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		own, err := mgr.InspectWorktreeOwnership(t.Context(), OwnershipCheckRequest{
			Repo:         repo,
			WorktreePath: missing,
			BranchRef:    "refs/heads/dfs/wb-missing",
			StartSHA:     task.BaseSHA,
		})
		must(t, err)
		if own.Exists {
			t.Fatalf("expected Exists=false for missing worktree, got %+v", own)
		}
	})

	t.Run("non-ancestor-rewritten-history", func(t *testing.T) {
		repo, out, task := fixtureRepo(t, nil)
		mgr := NewGitManager(nil)
		sess, err := mgr.Prepare(t.Context(), repo, out, "own-orphan", task)
		must(t, err)
		gitTest(t, sess.BuilderDir(), "config", "user.email", "builder@example.org")
		gitTest(t, sess.BuilderDir(), "config", "user.name", "Builder")
		// 创建与 StartSHA 无共同祖先的孤立提交并保留预期分支名。
		gitTest(t, sess.BuilderDir(), "checkout", "--orphan", "tmp-orphan")
		put(t, sess.BuilderDir(), "orphan.txt", "rewritten\n")
		gitTest(t, sess.BuilderDir(), "add", "orphan.txt")
		gitTest(t, sess.BuilderDir(), "commit", "-m", "orphan root")
		orphanSHA := gitTest(t, sess.BuilderDir(), "rev-parse", "HEAD")
		branchName := strings.TrimPrefix(sess.BranchRef(), "refs/heads/")
		gitTest(t, sess.BuilderDir(), "branch", "-f", branchName, orphanSHA)
		gitTest(t, sess.BuilderDir(), "checkout", branchName)

		own, err := mgr.InspectWorktreeOwnership(t.Context(), OwnershipCheckRequest{
			Repo:         repo,
			WorktreePath: sess.BuilderDir(),
			BranchRef:    sess.BranchRef(),
			StartSHA:     task.BaseSHA,
		})
		must(t, err)
		if !own.Clean || own.StartIsAncestor || own.HeadSHA != orphanSHA {
			t.Fatalf("expected non-ancestor rewritten history, got %+v", own)
		}
		obs := workflow.DecideRecoveryDisposition(own.ToProbeFacts())
		if obs.Disposition != workflow.RecoveryNeedsConfirmation || obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation without claim for orphan history, got %+v", obs)
		}
	})
}

func TestFormatCommitMessageWithTrailersSanitizesNewlines(t *testing.T) {
	msg := FormatCommitMessageWithTrailers("subject\n", []CommitTrailer{
		{Key: "DFS-Attempt-ID", Value: "att-1\nforged: evil"},
		{Key: "", Value: "ignored"},
	})
	if strings.Contains(msg, "\nforged: evil") {
		t.Fatalf("newline injection was not sanitized: %q", msg)
	}
	if !strings.Contains(msg, "DFS-Attempt-ID: att-1 forged: evil") {
		t.Fatalf("unexpected formatted message: %q", msg)
	}
	_ = os.ErrNotExist
}

type recordingProcRunner struct {
	args   []string
	stderr string
	err    error
}

func (r *recordingProcRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	r.args = slices.Clone(spec.Args)
	if r.stderr != "" && spec.Stderr != nil {
		_, _ = io.WriteString(spec.Stderr, r.stderr)
	}
	if r.err != nil {
		return proc.Result{ExitCode: 128, Exited: true}, r.err
	}
	return proc.Result{ExitCode: 0, Exited: true}, nil
}

func TestGitBytesNoOptionalLocksAndIncludesStderr(t *testing.T) {
	rec := &recordingProcRunner{
		stderr: "fatal: Unable to create 'index.lock': File exists.\n",
		err:    errors.New("exit status 128"),
	}
	mgr := NewGitManager(rec)
	_, err := mgr.gitBytes(t.Context(), t.TempDir(), "add", "-A", "--", ".")
	if err == nil {
		t.Fatal("expected error from recording runner")
	}
	if !slices.Contains(rec.args, "--no-optional-locks") {
		t.Fatalf("expected --no-optional-locks in git args, got %v", rec.args)
	}
	if !strings.Contains(err.Error(), "index.lock") {
		t.Fatalf("expected stderr detail preserved in error, got %q", err.Error())
	}
}
