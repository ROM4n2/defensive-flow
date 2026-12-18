package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const fixedGo = "package p\nfunc F()int{return 2}\n"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, dir, rel, content string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o600))
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	bin, err := proc.CachedLookPath("git")
	if err != nil {
		t.Fatalf("resolve git: %v", err)
	}
	c := exec.Command(bin, args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func fixtureRepo(t *testing.T) (repo, out string, task workflow.Task) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("USERPROFILE", root)
	t.Setenv("HOME", root)
	repo = filepath.Join(root, "repo")
	must(t, os.Mkdir(repo, 0o700))
	g := func(args ...string) string { return gitTest(t, repo, args...) }
	g("init", "-b", "main")
	g("config", "user.email", "test@example.org")
	g("config", "user.name", "Workspace")
	put(t, repo, "go.mod", "module example.org/p\n\ngo 1.26\n")
	put(t, repo, ".gitignore", "junk\n")
	put(t, repo, "p.go", "package p\nfunc F()int{return 0}\n")
	put(t, repo, "p_test.go", "package p\nimport \"testing\"\nfunc TestF(t *testing.T){if F()!=2{t.Fatal(F())}}\n")
	g("add", ".")
	g("commit", "-m", "base")
	base := g("rev-parse", "HEAD")

	g("switch", "-c", "seed")
	put(t, repo, "p.go", "package p\nfunc F()int{return 1}\n")
	g("commit", "-am", "seed")
	seed := g("rev-parse", "HEAD")
	g("switch", "main")

	out = filepath.Join(root, "out")
	must(t, os.Mkdir(out, 0o700))
	task = workflow.Task{
		SchemaVersion: 1,
		Revision:      "1",
		Brief:         "fix",
		Acceptance:    "pass",
		ADR:           "adr",
		Plan:          "plan",
		BaseSHA:       base,
		SeedSHA:       seed,
		EditPath:      "p.go",
		Package:       "example.org/p",
		Test:          "TestF",
	}
	raw, err := json.MarshalIndent(task, "", "  ")
	must(t, err)
	put(t, out, "task.json", string(raw))
	return repo, out, task
}

func TestInspectPrepareOpenCommitCheckout(t *testing.T) {
	mgr := NewGitManager(nil)
	repo, out, task := fixtureRepo(t)
	ctx := t.Context()

	head, err := mgr.InspectRepo(ctx, repo)
	must(t, err)
	if !head.Clean || !head.HasGoMod || head.HeadSHA != task.BaseSHA || len(head.EditPaths) != 1 || head.EditPaths[0] != "p.go" {
		t.Fatalf("unexpected head: %+v", head)
	}

	sess, err := mgr.Prepare(ctx, repo, out, "ws-1", task)
	must(t, err)
	if sess.Parent() != task.SeedSHA {
		t.Fatalf("expected parent %s, got %s", task.SeedSHA, sess.Parent())
	}

	// 无改动提交应返回 ErrNoEdit。
	if _, err := sess.Commit(ctx, sess.Parent()); !errors.Is(err, ErrNoEdit) {
		t.Fatalf("expected ErrNoEdit, got %v", err)
	}

	// 跨调用 Open 恢复会话并核对工作树身份。
	reopened, err := mgr.Open(ctx, out, task.SeedSHA, 1)
	must(t, err)
	must(t, reopened.CheckSource(ctx))
	must(t, reopened.CheckBuilder(ctx, task.SeedSHA))

	// 独立 detached 检出与洁净校验。
	k1 := workflow.Key{RunID: "ws-1", SpecSHA256: strings.Repeat("d", 64), Attempt: 1, Candidate: task.SeedSHA}
	dir1, err := reopened.Checkout(ctx, k1)
	must(t, err)
	must(t, reopened.CheckClean(ctx, dir1, task.SeedSHA))
	if _, err := reopened.Checkout(ctx, k1); err == nil {
		t.Fatal("expected duplicate checkout to fail")
	}

	// 修改并提交单文件后，验证新提交和 round 2 检出。
	put(t, reopened.BuilderDir(), "p.go", fixedGo)
	cand2, err := reopened.Commit(ctx, task.SeedSHA)
	must(t, err)
	if cand2 == task.SeedSHA || gitTest(t, reopened.BuilderDir(), "rev-parse", "HEAD^") != task.SeedSHA {
		t.Fatalf("unexpected candidate %s", cand2)
	}
	k2 := workflow.Key{RunID: "ws-1", SpecSHA256: strings.Repeat("d", 64), Attempt: 2, Candidate: cand2}
	dir2, err := reopened.Checkout(ctx, k2)
	must(t, err)
	put(t, dir2, "junk", "dirty")
	if err := reopened.CheckClean(ctx, dir2, cand2); err == nil {
		t.Fatal("expected ignored file drift to fail CheckClean")
	}
	// 确认 workspace.local.json 可被规范解码。
	raw, err := evidence.ReadRegular(out, "workspace.local.json")
	must(t, err)
	var meta gitSession
	must(t, evidence.DecodeCanonical(raw, &meta))
	if meta.RunID != "ws-1" || meta.RootDir != sess.Root() {
		t.Fatalf("unexpected workspace.local.json: %+v", meta)
	}
}

