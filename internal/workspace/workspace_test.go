package workspace

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	must(t, os.MkdirAll(filepath.Dir(full), 0o700))
	must(t, os.WriteFile(full, []byte(content), 0o600))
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

func fixtureRepo(t *testing.T, scope []string) (repo, out string, task workflow.Task) {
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
	put(t, repo, "README.md", "# Demo\n")
	put(t, repo, ".gitignore", "junk\n")
	put(t, repo, "src/app.ts", "export const v = 0;\n")
	put(t, repo, "src/old.ts", "export const old = true;\n")
	put(t, repo, "docs/guide.md", "guide\n")
	g("add", ".")
	g("commit", "-m", "base")
	base := g("rev-parse", "HEAD")

	out = filepath.Join(root, "out")
	must(t, os.Mkdir(out, 0o700))
	task = workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "multi-file edit",
		Acceptance:    "pass",
		BaseSHA:       base,
		Scope:         scope,
		Verify: workflow.VerifySpec{
			Kind:    workflow.VerifyKindCommand,
			Command: []string{"echo", "ok"},
		},
		Roles: workflow.RoleBindings{
			Planner: "agy-acp",
			Builder: "opencode-acp",
		},
	}
	raw, err := json.MarshalIndent(task, "", "  ")
	must(t, err)
	put(t, out, "task.json", string(raw))
	return repo, out, task
}

func TestInspectGenericRepoWithoutGoMod(t *testing.T) {
	mgr := NewGitManager(nil)
	repo, _, task := fixtureRepo(t, nil)

	head, err := mgr.InspectRepo(t.Context(), repo)
	must(t, err)
	if !head.Clean || head.HasGoMod || head.HeadSHA != task.BaseSHA {
		t.Fatalf("unexpected generic repo head: %+v", head)
	}
	if !slices.Contains(head.EditPaths, "src/app.ts") || !slices.Contains(head.EditPaths, "README.md") {
		t.Fatalf("expected non-Go files in EditPaths, got %+v", head.EditPaths)
	}
}

