package trial

import (
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func put(t *testing.T, d, f, s string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(d, f), []byte(s), 0o600))
}
func gitTest(t *testing.T, d string, args ...string) string {
	t.Helper()
	bin, err := GitPath()
	if err != nil {
		t.Fatalf("resolve git: %v", err)
	}
	c := exec.Command(bin, args...)
	c.Dir = d
	v, e := c.CombinedOutput()
	if e != nil {
		t.Fatalf("%v %s", e, v)
	}
	return strings.TrimSpace(string(v))
}

const fixed = "package p\nfunc F()int{return 2}\n"

func fixture(t *testing.T) (string, string, workflow.Task) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("USERPROFILE", root)
	t.Setenv("HOME", root)
	d := filepath.Join(root, "repo")
	must(t, os.Mkdir(d, 0700))
	g := func(args ...string) string { return gitTest(t, d, args...) }
	g("init", "-b", "main")
	g("config", "user.email", "test@example.org")
	g("config", "user.name", "Trial")
	put(t, d, "go.mod", "module example.org/p\n\ngo 1.26\n")
	put(t, d, ".gitignore", "junk\n")
	put(t, d, "p.go", "package p\nfunc F()int{return 0}\n")
	put(t, d, "p_test.go", "package p\nimport \"testing\"\nfunc TestF(t *testing.T){if F()!=2{t.Fatal(F())}}\n")
	g("add", ".")
	g("commit", "-m", "base")
	base := g("rev-parse", "HEAD")
	g("switch", "-c", "seed")
	put(t, d, "p.go", "package p\nfunc F()int{return 1}\n")
	g("commit", "-am", "seed")
	a := g("rev-parse", "HEAD")
	g("switch", "main")
	return d, filepath.Join(root, "out"), workflow.Task{SchemaVersion: 1, Revision: "1", Brief: "fix", Acceptance: "pass", ADR: "adr", Plan: "plan", BaseSHA: base, SeedSHA: a, EditPath: "p.go", Package: "example.org/p", Test: "TestF"}
}
func prepared(t *testing.T) *Workspace {
	t.Helper()
	d, out, task := fixture(t)
	w, e := Prepare(t.Context(), d, out, "unit", task)
	must(t, e)
	return w
}
func key(w *Workspace, n int) workflow.Key {
	return workflow.Key{RunID: w.RunID, SpecSHA256: strings.Repeat("d", 64), Attempt: n, Candidate: w.parent}
}
func TestIsolation(t *testing.T) {
	w := prepared(t)
	ctx := t.Context()
	a := w.parent
	if _, e := w.Commit(ctx, a); e == nil {
		t.Fatal("empty")
	}
	put(t, w.Builder, "p.go", fixed)
	gitTest(t, w.Source, "branch", "-f", "seed", w.Task.BaseSHA)
	dir, e := w.Checkout(ctx, key(w, 1))
	must(t, e)
	must(t, w.CheckClean(ctx, dir, a))
	if _, e = w.Checkout(ctx, key(w, 1)); e == nil {
		t.Fatal("reuse")
	}
	if e = w.CheckClean(ctx, w.Source, a); e == nil {
		t.Fatal("source")
	}
	b, e := w.Commit(ctx, a)
	must(t, e)
	if gitTest(t, w.Builder, "rev-parse", "HEAD^") != a || a == b {
		t.Fatal(b)
	}
	dir, e = w.Checkout(ctx, key(w, 2))
	must(t, e)
	put(t, dir, "junk", "x")
	if w.CheckClean(ctx, dir, b) == nil {
		t.Fatal("ignored")
	}
}
func TestUnsafeGit(t *testing.T) {
	d, out, task := fixture(t)
	ctx := t.Context()
	for _, s := range []string{"seed", task.SeedSHA[:9], gitTest(t, d, "rev-parse", "HEAD^{tree}"), task.BaseSHA, strings.Repeat("a", 40)} {
		q := task
		q.SeedSHA = s
		if _, e := Prepare(ctx, d, out, "bad", q); e == nil {
			t.Fatal(s)
		}
	}
	if _, e := Prepare(ctx, d, filepath.Join(d, "out"), "x", task); e == nil {
		t.Fatal("overlap")
	}
	w, e := Prepare(ctx, d, out, "unit", task)
	must(t, e)
	put(t, w.Builder, "p.go", fixed)
	for _, file := range []string{"untracked", "junk", "p_test.go"} {
		t.Run(file, func(t *testing.T) {
			w := prepared(t)
			put(t, w.Builder, "p.go", fixed)
			put(t, w.Builder, file, "x")
			if _, e := w.Commit(ctx, w.parent); e == nil {
				t.Fatal(file)
			}
		})
	}
	gitTest(t, d, "config", "core.hooksPath", filepath.Join(d, ".git", "hooks"))
	hook := filepath.Join(d, ".git", "hooks", "pre-commit")
	must(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700))
	if _, e = w.Commit(ctx, w.parent); e == nil || gitTest(t, w.Builder, "rev-parse", "HEAD") != task.SeedSHA {
		t.Fatal("hook")
	}
}

