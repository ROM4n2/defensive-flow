package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

func TestParsePorcelainStatusZ(t *testing.T) {
	raw := []byte(" M main.go\x00MM weather/client.go\x00?? notes with spaces/说明.md\x00R  new name.go\x00old name.go\x00D  gone.go\x00")
	files, err := parsePorcelainStatusZ(raw)
	if err != nil {
		t.Fatalf("parsePorcelainStatusZ error: %v", err)
	}
	if len(files) != 5 {
		t.Fatalf("len(files) = %d, want 5: %+v", len(files), files)
	}
	if files[0].Path != "main.go" || files[0].Status != "M" || files[0].Staged || files[0].Untracked {
		t.Fatalf("unexpected entry 0: %+v", files[0])
	}
	if files[1].Path != "weather/client.go" || !files[1].Staged {
		t.Fatalf("unexpected entry 1: %+v", files[1])
	}
	if files[2].Path != "notes with spaces/说明.md" || files[2].Status != "?" || !files[2].Untracked {
		t.Fatalf("unexpected entry 2: %+v", files[2])
	}
	if files[3].Path != "new name.go" || files[3].OrigPath != "old name.go" || files[3].Status != "R" {
		t.Fatalf("unexpected entry 3: %+v", files[3])
	}
	if files[4].Path != "gone.go" || files[4].Status != "D" {
		t.Fatalf("unexpected entry 4: %+v", files[4])
	}
}

func TestReadWorkingTreeDiffAndDiscardSingleFile(t *testing.T) {
	ctx := context.Background()
	repo := t.TempDir()
	gitTest(t, repo, "init")
	gitTest(t, repo, "config", "core.autocrlf", "false")
	gitTest(t, repo, "config", "user.name", "Test")
	gitTest(t, repo, "config", "user.email", "test@example.com")
	put(t, repo, "a.txt", "line1\nline2\n")
	put(t, repo, "b.txt", "stay\n")
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "init")
	mgr := NewGitManager(proc.NewOSRunner())

	// 制造已跟踪修改、未跟踪文本文件与未跟踪二进制文件。
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("line1\nchanged\nadded\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "new file.txt"), []byte("hello\nworld\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "bin.dat"), []byte{0x01, 0x00, 0x02}, 0o600); err != nil {
		t.Fatal(err)
	}

	diff, err := mgr.ReadWorkingTreeDiff(ctx, repo, DiffOptions{})
	if err != nil {
		t.Fatalf("ReadWorkingTreeDiff failed: %v", err)
	}
	if len(diff.Files) != 3 {
		t.Fatalf("len(diff.Files) = %d, want 3: %+v", len(diff.Files), diff.Files)
	}
	if !strings.Contains(diff.Patch, "changed") || !strings.Contains(diff.Patch, "+hello") {
		t.Fatalf("expected tracked and untracked text patch, got:\n%s", diff.Patch)
	}
	for _, f := range diff.Files {
		if f.Path == "bin.dat" && !f.Binary {
			t.Fatalf("expected bin.dat marked binary: %+v", f)
		}
	}

	// 拒绝路径逃逸与 .git 元数据。
	if err := mgr.DiscardWorkingTreeFile(ctx, repo, "../outside.txt"); err == nil {
		t.Fatal("expected error for .. traversal")
	}
	if err := mgr.DiscardWorkingTreeFile(ctx, repo, ".git/config"); err == nil {
		t.Fatal("expected error for .git/config")
	}

	// 放弃单个已跟踪文件。
	if err := mgr.DiscardWorkingTreeFile(ctx, repo, "a.txt"); err != nil {
		t.Fatalf("DiscardWorkingTreeFile a.txt failed: %v", err)
	}
	dataA, err := os.ReadFile(filepath.Join(repo, "a.txt"))
	if err != nil || string(dataA) != "line1\nline2\n" {
		t.Fatalf("expected a.txt restored, got %q err=%v", string(dataA), err)
	}

	// 放弃单个未跟踪文件（不影响另一个未跟踪文件）。
	if err := mgr.DiscardWorkingTreeFile(ctx, repo, "new file.txt"); err != nil {
		t.Fatalf("DiscardWorkingTreeFile new file.txt failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "new file.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected new file.txt removed, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "bin.dat")); err != nil {
		t.Fatalf("expected bin.dat untouched, err=%v", err)
	}
}