func TestCommitRejectsUnsafeChangesAndGitEnv(t *testing.T) {
	mgr := NewGitManager(nil)
	ctx := t.Context()

	for _, extra := range []string{"untracked", "junk", "p_test.go"} {
		t.Run(extra, func(t *testing.T) {
			repo, out, task := fixtureRepo(t)
			sess, err := mgr.Prepare(ctx, repo, out, "unsafe", task)
			must(t, err)
			put(t, sess.BuilderDir(), "p.go", fixedGo)
			put(t, sess.BuilderDir(), extra, "x")
			if _, err := sess.Commit(ctx, sess.Parent()); err == nil {
				t.Fatalf("expected commit with %s to fail", extra)
			}
		})
	}

	t.Run("forbidden_git_env", func(t *testing.T) {
		repo, out, task := fixtureRepo(t)
		t.Setenv("GIT_CONFIG_PARAMETERS", "'core.hooksPath=/tmp/bad'")
		if _, err := mgr.Prepare(ctx, repo, out, "env", task); err == nil || !strings.Contains(err.Error(), "GIT_CONFIG") {
			t.Fatalf("expected GIT_CONFIG rejection, got %v", err)
		}
		if _, err := mgr.InspectRepo(ctx, repo); err == nil || !strings.Contains(err.Error(), "GIT_CONFIG") {
			t.Fatalf("expected InspectRepo GIT_CONFIG rejection, got %v", err)
		}
	})
}

func TestEquivalentDirectorySpelling(t *testing.T) {
	mgr := NewGitManager(nil)
	repo, out, task := fixtureRepo(t)
	ctx := t.Context()
	sess, err := mgr.Prepare(ctx, repo, out, "spell", task)
	must(t, err)
	gs := sess.(*gitSession)
	origCommon := gs.Common
	gs.Common += string(os.PathSeparator) + "."
	alias := gs.Builder + string(os.PathSeparator) + "."
	branch := "refs/heads/codex/trial-" + gs.RunID
	must(t, gs.check(ctx, alias, gs.Parent(), branch, true))
	if err := gs.check(ctx, alias, strings.Repeat("f", 40), branch, true); err == nil {
		t.Fatal("wrong HEAD must fail")
	}
	gs.Common = origCommon
}

func TestReadCommitDiffAllModes(t *testing.T) {
	mgr := NewGitManager(nil)
	ctx := t.Context()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	must(t, os.Mkdir(repo, 0o700))
	g := func(args ...string) string { return gitTest(t, repo, args...) }
	g("init", "-b", "main")
	g("config", "user.email", "test@example.org")
	g("config", "user.name", "Diff")

	put(t, repo, "a.go", "package p\nfunc A() int { return 0 }\n")
	put(t, repo, "note.txt", "line1\nline2\nline3\nline4\nline5\nline6\n")
	must(t, os.WriteFile(filepath.Join(repo, "bin.dat"), []byte{0, 1, 2, 0}, 0o600))
	g("add", ".")
	g("commit", "-m", "base")
	base := g("rev-parse", "HEAD")

	g("mv", "note.txt", "renamed.txt")
	put(t, repo, "a.go", "package p\nfunc A() int { return 1 }\n")
	put(t, repo, "renamed.txt", "line1\nline2\nline3\nline4\nline5\nline6\nprefix-中文😀-suffix\n")
	must(t, os.WriteFile(filepath.Join(repo, "bin.dat"), []byte{0, 1, 9, 0}, 0o600))
	g("add", ".")
	g("commit", "-m", "tip")
	tip := g("rev-parse", "HEAD")

	// 工作区脏改动不得泄漏。
	put(t, repo, "a.go", "package p\nfunc Dirty() {}\n")
	put(t, repo, "untracked.txt", "SECRET\n")

	full, err := mgr.ReadCommitDiff(ctx, repo, base, tip, DiffOptions{})
	must(t, err)
	if strings.Contains(full.Patch, "Dirty") || strings.Contains(full.Patch, "SECRET") {
		t.Fatal("leaked dirty worktree")
	}
	if len(full.Files) != 3 {
		t.Fatalf("expected 3 files, got %+v", full.Files)
	}

	statOnly, err := mgr.ReadCommitDiff(ctx, repo, base, tip, DiffOptions{StatOnly: true})
	must(t, err)
	if statOnly.Patch != "" || statOnly.TotalBytes != 0 || statOnly.Truncated {
		t.Fatalf("expected empty patch in stat-only mode, got %+v", statOnly)
	}

	filtered, err := mgr.ReadCommitDiff(ctx, repo, base, tip, DiffOptions{FilterPath: "a.go"})
	must(t, err)
	if len(filtered.Files) != 1 || filtered.Files[0].Path != "a.go" {
		t.Fatalf("unexpected filtered files: %+v", filtered.Files)
	}

	// 非法路径与选项注入防护。
	for _, bad := range []string{"..", "../a.go", ".", "/etc/passwd", `a\b.go`, "a\nb.go"} {
		if _, err := mgr.ReadCommitDiff(ctx, repo, base, tip, DiffOptions{FilterPath: bad}); err == nil {
			t.Fatalf("expected bad path %q to fail", bad)
		}
	}

	// UTF-8 多字节截断安全。
	emojiIdx := strings.Index(full.Patch, "😀")
	if emojiIdx < 0 {
		t.Fatal("missing emoji in patch")
	}
	trunc, err := mgr.ReadCommitDiff(ctx, repo, base, tip, DiffOptions{MaxBytes: int64(emojiIdx + 2)})
	must(t, err)
	if !trunc.Truncated || !utf8.ValidString(trunc.Patch) || int64(len(trunc.Patch)) > int64(emojiIdx+2) {
		t.Fatalf("bad utf8 truncation: %+v", trunc)
	}
}
