package bridge

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func runGitBridgeTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestBridgeWorkingTreeDiffAndDiscard(t *testing.T) {
	repo := t.TempDir()
	runGitBridgeTest(t, repo, "init")
	runGitBridgeTest(t, repo, "config", "core.autocrlf", "false")
	runGitBridgeTest(t, repo, "config", "user.name", "Test")
	runGitBridgeTest(t, repo, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitBridgeTest(t, repo, "add", ".")
	runGitBridgeTest(t, repo, "commit", "-m", "init")

	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "u.txt"), []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	wb := NewWorkbenchService(app.NewService())
	resp := wb.ReadWorkingTreeDiff(app.WorkingTreeDiffRequest{Repo: repo})
	if resp.Error != nil || resp.Diff == nil {
		t.Fatalf("ReadWorkingTreeDiff failed: %+v", resp)
	}
	if len(resp.Diff.Files) != 2 || !strings.Contains(resp.Diff.Patch, "two") {
		t.Fatalf("unexpected working tree diff: files=%d patch=%q", len(resp.Diff.Files), resp.Diff.Patch)
	}

	// 拒绝路径逃逸。
	bad := wb.DiscardWorkingTreeFile(app.DiscardWorkingTreeFileRequest{Repo: repo, Path: "../x"})
	if bad.Error == nil {
		t.Fatal("expected error for ../x traversal")
	}

	// 放弃单个已跟踪文件后应恢复原状且仅剩未跟踪文件。
	disc := wb.DiscardWorkingTreeFile(app.DiscardWorkingTreeFileRequest{Repo: repo, Path: "a.txt"})
	if disc.Error != nil || disc.Diff == nil {
		t.Fatalf("DiscardWorkingTreeFile failed: %+v", disc)
	}
	if len(disc.Diff.Files) != 1 || disc.Diff.Files[0].Path != "u.txt" {
		t.Fatalf("expected only u.txt remaining, got %+v", disc.Diff.Files)
	}
	data, err := os.ReadFile(filepath.Join(repo, "a.txt"))
	if err != nil || string(data) != "one\n" {
		t.Fatalf("expected a.txt restored to one, got %q err=%v", string(data), err)
	}

	// 验证任意两个提交 SHA 的 PR 式对比（ReadRepoDiff）。
	headBefore := gitRevParse(t, repo, "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("three\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitBridgeTest(t, repo, "add", "a.txt")
	runGitBridgeTest(t, repo, "commit", "-m", "second")
	headAfter := gitRevParse(t, repo, "HEAD")

	if badSHA := wb.ReadRepoDiff(app.RepoDiffRequest{Repo: repo, FromSHA: "short", ToSHA: headAfter}); badSHA.Error == nil {
		t.Fatal("expected error for invalid short SHA")
	}
	cmpResp := wb.ReadRepoDiff(app.RepoDiffRequest{Repo: repo, FromSHA: headBefore, ToSHA: headAfter})
	if cmpResp.Error != nil || cmpResp.Diff == nil {
		t.Fatalf("ReadRepoDiff failed: %+v", cmpResp)
	}
	if len(cmpResp.Diff.Files) != 1 || !strings.Contains(cmpResp.Diff.Patch, "+three") {
		t.Fatalf("unexpected ReadRepoDiff result: %+v", cmpResp.Diff)
	}
}

func TestBridgeWorkingTreeDiscardUnderAutoCRLFTrue(t *testing.T) {
	repo := t.TempDir()
	runGitBridgeTest(t, repo, "init")
	runGitBridgeTest(t, repo, "config", "core.autocrlf", "true")
	runGitBridgeTest(t, repo, "config", "user.name", "Test")
	runGitBridgeTest(t, repo, "config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitBridgeTest(t, repo, "add", ".")
	runGitBridgeTest(t, repo, "commit", "-m", "init")

	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	wb := NewWorkbenchService(app.NewService())
	disc := wb.DiscardWorkingTreeFile(app.DiscardWorkingTreeFileRequest{Repo: repo, Path: "a.txt"})
	if disc.Error != nil || disc.Diff == nil {
		t.Fatalf("DiscardWorkingTreeFile failed under core.autocrlf=true: %+v", disc)
	}
	if len(disc.Diff.Files) != 0 {
		t.Fatalf("expected clean working tree after discard, got %+v", disc.Diff.Files)
	}
	data, err := os.ReadFile(filepath.Join(repo, "a.txt"))
	if err != nil {
		t.Fatalf("read restored a.txt failed: %v", err)
	}
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	if normalized != "one\n" {
		t.Fatalf("expected a.txt restored to one (LF-normalized), got raw=%q normalized=%q", string(data), normalized)
	}
}

func gitRevParse(t *testing.T, dir, ref string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", ref)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git rev-parse %s failed: %v\n%s", ref, err, string(out))
	}
	return strings.TrimSpace(string(out))
}
