package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFileRunIndexStoreRoundTripAndLegacyTolerance(t *testing.T) {
	runParallel(t)
	cfgDir := t.TempDir()
	path := filepath.Join(cfgDir, "workbench-index.json")
	store := NewFileRunIndexStore(path)

	// 兼容旧版 workbench-index.json 中的 entries / hidden_runs 遗留字段，不得报错。
	legacy := `{
  "schema_version": 1,
  "default_runs_dir": "/tmp/legacy-runs",
  "scan_roots": ["/tmp/scan"],
  "branch_dispatch_mode": "confirm",
  "hidden_runs": ["/tmp/hidden-1"],
  "entries": [{"run_dir": "/tmp/old-run", "repo": "/tmp/repo", "last_opened_at": "2026-01-01T00:00:00Z"}],
  "projects": [{"repo": "/tmp/repo", "name": "repo", "added_at": "2026-01-01T00:00:00Z", "last_opened_at": "2026-01-01T00:00:00Z"}]
}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	idx, err := store.Load()
	if err != nil {
		t.Fatalf("expected legacy index to load without error, got: %v", err)
	}
	if idx.BranchDispatchMode != BranchDispatchConfirm {
		t.Fatalf("expected confirm mode, got %q", idx.BranchDispatchMode)
	}
	if len(idx.Projects) != 1 || idx.Projects[0].Name != "repo" {
		t.Fatalf("unexpected projects: %+v", idx.Projects)
	}

	// 保存与重新读取。
	if err := store.Save(idx); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
	if reloaded.SchemaVersion != RunIndexSchemaVersion || reloaded.BranchDispatchMode != BranchDispatchConfirm {
		t.Fatalf("unexpected reloaded index: %+v", reloaded)
	}
}

func TestFileRunIndexStoreRejectsCorruptAndBadSchema(t *testing.T) {
	runParallel(t)
	cfgDir := t.TempDir()
	path := filepath.Join(cfgDir, "workbench-index.json")
	store := NewFileRunIndexStore(path)

	if err := os.WriteFile(path, []byte("{broken json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil {
		t.Fatal("expected corrupt JSON rejected")
	}

	if err := os.WriteFile(path, []byte(`{"schema_version": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); err == nil {
		t.Fatal("expected unsupported schema rejected")
	}
}

func TestGetAndUpdateSettings(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)
	svc := NewService()

	s, err := svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if s.BranchDispatchMode != BranchDispatchAuto {
		t.Fatalf("expected default auto mode, got %q", s.BranchDispatchMode)
	}

	confirm := BranchDispatchConfirm
	updated, err := svc.UpdateSettings(UpdateSettingsRequest{BranchDispatchMode: &confirm})
	if err != nil {
		t.Fatalf("UpdateSettings(confirm) failed: %v", err)
	}
	if updated.BranchDispatchMode != BranchDispatchConfirm {
		t.Fatalf("expected confirm mode, got %q", updated.BranchDispatchMode)
	}

	bad := "invalid-mode"
	if _, err := svc.UpdateSettings(UpdateSettingsRequest{BranchDispatchMode: &bad}); err == nil {
		t.Fatal("expected invalid branch_dispatch_mode rejected")
	}
}
