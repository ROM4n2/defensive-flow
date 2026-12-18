package trial

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func initDiffRepo(t *testing.T) (repo string, base string, commitA string, commitB string) {
	t.Helper()
	root := t.TempDir()
	repo = filepath.Join(root, "repo")
	must(t, os.Mkdir(repo, 0o700))
	g := func(args ...string) string { return gitTest(t, repo, args...) }
	g("init", "-b", "main")
	g("config", "user.email", "test@example.org")
	g("config", "user.name", "Trial")

	put(t, repo, "go.mod", "module example.org/p\n\ngo 1.26\n")
	put(t, repo, "a.go", "package p\n\nfunc A() int {\n\treturn 0\n}\n")
	g("add", ".")
	g("commit", "-m", "base")
	base = g("rev-parse", "HEAD")

	put(t, repo, "a.go", "package p\n\nfunc A() int {\n\treturn 1\n}\n")
	put(t, repo, "b.go", "package p\n\nfunc B() int {\n\treturn 2\n}\n")
	g("add", ".")
	g("commit", "-m", "commit A")
	commitA = g("rev-parse", "HEAD")

	put(t, repo, "a.go", "package p\n\nfunc A() int {\n\treturn 2\n}\n\nfunc A2() int {\n\treturn 3\n}\n")
	put(t, repo, "c.txt", "hello from B\n")
	g("add", ".")
	g("commit", "-m", "commit B")
	commitB = g("rev-parse", "HEAD")

	return repo, base, commitA, commitB
}

func TestReadCommitDiffChain(t *testing.T) {
	repo, base, commitA, commitB := initDiffRepo(t)
	ctx := t.Context()

	full, err := ReadCommitDiff(ctx, repo, base, commitB, "", false, 0)
	must(t, err)
	if full.FromSHA != base || full.ToSHA != commitB {
		t.Fatalf("unexpected shas: %+v", full)
	}
	if full.Truncated {
		t.Fatalf("expected untruncated diff, got truncated=true")
	}
	if full.TotalBytes <= 0 || full.TotalBytes != int64(len(full.Patch)) {
		t.Fatalf("unexpected total bytes=%d len(patch)=%d", full.TotalBytes, len(full.Patch))
	}
	if len(full.Files) != 3 {
		t.Fatalf("expected 3 changed files in base..B, got %d: %+v", len(full.Files), full.Files)
	}
	byPath := make(map[string]DiffFileStat, len(full.Files))
	for _, f := range full.Files {
		byPath[f.Path] = f
	}
	if got := byPath["a.go"]; got.Status != "M" || got.Additions != 5 || got.Deletions != 1 || got.Binary {
		t.Fatalf("unexpected a.go stat: %+v", got)
	}
	if got := byPath["b.go"]; got.Status != "A" || got.Additions != 5 || got.Deletions != 0 || got.Binary {
		t.Fatalf("unexpected b.go stat: %+v", got)
	}
	if got := byPath["c.txt"]; got.Status != "A" || got.Additions != 1 || got.Deletions != 0 || got.Binary {
		t.Fatalf("unexpected c.txt stat: %+v", got)
	}
	for _, needle := range []string{"a.go", "b.go", "c.txt", "+func A2()", "+hello from B"} {
		if !strings.Contains(full.Patch, needle) {
			t.Fatalf("expected patch to contain %q, got:\n%s", needle, full.Patch)
		}
	}

	incr, err := ReadCommitDiff(ctx, repo, commitA, commitB, "", false, 0)
	must(t, err)
	if incr.FromSHA != commitA || incr.ToSHA != commitB {
		t.Fatalf("unexpected incremental shas: %+v", incr)
	}
	if len(incr.Files) != 2 {
		t.Fatalf("expected 2 changed files in A..B, got %d: %+v", len(incr.Files), incr.Files)
	}
	if strings.Contains(incr.Patch, "b.go") {
		t.Fatalf("expected A..B not to contain b.go from round 1, got:\n%s", incr.Patch)
	}
	if !strings.Contains(incr.Patch, "c.txt") || !strings.Contains(incr.Patch, "+hello from B") {
		t.Fatalf("expected A..B to contain c.txt, got:\n%s", incr.Patch)
	}

	same, err := ReadCommitDiff(ctx, repo, commitB, commitB, "", false, 0)
	must(t, err)
	if len(same.Files) != 0 || same.Patch != "" || same.Truncated || same.TotalBytes != 0 {
		t.Fatalf("expected empty diff for B..B, got %+v", same)
	}
}

