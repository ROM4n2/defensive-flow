package app

import (
	"errors"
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

	sidebarOn := true
	withSidebar, err := svc.UpdateSettings(UpdateSettingsRequest{SidebarExternalSessions: &sidebarOn})
	if err != nil {
		t.Fatalf("UpdateSettings(sidebar_external_sessions) failed: %v", err)
	}
	if !withSidebar.SidebarExternalSessions {
		t.Fatal("expected SidebarExternalSessions=true after update")
	}
	reloadedSettings, err := svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings after sidebar update failed: %v", err)
	}
	if !reloadedSettings.SidebarExternalSessions {
		t.Fatal("expected SidebarExternalSessions persisted")
	}
}

func TestSettingsQuotaFlagsDefaultsAndPersistence(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)
	indexPath := filepath.Join(cfgDir, "workbench-index.json")

	// 旧配置缺少新字段时零值兼容：默认显示 Codex 纯本地胶囊、关闭 agy CLI 探针。
	legacy := `{"schema_version": 1, "branch_dispatch_mode": "auto"}`
	if err := os.WriteFile(indexPath, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := NewService()
	got, err := svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings legacy failed: %v", err)
	}
	if got.HideSubscriptionQuotas || got.EnableCLIQuotaProbe {
		t.Fatalf("expected legacy defaults false/false, got hide=%v cli=%v", got.HideSubscriptionQuotas, got.EnableCLIQuotaProbe)
	}

	hide := true
	updated, err := svc.UpdateSettings(UpdateSettingsRequest{HideSubscriptionQuotas: &hide})
	if err != nil {
		t.Fatalf("UpdateSettings(hide) failed: %v", err)
	}
	if !updated.HideSubscriptionQuotas || updated.EnableCLIQuotaProbe {
		t.Fatalf("unexpected after hide update: %+v", updated)
	}

	probe := true
	updated, err = svc.UpdateSettings(UpdateSettingsRequest{EnableCLIQuotaProbe: &probe})
	if err != nil {
		t.Fatalf("UpdateSettings(probe) failed: %v", err)
	}
	if !updated.HideSubscriptionQuotas || !updated.EnableCLIQuotaProbe {
		t.Fatalf("partial update did not preserve HideSubscriptionQuotas: %+v", updated)
	}

	reloaded, err := svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings reloaded failed: %v", err)
	}
	if !reloaded.HideSubscriptionQuotas || !reloaded.EnableCLIQuotaProbe {
		t.Fatalf("expected persisted quota flags true/true, got hide=%v cli=%v", reloaded.HideSubscriptionQuotas, reloaded.EnableCLIQuotaProbe)
	}
}

func TestSettingsThemeModePersistenceAndValidation(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)
	indexPath := filepath.Join(cfgDir, "workbench-index.json")

	// 1. 遗留 workbench-index.json 缺少 theme_mode 时可正常加载（SchemaVersion == 1）并默认解析为 "system"。
	legacy := `{
  "schema_version": 1,
  "branch_dispatch_mode": "confirm",
  "projects": [{"repo": "/tmp/repo", "name": "repo"}]
}`
	if err := os.WriteFile(indexPath, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewService()
	idx, err := svc.indexStore.Load()
	if err != nil {
		t.Fatalf("Load legacy index failed: %v", err)
	}
	if idx.SchemaVersion != RunIndexSchemaVersion {
		t.Fatalf("expected schema_version=%d, got %d", RunIndexSchemaVersion, idx.SchemaVersion)
	}

	got, err := svc.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings failed: %v", err)
	}
	if got.ThemeMode != ThemeSystem {
		t.Fatalf("expected default ThemeMode=%q, got %q", ThemeSystem, got.ThemeMode)
	}
	if got.BranchDispatchMode != BranchDispatchConfirm {
		t.Fatalf("expected preserved BranchDispatchMode=%q, got %q", BranchDispatchConfirm, got.BranchDispatchMode)
	}

	// 2. Round-trip light / dark / system 及空白规范化。
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "light", in: ThemeLight, want: ThemeLight},
		{name: "dark", in: ThemeDark, want: ThemeDark},
		{name: "system", in: ThemeSystem, want: ThemeSystem},
		{name: "trimmed_light", in: "  light \t", want: ThemeLight},
		{name: "empty_to_system", in: "", want: ThemeSystem},
		{name: "whitespace_to_system", in: "   ", want: ThemeSystem},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := tc.in
			updated, err := svc.UpdateSettings(UpdateSettingsRequest{ThemeMode: &in})
			if err != nil {
				t.Fatalf("UpdateSettings(%q) failed: %v", tc.in, err)
			}
			if updated.ThemeMode != tc.want {
				t.Fatalf("UpdateSettings(%q).ThemeMode = %q, want %q", tc.in, updated.ThemeMode, tc.want)
			}
			reloaded, err := svc.GetSettings()
			if err != nil {
				t.Fatalf("GetSettings after %q failed: %v", tc.in, err)
			}
			if reloaded.ThemeMode != tc.want {
				t.Fatalf("reloaded ThemeMode = %q, want %q", reloaded.ThemeMode, tc.want)
			}
			if reloaded.BranchDispatchMode != BranchDispatchConfirm {
				t.Fatalf("partial ThemeMode update clobbered BranchDispatchMode: got %q", reloaded.BranchDispatchMode)
			}
		})
	}

	// 3. 部分更新：仅更新 BranchDispatchMode（ThemeMode == nil）时保留当前 ThemeMode。
	dark := ThemeDark
	if _, err := svc.UpdateSettings(UpdateSettingsRequest{ThemeMode: &dark}); err != nil {
		t.Fatalf("setup dark mode failed: %v", err)
	}
	auto := BranchDispatchAuto
	partial, err := svc.UpdateSettings(UpdateSettingsRequest{BranchDispatchMode: &auto})
	if err != nil {
		t.Fatalf("partial UpdateSettings(BranchDispatchMode=auto) failed: %v", err)
	}
	if partial.BranchDispatchMode != BranchDispatchAuto || partial.ThemeMode != ThemeDark {
		t.Fatalf("partial update did not preserve ThemeMode: %+v", partial)
	}

	// 4. 非法 ThemeMode 应返回 input 错误，且不得修改或覆盖已有持久化设置。
	for _, invalid := range []string{"sepia", "midnight", "LIGHT"} {
		bad := invalid
		_, err := svc.UpdateSettings(UpdateSettingsRequest{
			BranchDispatchMode: strPtr(BranchDispatchConfirm),
			ThemeMode:          &bad,
		})
		if err == nil {
			t.Fatalf("expected invalid theme_mode %q to fail", invalid)
		}
		var ae *AppError
		if !errors.As(err, &ae) || ae.Code != "input" {
			t.Fatalf("expected input AppError for %q, got %v", invalid, err)
		}
		after, err := svc.GetSettings()
		if err != nil {
			t.Fatalf("GetSettings after rejected update failed: %v", err)
		}
		if after.ThemeMode != ThemeDark || after.BranchDispatchMode != BranchDispatchAuto {
			t.Fatalf("rejected update mutated persisted settings: %+v", after)
		}
	}
}

func strPtr(v string) *string { return &v }