func TestParentAndDrift(t *testing.T) {
	d, out, task := fixture(t)
	ctx := t.Context()
	tree := gitTest(t, d, "rev-parse", task.SeedSHA+"^{tree}")
	merge := gitTest(t, d, "commit-tree", tree, "-p", task.BaseSHA, "-p", task.SeedSHA, "-m", "merge")
	q := task
	q.SeedSHA = merge
	if _, e := Prepare(ctx, d, out, "multi", q); e == nil {
		t.Fatal("merge")
	}
	w, e := Prepare(ctx, d, out, "drift", task)
	must(t, e)
	dir, e := w.Checkout(ctx, key(w, 1))
	must(t, e)
	gitTest(t, dir, "switch", "--detach", task.BaseSHA)
	if w.CheckClean(ctx, dir, task.SeedSHA) == nil {
		t.Fatal("drift")
	}
	gitTest(t, w.Builder, "commit", "--allow-empty", "-m", "unexpected")
	put(t, w.Builder, "p.go", fixed)
	if _, e = w.Commit(ctx, w.parent); e == nil {
		t.Fatal("private commit")
	}
}

func TestRedirectedGitConfig(t *testing.T) {
	d, out, q := fixture(t)
	for _, name := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT"} {
		t.Run(name, func(t *testing.T) {
			if name == "GIT_CONFIG_COUNT" {
				t.Setenv(name, "1")
				t.Setenv("GIT_CONFIG_KEY_0", "core.hooksPath")
				t.Setenv("GIT_CONFIG_VALUE_0", filepath.Dir(out))
			} else {
				t.Setenv(name, filepath.Join(filepath.Dir(out), "other"))
			}
			if _, e := Prepare(t.Context(), d, out+name, "env"+name, q); e == nil || !strings.Contains(e.Error(), "GIT_CONFIG") {
				t.Fatalf("not rejected before git: %v", e)
			}
			if _, e := os.Stat(out + name); !os.IsNotExist(e) {
				t.Fatal("output created")
			}
		})
	}
}

// Git can print a different spelling for the same directory (for example,
// an expanded path instead of a short Windows path). Keep checking identity.
func TestWorkspaceAcceptsEquivalentDirectorySpelling(t *testing.T) {
	w := prepared(t)
	original := w.Common
	w.Common += string(os.PathSeparator) + "."
	alias := w.Builder + string(os.PathSeparator) + "."
	branch := "refs/heads/codex/trial-" + w.RunID
	must(t, w.check(t.Context(), alias, w.Parent(), branch, true))

	if err := w.check(t.Context(), alias, strings.Repeat("f", 40), branch, true); err == nil {
		t.Fatal("wrong HEAD must not be accepted")
	}
	if err := w.check(t.Context(), alias, w.Parent(), "refs/heads/other", true); err == nil {
		t.Fatal("wrong branch must not be accepted")
	}
	w.Common = t.TempDir()
	if err := w.check(t.Context(), alias, w.Parent(), branch, true); err == nil {
		t.Fatal("a different common Git directory must not be accepted")
	}
	w.Common = original
	put(t, w.Builder, "unexpected", "dirty")
	if err := w.check(t.Context(), alias, w.Parent(), branch, true); err == nil {
		t.Fatal("dirty worktree must not be accepted")
	}
}

func TestGitPathCachesLookupAndInvalidatesOnPATHChange(t *testing.T) {
	lookupMu.Lock()
	origLookPath := lookPathFunc
	lookupCache = map[string]lookupEntry{}
	var calls atomic.Int32
	lookPathFunc = func(file string) (string, error) {
		calls.Add(1)
		return origLookPath(file)
	}
	lookupMu.Unlock()
	t.Cleanup(func() {
		lookupMu.Lock()
		lookPathFunc = origLookPath
		lookupCache = map[string]lookupEntry{}
		lookupMu.Unlock()
	})

	first, err := GitPath()
	if err != nil {
		t.Fatalf("GitPath() failed: %v", err)
	}
	if !filepath.IsAbs(first) {
		t.Fatalf("GitPath() = %q, want absolute path", first)
	}
	for i := 0; i < 4; i++ {
		got, err := GitPath()
		if err != nil {
			t.Fatalf("cached GitPath() #%d failed: %v", i+1, err)
		}
		if got != first {
			t.Fatalf("cached GitPath() #%d = %q, want %q", i+1, got, first)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("lookPath called %d times for identical PATH/PATHEXT, want 1", got)
	}

	t.Run("invalidates_on_PATHEXT_change", func(t *testing.T) {
		t.Setenv("PATHEXT", os.Getenv("PATHEXT")+";.DFS_DUMMY")
		got, err := GitPath()
		if err != nil {
			t.Fatalf("GitPath() with modified PATHEXT failed: %v", err)
		}
		if got != first {
			t.Fatalf("GitPath() with modified PATHEXT = %q, want %q", got, first)
		}
	})
	if got := calls.Load(); got != 2 {
		t.Fatalf("lookPath called %d times after PATHEXT change, want 2", got)
	}

	t.Run("invalidates_on_PATH_change_without_negative_cache", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if got, err := GitPath(); err == nil {
			t.Fatalf("GitPath() with empty PATH dir = %q, want error", got)
		}
		if got, err := GitPath(); err == nil {
			t.Fatalf("second GitPath() with empty PATH dir = %q, want error", got)
		}
	})
	if got := calls.Load(); got != 4 {
		t.Fatalf("lookPath called %d times after two failed PATH lookups, want 4", got)
	}

	restored, err := GitPath()
	if err != nil {
		t.Fatalf("GitPath() after PATH restore failed: %v", err)
	}
	if restored != first {
		t.Fatalf("GitPath() after PATH restore = %q, want %q", restored, first)
	}
}