func TestReadCommitDiffStatOnlyAndFilterPath(t *testing.T) {
	repo, base, _, commitB := initDiffRepo(t)
	ctx := t.Context()

	statOnly, err := ReadCommitDiff(ctx, repo, base, commitB, "", true, 0)
	must(t, err)
	if len(statOnly.Files) != 3 {
		t.Fatalf("expected 3 file stats, got %d", len(statOnly.Files))
	}
	if statOnly.Patch != "" || statOnly.Truncated || statOnly.TotalBytes != 0 {
		t.Fatalf("expected stat-only empty patch/total=0/truncated=false, got %+v", statOnly)
	}

	filtered, err := ReadCommitDiff(ctx, repo, base, commitB, "a.go", false, 0)
	must(t, err)
	if len(filtered.Files) != 1 || filtered.Files[0].Path != "a.go" {
		t.Fatalf("expected only a.go in filtered files, got %+v", filtered.Files)
	}
	if strings.Contains(filtered.Patch, "b.go") || strings.Contains(filtered.Patch, "c.txt") {
		t.Fatalf("expected filtered patch to exclude other files, got:\n%s", filtered.Patch)
	}
	if !strings.Contains(filtered.Patch, "a.go") {
		t.Fatalf("expected filtered patch to contain a.go, got:\n%s", filtered.Patch)
	}

	unchanged, err := ReadCommitDiff(ctx, repo, base, commitB, "go.mod", false, 0)
	must(t, err)
	if len(unchanged.Files) != 0 || unchanged.Patch != "" || unchanged.TotalBytes != 0 || unchanged.Truncated {
		t.Fatalf("expected empty diff for unchanged filterPath, got %+v", unchanged)
	}

	badPaths := []string{
		"..",
		"../a.go",
		"sub/../a.go",
		".",
		"/etc/passwd",
		"a/",
		`a\b.go`,
		`C:\temp\a.go`,
		`C:a.go`,
		"a\nb.go",
		"a\rb.go",
		"a\tb.go",
		"a\x00b.go",
		"a\x7fb.go",
	}
	for _, p := range badPaths {
		if _, err := ReadCommitDiff(ctx, repo, base, commitB, p, false, 0); err == nil {
			t.Fatalf("expected error for invalid filterPath %q", p)
		}
	}
}

func TestReadCommitDiffUTF8TruncationAndBounds(t *testing.T) {
	if DefaultDiffMaxBytes != 64*1024 || HardDiffMaxBytes != 256*1024 {
		t.Fatalf("unexpected diff size constants: default=%d hard=%d", DefaultDiffMaxBytes, HardDiffMaxBytes)
	}

	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	must(t, os.Mkdir(repo, 0o700))
	g := func(args ...string) string { return gitTest(t, repo, args...) }
	g("init", "-b", "main")
	g("config", "user.email", "test@example.org")
	g("config", "user.name", "Trial")
	put(t, repo, "note.txt", "header\n")
	g("add", ".")
	g("commit", "-m", "base")
	base := g("rev-parse", "HEAD")

	// 含 3 字节中文与 4 字节 emoji，验证在多字节 rune 任意中间字节截断均保持合法 UTF-8。
	put(t, repo, "note.txt", "header\nprefix-中文😀-suffix\n")
	g("add", ".")
	g("commit", "-m", "utf8")
	tip := g("rev-parse", "HEAD")

	ctx := t.Context()
	full, err := ReadCommitDiff(ctx, repo, base, tip, "", false, 0)
	must(t, err)
	emojiIdx := strings.Index(full.Patch, "😀")
	if emojiIdx < 0 {
		t.Fatalf("expected emoji in patch, got %q", full.Patch)
	}
	cjkIdx := strings.Index(full.Patch, "中")
	if cjkIdx < 0 {
		t.Fatalf("expected CJK rune in patch, got %q", full.Patch)
	}

	for _, maxBytes := range []int64{
		int64(cjkIdx + 1),
		int64(cjkIdx + 2),
		int64(emojiIdx + 1),
		int64(emojiIdx + 2),
		int64(emojiIdx + 3),
	} {
		trunc, err := ReadCommitDiff(ctx, repo, base, tip, "", false, maxBytes)
		must(t, err)
		if !trunc.Truncated {
			t.Fatalf("maxBytes=%d: expected truncated=true", maxBytes)
		}
		if trunc.TotalBytes != full.TotalBytes {
			t.Fatalf("maxBytes=%d: expected total=%d, got %d", maxBytes, full.TotalBytes, trunc.TotalBytes)
		}
		if int64(len(trunc.Patch)) > maxBytes {
			t.Fatalf("maxBytes=%d: truncated len %d exceeds limit", maxBytes, len(trunc.Patch))
		}
		if !utf8.ValidString(trunc.Patch) {
			t.Fatalf("maxBytes=%d: invalid UTF-8 after truncation: %q", maxBytes, trunc.Patch)
		}
		if !strings.HasPrefix(full.Patch, trunc.Patch) {
			t.Fatalf("maxBytes=%d: truncated patch is not a prefix of full patch", maxBytes)
		}
	}

	if _, err := ReadCommitDiff(ctx, repo, base, tip, "", false, -1); err == nil {
		t.Fatalf("expected error for negative maxBytes")
	}

	// 大补丁超过 HardDiffMaxBytes（256 KiB）时强制封顶。
	large := strings.Repeat("x", HardDiffMaxBytes+4096) + "\n"
	put(t, repo, "big.txt", large)
	g("add", ".")
	g("commit", "-m", "big")
	bigTip := g("rev-parse", "HEAD")

	capped, err := ReadCommitDiff(ctx, repo, tip, bigTip, "", false, HardDiffMaxBytes*2)
	must(t, err)
	if !capped.Truncated {
		t.Fatalf("expected large diff to be truncated at HardDiffMaxBytes")
	}
	if int64(len(capped.Patch)) > HardDiffMaxBytes {
		t.Fatalf("expected patch len <= %d, got %d", HardDiffMaxBytes, len(capped.Patch))
	}
	if capped.TotalBytes <= HardDiffMaxBytes {
		t.Fatalf("expected TotalBytes > %d, got %d", HardDiffMaxBytes, capped.TotalBytes)
	}
}

