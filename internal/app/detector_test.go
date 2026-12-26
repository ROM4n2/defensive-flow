package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRepoDetectorsBuiltInAndCustom(t *testing.T) {
	runParallel(t)
	svc := newIsolatedTestService(t, Dependencies{})

	// Go
	goDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module example.com/demo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gotGo := svc.DetectRepoProfile(goDir)
	if gotGo.Stack != "go" || !slices.Equal(gotGo.SuggestedVerify, []string{"go", "test", "./..."}) {
		t.Fatalf("unexpected Go profile: %+v", gotGo)
	}

	// Node with pnpm lock
	nodeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(nodeDir, "package.json"), []byte(`{"scripts":{"test":"vitest run","build":"vite build"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nodeDir, "pnpm-lock.yaml"), []byte("lockfileVersion: 9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gotNode := svc.DetectRepoProfile(nodeDir)
	if gotNode.Stack != "node" || gotNode.PackageManager != "pnpm" || !slices.Equal(gotNode.SuggestedVerify, []string{"pnpm", "test"}) {
		t.Fatalf("unexpected Node profile: %+v", gotNode)
	}

	// Rust
	rustDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rustDir, "Cargo.toml"), []byte("[package]\nname = \"demo\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if gotRust := svc.DetectRepoProfile(rustDir); gotRust.Stack != "rust" || !slices.Equal(gotRust.SuggestedVerify, []string{"cargo", "test"}) {
		t.Fatalf("unexpected Rust profile: %+v", gotRust)
	}

	// Python with uv.lock
	pyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(pyDir, "pyproject.toml"), []byte("[project]\nname = \"demo\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pyDir, "uv.lock"), []byte("version = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if gotPy := svc.DetectRepoProfile(pyDir); gotPy.Stack != "python" || !slices.Equal(gotPy.SuggestedVerify, []string{"uv", "run", "pytest"}) {
		t.Fatalf("unexpected Python profile: %+v", gotPy)
	}

	// Unknown
	if gotUnknown := svc.DetectRepoProfile(t.TempDir()); gotUnknown.Stack != "unknown" {
		t.Fatalf("expected unknown profile, got %+v", gotUnknown)
	}
}