func TestMultiFileCommitWithAndWithoutScope(t *testing.T) {
	mgr := NewGitManager(nil)
	ctx := t.Context()

	t.Run("no_scope_allows_add_modify_delete", func(t *testing.T) {
		repo, out, task := fixtureRepo(t, nil)
		sess, err := mgr.Prepare(ctx, repo, out, "mf-open", task)
		must(t, err)

		// 无改动应返回 ErrNoEdit。
		if _, err := sess.Commit(ctx, sess.Parent(), "noop"); !errors.Is(err, ErrNoEdit) {
			t.Fatalf("expected ErrNoEdit, got %v", err)
		}

		// 同时修改、新增、删除多个文件。
		put(t, sess.BuilderDir(), "src/app.ts", "export const v = 2;\n")
		put(t, sess.BuilderDir(), "src/new.ts", "export const n = 1;\n")
		put(t, sess.BuilderDir(), "docs/notes.md", "updated\n")
		must(t, os.Remove(filepath.Join(sess.BuilderDir(), "src/old.ts")))

		cand, err := sess.Commit(ctx, task.BaseSHA, "feat: multi file update")
		must(t, err)
		if cand == task.BaseSHA || gitTest(t, sess.BuilderDir(), "rev-parse", "HEAD^") != task.BaseSHA {
			t.Fatalf("expected single-parent candidate commit, got %s", cand)
		}

		// 跨调用 Open 恢复会话并 detached 检出。
		reopened, err := mgr.Open(ctx, out, cand, 1)
		must(t, err)
		k1 := workflow.Key{RunID: "mf-open", SpecSHA256: strings.Repeat("d", 64), Attempt: 1, Candidate: cand}
		dir1, err := reopened.Checkout(ctx, k1)
		must(t, err)
		must(t, reopened.CheckClean(ctx, dir1, cand))
		put(t, dir1, "junk", "dirty")
		if err := reopened.CheckClean(ctx, dir1, cand); err == nil {
			t.Fatal("expected dirty verify worktree to fail CheckClean")
		}
		// 确认 workspace.local.json 可规范解码。
		raw, err := evidence.ReadRegular(out, "workspace.local.json")
		must(t, err)
		var meta gitSession
		must(t, evidence.DecodeCanonical(raw, &meta))
		if meta.RunID != "mf-open" || meta.RootDir != sess.Root() {
			t.Fatalf("unexpected workspace.local.json: %+v", meta)
		}
	})

	t.Run("scope_allows_matching_and_rejects_outside", func(t *testing.T) {
		repo, out, task := fixtureRepo(t, []string{"src"})
		sess, err := mgr.Prepare(ctx, repo, out, "mf-scope", task)
		must(t, err)

		// 仅改动 src/ 内文件 -> 成功。
		put(t, sess.BuilderDir(), "src/app.ts", "export const v = 3;\n")
		put(t, sess.BuilderDir(), "src/helper.ts", "export const h = 1;\n")
		cand1, err := sess.Commit(ctx, task.BaseSHA, "feat: scoped update")
		must(t, err)

		// 越界修改 docs/guide.md -> 必须被拒绝并返回 ErrScopeViolation。
		put(t, sess.BuilderDir(), "docs/guide.md", "unauthorized\n")
		if _, err := sess.Commit(ctx, cand1, "bad commit"); !errors.Is(err, ErrScopeViolation) {
			t.Fatalf("expected ErrScopeViolation, got %v", err)
		}
		if err != nil && !strings.Contains(err.Error(), "docs/guide.md") {
			t.Fatalf("expected violating path in error, got %v", err)
		}
	})

	t.Run("rejects_agent_self_commit_head_drift", func(t *testing.T) {
		repo, out, task := fixtureRepo(t, nil)
		sess, err := mgr.Prepare(ctx, repo, out, "mf-drift", task)
		must(t, err)

		put(t, sess.BuilderDir(), "src/app.ts", "export const v = 99;\n")
		gitTest(t, sess.BuilderDir(), "config", "user.email", "agent@example.org")
		gitTest(t, sess.BuilderDir(), "config", "user.name", "Agent")
		gitTest(t, sess.BuilderDir(), "add", "src/app.ts")
		gitTest(t, sess.BuilderDir(), "commit", "-m", "rogue self commit")

		if _, err := sess.Commit(ctx, task.BaseSHA, "should fail"); err == nil {
			t.Fatal("expected HEAD drift from agent self-commit to be rejected")
		}
	})
}

func TestCommitRejectsForbiddenGitEnv(t *testing.T) {
	mgr := NewGitManager(nil)
	repo, out, task := fixtureRepo(t, nil)
	t.Setenv("GIT_CONFIG_PARAMETERS", "'core.hooksPath=/tmp/bad'")
	if _, err := mgr.Prepare(t.Context(), repo, out, "env", task); err == nil || !strings.Contains(err.Error(), "GIT_CONFIG") {
		t.Fatalf("expected GIT_CONFIG rejection, got %v", err)
	}
	if _, err := mgr.InspectRepo(t.Context(), repo); err == nil || !strings.Contains(err.Error(), "GIT_CONFIG") {
		t.Fatalf("expected InspectRepo GIT_CONFIG rejection, got %v", err)
	}
}

