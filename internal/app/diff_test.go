package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadWorkingTreeDiffDiscardAndRepoDiff(t *testing.T) {
	runParallel(t)
	repo, baseSHA := makeGitRepoFixture(t)
	svc, _, _ := newIsolatedCatalogService(t)
	ctx := t.Context()

	// 修改已有文件并新增未跟踪文件。
	helloPath := filepath.Join(repo, "hello.txt")
	if err := os.WriteFile(helloPath, []byte("hello world\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wt, err := svc.ReadWorkingTreeDiff(ctx, WorkingTreeDiffRequest{Repo: repo})
	if err != nil {
		t.Fatalf("ReadWorkingTreeDiff failed: %v", err)
	}
	if len(wt.Files) != 1 || wt.Files[0].Path != "hello.txt" {
		t.Fatalf("expected hello.txt modified, got %+v", wt.Files)
	}

	// 非法路径过滤应被拒绝。
	if _, err := svc.ReadWorkingTreeDiff(ctx, WorkingTreeDiffRequest{Repo: repo, Path: "../escape"}); err == nil {
		t.Fatal("expected traversal path rejected")
	}

	// 单文件回滚。
	if err := svc.DiscardWorkingTreeFile(ctx, DiscardWorkingTreeFileRequest{Repo: repo, Path: "hello.txt"}); err != nil {
		t.Fatalf("DiscardWorkingTreeFile failed: %v", err)
	}
	wtAfter, err := svc.ReadWorkingTreeDiff(ctx, WorkingTreeDiffRequest{Repo: repo})
	if err != nil || len(wtAfter.Files) != 0 {
		t.Fatalf("expected clean working tree after discard, got %+v err=%v", wtAfter, err)
	}

	// 提交一次变更并测试 ReadRepoDiff。
	if err := os.WriteFile(helloPath, []byte("second commit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, gerr := cmd.CombinedOutput()
		if gerr != nil {
			t.Fatalf("git %v failed: %v\n%s", args, gerr, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("add", "hello.txt")
	git("commit", "-m", "second")
	headSHA := git("rev-parse", "HEAD")

	diff, err := svc.ReadRepoDiff(ctx, RepoDiffRequest{Repo: repo, FromSHA: baseSHA, ToSHA: headSHA})
	if err != nil {
		t.Fatalf("ReadRepoDiff failed: %v", err)
	}
	if diff.FromSHA != baseSHA || diff.ToSHA != headSHA || len(diff.Files) != 1 || diff.Against != "compare" {
		t.Fatalf("unexpected RepoDiff: %+v", diff)
	}
	if _, err := svc.ReadRepoDiff(ctx, RepoDiffRequest{Repo: repo, FromSHA: "short", ToSHA: headSHA}); err == nil {
		t.Fatal("expected short SHA rejected")
	}
}