func TestReadCommitDiffRenameAndBinary(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	must(t, os.Mkdir(repo, 0o700))
	g := func(args ...string) string { return gitTest(t, repo, args...) }
	g("init", "-b", "main")
	g("config", "user.email", "test@example.org")
	g("config", "user.name", "Trial")
	put(t, repo, "old.txt", "line1\nline2\nline3\nline4\n")
	must(t, os.WriteFile(filepath.Join(repo, "bin.dat"), []byte{0, 1, 2, 3, 0}, 0o600))
	g("add", ".")
	g("commit", "-m", "base")
	base := g("rev-parse", "HEAD")

	g("mv", "old.txt", "new.txt")
	put(t, repo, "new.txt", "line1\nline2\nline3\nline4\nline5\n")
	must(t, os.WriteFile(filepath.Join(repo, "bin.dat"), []byte{0, 1, 2, 3, 4, 0}, 0o600))
	g("add", ".")
	g("commit", "-m", "rename and binary")
	tip := g("rev-parse", "HEAD")

	diff, err := ReadCommitDiff(t.Context(), repo, base, tip, "", true, 0)
	must(t, err)
	if len(diff.Files) != 2 {
		t.Fatalf("expected 2 files, got %+v", diff.Files)
	}
	byPath := make(map[string]DiffFileStat, len(diff.Files))
	for _, f := range diff.Files {
		byPath[f.Path] = f
	}
	if bin, ok := byPath["bin.dat"]; !ok || !bin.Binary || bin.Additions != 0 || bin.Deletions != 0 || bin.Status != "M" {
		t.Fatalf("unexpected binary stat: %+v (ok=%v)", bin, ok)
	}
	if ren, ok := byPath["new.txt"]; !ok || ren.Binary || ren.Status != "R" || ren.Additions != 1 || ren.Deletions != 0 {
		t.Fatalf("unexpected rename stat: %+v (ok=%v)", ren, ok)
	}
}

func TestReadCommitDiffRejectsBadInputsAndIgnoresWorktree(t *testing.T) {
	repo, base, _, commitB := initDiffRepo(t)
	ctx := t.Context()

	// 在工作区制造未提交修改与未跟踪文件，确保 ReadCommitDiff 绝不读取工作区。
	put(t, repo, "a.go", "package p\nfunc DirtyWorktree() {}\n")
	put(t, repo, "untracked.txt", "UNCOMMITTED_SECRET\n")

	cleanDiff, err := ReadCommitDiff(ctx, repo, base, commitB, "", false, 0)
	must(t, err)
	if strings.Contains(cleanDiff.Patch, "DirtyWorktree") || strings.Contains(cleanDiff.Patch, "UNCOMMITTED_SECRET") {
		t.Fatalf("ReadCommitDiff leaked dirty worktree contents:\n%s", cleanDiff.Patch)
	}

	treeSHA := gitTest(t, repo, "rev-parse", commitB+"^{tree}")
	for _, bad := range []string{"", "HEAD", commitB[:12], treeSHA, strings.Repeat("f", 40)} {
		if _, err := ReadCommitDiff(ctx, repo, base, bad, "", false, 0); err == nil {
			t.Fatalf("expected error for bad toSHA %q", bad)
		}
		if _, err := ReadCommitDiff(ctx, repo, bad, commitB, "", false, 0); err == nil {
			t.Fatalf("expected error for bad fromSHA %q", bad)
		}
	}

	if _, err := ReadCommitDiff(ctx, filepath.Join(t.TempDir(), "missing"), base, commitB, "", false, 0); err == nil {
		t.Fatalf("expected error for missing repo")
	}
	nonGit := t.TempDir()
	if _, err := ReadCommitDiff(ctx, nonGit, base, commitB, "", false, 0); err == nil {
		t.Fatalf("expected error for non-git dir")
	}

	t.Run("forbidden_git_env", func(t *testing.T) {
		t.Setenv("GIT_CONFIG_PARAMETERS", "'core.hooksPath=/tmp/bad'")
		if _, err := ReadCommitDiff(ctx, repo, base, commitB, "", false, 0); err == nil || !strings.Contains(err.Error(), "GIT_CONFIG") {
			t.Fatalf("expected GIT_CONFIG env rejection, got %v", err)
		}
	})
}