func TestEquivalentDirectorySpelling(t *testing.T) {
	mgr := NewGitManager(nil)
	repo, out, task := fixtureRepo(t, nil)
	ctx := t.Context()
	sess, err := mgr.Prepare(ctx, repo, out, "spell", task)
	must(t, err)
	gs := sess.(*gitSession)
	origCommon := gs.Common
	gs.Common += string(os.PathSeparator) + "."
	alias := gs.Builder + string(os.PathSeparator) + "."
	branch := "refs/heads/dfs/wb-" + gs.RunID
	must(t, gs.check(ctx, alias, gs.Parent(), branch, true, false))
	if err := gs.check(ctx, alias, strings.Repeat("f", 40), branch, true, false); err == nil {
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

	for _, bad := range []string{"..", "../a.go", ".", "/etc/passwd", `a\b.go`, "a\nb.go"} {
		if _, err := mgr.ReadCommitDiff(ctx, repo, base, tip, DiffOptions{FilterPath: bad}); err == nil {
			t.Fatalf("expected bad path %q to fail", bad)
		}
	}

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

func TestReadCommitGraphBranchesAndLimit(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	must(t, os.Mkdir(repo, 0o700))
	g := func(args ...string) string { return gitTest(t, repo, args...) }
	g("init", "-b", "main")
	g("config", "user.email", "test@example.org")
	g("config", "user.name", "Graph")
	put(t, repo, "base.txt", "base\n")
	g("add", "base.txt")
	g("commit", "-m", "chore: base")
	mgr := NewGitManager(nil)

	base := g("rev-parse", "HEAD")
	g("checkout", "-b", "feat/topic")
	put(t, repo, "topic.txt", "topic\n")
	g("add", "topic.txt")
	g("commit", "-m", "feat: add topic")
	topicSHA := g("rev-parse", "HEAD")

	g("checkout", "main")
	put(t, repo, "main.txt", "main\n")
	g("add", "main.txt")
	g("commit", "-m", "chore: update main")

	graph, err := mgr.ReadCommitGraph(ctx, repo, GraphOptions{Limit: 10, IncludeAll: true, ExtraRefs: []string{topicSHA}})
	must(t, err)
	if graph.Branch != "main" || graph.Truncated || len(graph.Nodes) < 3 {
		t.Fatalf("unexpected graph: %+v", graph)
	}
	var sawTopic, sawBase bool
	for _, n := range graph.Nodes {
		if n.SHA == topicSHA {
			sawTopic = true
			if len(n.Parents) != 1 || n.Parents[0] != base {
				t.Fatalf("unexpected topic parents: %+v (want %s)", n.Parents, base)
			}
		}
		if n.SHA == base {
			sawBase = true
		}
	}
	if !sawTopic || !sawBase {
		t.Fatalf("expected topic and base nodes in graph: %+v", graph.Nodes)
	}

	limited, err := mgr.ReadCommitGraph(ctx, repo, GraphOptions{Limit: 1, IncludeAll: true})
	must(t, err)
	if !limited.Truncated || len(limited.Nodes) != 1 {
		t.Fatalf("expected truncated single node: %+v", limited)
	}
}

func TestReadCommitDetailBodyFilesAndPatch(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	must(t, os.Mkdir(repo, 0o700))
	g := func(args ...string) string { return gitTest(t, repo, args...) }
	g("init", "-b", "main")
	g("config", "user.email", "test@example.org")
	g("config", "user.name", "Detail")
	put(t, repo, "hello.txt", "line1\nline2\n")
	g("add", "hello.txt")
	g("commit", "-m", "feat: add hello\n\nSecond paragraph body\nwith detail.")
	sha := g("rev-parse", "HEAD")

	mgr := NewGitManager(nil)
	detail, err := mgr.ReadCommitDetail(ctx, repo, sha, 64*1024)
	must(t, err)
	if detail.SHA != sha || detail.Subject != "feat: add hello" {
		t.Fatalf("unexpected commit header: %+v", detail)
	}
	if !strings.Contains(detail.Body, "Second paragraph body") {
		t.Fatalf("expected multiline body, got %q", detail.Body)
	}
	if len(detail.Files) != 1 || detail.Files[0].Path != "hello.txt" || detail.Files[0].Additions != 2 {
		t.Fatalf("unexpected file stats: %+v", detail.Files)
	}
	if !strings.Contains(detail.Patch, "+line1") {
		t.Fatalf("expected unified patch content, got %q", detail.Patch)
	}
}
