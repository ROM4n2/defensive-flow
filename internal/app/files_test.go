package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceFilesReadWriteAndContainment(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	svc, _, _ := newIsolatedCatalogService(t)

	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	mdPath := filepath.Join(repo, "docs", "notes.md")
	if err := os.WriteFile(mdPath, []byte("# Hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	listed, err := svc.ListWorkspaceFiles(WorkspaceFilesRequest{Repo: repo, Shallow: true})
	if err != nil || len(listed.Entries) == 0 {
		t.Fatalf("ListWorkspaceFiles failed: %+v err=%v", listed, err)
	}

	view, err := svc.ReadWorkspaceFile(ReadFileRequest{Repo: repo, Path: "docs/notes.md"})
	if err != nil || view.Kind != "markdown" || !strings.Contains(view.Content, "# Hello") {
		t.Fatalf("ReadWorkspaceFile unexpected: %+v err=%v", view, err)
	}

	updated, err := svc.WriteWorkspaceFile(WriteFileRequest{Repo: repo, Path: "docs/notes.md", Content: "# Updated\n"})
	if err != nil || !strings.Contains(updated.Content, "# Updated") {
		t.Fatalf("WriteWorkspaceFile unexpected: %+v err=%v", updated, err)
	}

	// 拒绝路径穿越与 .git 访问。
	if _, err := svc.ReadWorkspaceFile(ReadFileRequest{Repo: repo, Path: "../secret.txt"}); err == nil {
		t.Fatal("expected traversal rejected")
	}
	if _, err := svc.ReadWorkspaceFile(ReadFileRequest{Repo: repo, Path: ".git/config"}); err == nil {
		t.Fatal("expected .git access rejected")
	}
}
