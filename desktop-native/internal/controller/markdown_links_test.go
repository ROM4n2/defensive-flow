package controller

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveRepoFileLinkAndEncodeDecode(t *testing.T) {
	repo := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "internal", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(sub, "session.go")
	if err := os.WriteFile(target, []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rel, line, ok := ResolveRepoFileLink("internal/app/session.go:42:7", repo, repo)
	if !ok || rel != "internal/app/session.go" || line != 42 {
		t.Fatalf("unexpected resolve: rel=%q line=%d ok=%v", rel, line, ok)
	}
	rel2, line2, ok := ResolveRepoFileLink("internal/app/session.go#L18", repo, repo)
	if !ok || rel2 != "internal/app/session.go" || line2 != 18 {
		t.Fatalf("unexpected #L resolve: rel=%q line=%d ok=%v", rel2, line2, ok)
	}
	if _, _, ok := ResolveRepoFileLink("https://example.com/a.go", repo, repo); ok {
		t.Fatal("URL must not resolve as repo file")
	}
	if _, _, ok := ResolveRepoFileLink("../secret.txt", repo, repo); ok {
		t.Fatal("path traversal outside repo must be rejected")
	}
	if _, _, ok := ResolveRepoFileLink("internal/app", repo, repo); ok {
		t.Fatal("directory must not resolve as file link")
	}
	if _, _, ok := ResolveRepoFileLink("internal/app/missing.go:10", repo, repo); ok {
		t.Fatal("missing file must not resolve")
	}

	encoded := EncodeDFSFileLink(rel, line)
	decRel, decLine, decOK := DecodeDFSFileLink(encoded)
	if !decOK || decRel != rel || decLine != line {
		t.Fatalf("round-trip failed: enc=%q dec=%q line=%d ok=%v", encoded, decRel, decLine, decOK)
	}
}
