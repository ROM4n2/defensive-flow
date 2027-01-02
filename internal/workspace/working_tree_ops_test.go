package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

func TestApplyWorkingTreePatchHunkStageUnstageDiscardAndRejectGitPath(t *testing.T) {
	repo := t.TempDir()
	mgr := NewGitManager(proc.NewOSRunner())
	run := func(args ...string) string {
		t.Helper()
		out, err := mgr.git(t.Context(), repo, args...)
		if err != nil {
			t.Fatalf("git %v failed: %v", args, err)
		}
		return out
	}
	run("init", "-b", "main")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	baseLines := []string{"L1", "L2", "L3", "L4", "L5", "L6", "L7", "L8", "L9", "L10", "L11", "L12"}
	target := filepath.Join(repo, "sample.txt")
	if err := os.WriteFile(target, []byte(strings.Join(baseLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "sample.txt")
	run("commit", "-m", "init")

	modLines := append([]string(nil), baseLines...)
	modLines[0] = "L1-MOD"
	modLines[11] = "L12-MOD"
	if err := os.WriteFile(target, []byte(strings.Join(modLines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	hunk1 := "diff --git a/sample.txt b/sample.txt\n--- a/sample.txt\n+++ b/sample.txt\n@@ -1,4 +1,4 @@\n-L1\n+L1-MOD\n L2\n L3\n L4\n"
	if err := mgr.ApplyWorkingTreePatch(t.Context(), repo, hunk1, PatchStage); err != nil {
		t.Fatalf("PatchStage failed: %v", err)
	}
	stagedDiff := run("diff", "--cached", "--", "sample.txt")
	if !strings.Contains(stagedDiff, "L1-MOD") || strings.Contains(stagedDiff, "L12-MOD") {
		t.Fatalf("expected only hunk 1 staged, got:\n%s", stagedDiff)
	}
	if err := mgr.ApplyWorkingTreePatch(t.Context(), repo, hunk1, PatchUnstage); err != nil {
		t.Fatalf("PatchUnstage failed: %v", err)
	}
	if got := run("diff", "--cached"); strings.TrimSpace(got) != "" {
		t.Fatalf("expected empty staged diff after unstage, got:\n%s", got)
	}
	if err := mgr.ApplyWorkingTreePatch(t.Context(), repo, hunk1, PatchDiscard); err != nil {
		t.Fatalf("PatchDiscard failed: %v", err)
	}
	disk, _ := os.ReadFile(target)
	if strings.Contains(string(disk), "L1-MOD") || !strings.Contains(string(disk), "L12-MOD") {
		t.Fatalf("expected only hunk 1 discarded, got:\n%s", string(disk))
	}
	badPatch := "diff --git a/.git/config b/.git/config\n--- a/.git/config\n+++ b/.git/config\n@@ -1 +1 @@\n-a\n+b\n"
	if err := mgr.ApplyWorkingTreePatch(t.Context(), repo, badPatch, PatchStage); err == nil {
		t.Fatal("expected .git path patch rejected")
	}
}
