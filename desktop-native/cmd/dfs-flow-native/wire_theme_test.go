package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func newThemeTestHarness(t *testing.T, cfgDir string) (*app.Service, *views.UIState, *runtimeWiring, func(), func(func() bool)) {
	t.Helper()
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)
	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: filepath.Join(t.TempDir(), "sessions")})
	st := views.NewUIState()

	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) {
		qMu.Lock()
		queue = append(queue, fn)
		qMu.Unlock()
	}
	drain := func() {
		for {
			qMu.Lock()
			if len(queue) == 0 {
				qMu.Unlock()
				return
			}
			fns := queue
			queue = nil
			qMu.Unlock()
			for _, fn := range fns {
				fn()
			}
		}
	}
	waitUI := func(cond func() bool) {
		t.Helper()
		waitCond(t, func() bool {
			drain()
			return cond()
		})
	}

	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	w.ctrl = controller.NewWorkbenchController(svc, w.callbacks(nil))
	t.Cleanup(w.close)
	return svc, st, w, drain, waitUI
}

func TestWireM5StartupThemeLoad(t *testing.T) {
	for _, want := range []string{app.ThemeLight, app.ThemeDark, app.ThemeSystem} {
		t.Run(want, func(t *testing.T) {
			cfgDir := filepath.Join(t.TempDir(), "cfg")
			t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)
			seedSvc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: filepath.Join(t.TempDir(), "s0")})
			mode := want
			if _, err := seedSvc.UpdateSettings(app.UpdateSettingsRequest{ThemeMode: &mode}); err != nil {
				t.Fatalf("seed UpdateSettings(%s): %v", want, err)
			}

			_, st, w, _, waitUI := newThemeTestHarness(t, cfgDir)
			w.loadStartupTheme()
			waitUI(func() bool {
				ws := st.Admin.Settings.Peek()
				return ws != nil && ws.ThemeMode == want && st.ThemeMode.Peek() == want
			})
		})
	}
}

func TestWireM5ToggleThemeCycleAndPaletteDispatch(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	svc, st, w, drain, waitUI := newThemeTestHarness(t, cfgDir)
	w.loadStartupTheme()
	waitUI(func() bool { return st.Admin.Settings.Peek() != nil })
	acts := w.actions()

	// system -> light -> dark -> system via OnToggleTheme & theme.toggle
	acts.OnToggleTheme()
	if st.ThemeMode.Peek() != app.ThemeLight || st.Admin.SettingsThemeMode.Peek() != 1 {
		t.Fatalf("expected optimistic light, got mode=%q idx=%d", st.ThemeMode.Peek(), st.Admin.SettingsThemeMode.Peek())
	}
	waitUI(func() bool {
		ws := st.Admin.Settings.Peek()
		return ws != nil && ws.ThemeMode == app.ThemeLight && w.themeInFlight.Load() == 0
	})

	acts.OnRunPaletteCommand("theme.toggle")
	if st.ThemeMode.Peek() != app.ThemeDark || st.Admin.SettingsThemeMode.Peek() != 2 {
		t.Fatalf("expected optimistic dark from palette, got mode=%q idx=%d", st.ThemeMode.Peek(), st.Admin.SettingsThemeMode.Peek())
	}
	waitUI(func() bool {
		ws := st.Admin.Settings.Peek()
		return ws != nil && ws.ThemeMode == app.ThemeDark && w.themeInFlight.Load() == 0
	})

	acts.OnToggleTheme()
	waitUI(func() bool {
		ws := st.Admin.Settings.Peek()
		return ws != nil && ws.ThemeMode == app.ThemeSystem && w.themeInFlight.Load() == 0
	})

	w.wg.Wait()
	drain()
	persisted, err := svc.GetSettings()
	if err != nil || persisted.ThemeMode != app.ThemeSystem {
		t.Fatalf("expected persisted system theme, got %+v err=%v", persisted, err)
	}
}

func TestWireM5RapidToggleStaleGuardAndRollback(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	svc, st, w, drain, waitUI := newThemeTestHarness(t, cfgDir)
	w.loadStartupTheme()
	waitUI(func() bool { return st.Admin.Settings.Peek() != nil })
	acts := w.actions()

	// Rapid consecutive toggles: system -> light -> dark.
	acts.OnToggleTheme()
	acts.OnToggleTheme()
	if st.ThemeMode.Peek() != app.ThemeDark {
		t.Fatalf("expected optimistic dark after 2 rapid toggles, got %q", st.ThemeMode.Peek())
	}
	// Stale OnSettings callback while in-flight must not overwrite dark.
	w.applySettingsCallback(app.WorkbenchSettings{BranchDispatchMode: app.BranchDispatchAuto, ThemeMode: app.ThemeLight})
	if st.ThemeMode.Peek() != app.ThemeDark {
		t.Fatalf("stale OnSettings clobbered in-flight theme: got %q", st.ThemeMode.Peek())
	}
	waitUI(func() bool { return w.themeInFlight.Load() == 0 })
	w.wg.Wait()
	drain()
	if st.ThemeMode.Peek() != app.ThemeDark || st.Admin.SettingsThemeMode.Peek() != 2 {
		t.Fatalf("expected settled dark theme, got mode=%q idx=%d", st.ThemeMode.Peek(), st.Admin.SettingsThemeMode.Peek())
	}
	if persisted, err := svc.GetSettings(); err != nil || persisted.ThemeMode != app.ThemeDark {
		t.Fatalf("expected persisted dark after rapid toggle, got %+v err=%v", persisted, err)
	}

	// Force UpdateSettings failure -> rollback to dark and surface LastError.
	forceSettingsSaveFailure(t, cfgDir)
	st.LastError.Set(nil)
	acts.OnToggleTheme()
	if st.ThemeMode.Peek() != app.ThemeSystem {
		t.Fatalf("expected optimistic system before failure, got %q", st.ThemeMode.Peek())
	}
	waitUI(func() bool { return w.themeInFlight.Load() == 0 && st.LastError.Peek() != nil })
	w.wg.Wait()
	drain()
	if st.ThemeMode.Peek() != app.ThemeDark || st.Admin.SettingsThemeMode.Peek() != 2 {
		t.Fatalf("expected rollback to dark on failure, got mode=%q idx=%d", st.ThemeMode.Peek(), st.Admin.SettingsThemeMode.Peek())
	}
}

func TestWireM5SettingsSavePersistsBothAndDualSelfTest(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	svc, st, w, drain, waitUI := newThemeTestHarness(t, cfgDir)
	acts := w.actions()

	st.Admin.SettingsOpen.Set(true)
	confirm := app.BranchDispatchConfirm
	dark := app.ThemeDark
	acts.OnSaveSettings(app.UpdateSettingsRequest{BranchDispatchMode: &confirm, ThemeMode: &dark})
	waitUI(func() bool {
		ws := st.Admin.Settings.Peek()
		return ws != nil && !st.Admin.SettingsOpen.Peek() &&
			ws.BranchDispatchMode == app.BranchDispatchConfirm && ws.ThemeMode == app.ThemeDark &&
			st.ThemeMode.Peek() == app.ThemeDark && st.Admin.SettingsThemeMode.Peek() == 2
	})
	w.wg.Wait()
	drain()
	persisted, err := svc.GetSettings()
	if err != nil || persisted.BranchDispatchMode != app.BranchDispatchConfirm || persisted.ThemeMode != app.ThemeDark {
		t.Fatalf("unexpected persisted settings: %+v err=%v", persisted, err)
	}

	// Verify runSelfTest validates both Light and Dark with zero leaks.
	stTest := views.NewUIState()
	if err := seedSelfTestState(stTest); err != nil {
		t.Fatalf("seed self-test state: %v", err)
	}
	sh := views.NewWorkbenchShell(stTest, views.Actions{})
	var outBuf, errBuf bytes.Buffer
	code := runSelfTest(sh, time.Now(), &outBuf, &errBuf)
	if code != 0 {
		t.Fatalf("runSelfTest exit=%d want 0, out=%s err=%s", code, outBuf.String(), errBuf.String())
	}
	var rep selfTestReport
	if err := json.Unmarshal(outBuf.Bytes(), &rep); err != nil {
		t.Fatalf("decode self-test report: %v", err)
	}
	if !rep.OK || len(rep.Untracked) != 0 || len(rep.OwnedWrites) != 0 {
		t.Fatalf("expected clean dual-theme self-test report, got %+v", rep)
	}
}

func forceSettingsSaveFailure(t *testing.T, cfgDir string) {
	t.Helper()
	idxPath := filepath.Join(cfgDir, "workbench-index.json")
	if err := os.Remove(idxPath); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove index file: %v", err)
	}
	if err := os.MkdirAll(idxPath, 0o755); err != nil {
		t.Fatalf("replace index with dir: %v", err)
	}
}

func TestWireM5OverlappingSaveAndToggle(t *testing.T) {
	t.Run("toggle_then_save", func(t *testing.T) {
		cfgDir := filepath.Join(t.TempDir(), "cfg")
		svc, st, w, drain, waitUI := newThemeTestHarness(t, cfgDir)
		w.loadStartupTheme()
		waitUI(func() bool { return st.Admin.Settings.Peek() != nil })
		acts := w.actions()

		st.Admin.SettingsOpen.Set(true)
		confirm, dark := app.BranchDispatchConfirm, app.ThemeDark
		acts.OnToggleTheme()
		acts.OnSaveSettings(app.UpdateSettingsRequest{BranchDispatchMode: &confirm, ThemeMode: &dark})
		waitUI(func() bool {
			return w.themeInFlight.Load() == 0 && !st.Admin.SettingsSaving.Peek() && !st.Admin.SettingsOpen.Peek()
		})
		w.wg.Wait()
		drain()

		persisted, err := svc.GetSettings()
		if err != nil || persisted.BranchDispatchMode != app.BranchDispatchConfirm || persisted.ThemeMode != app.ThemeDark {
			t.Fatalf("unexpected persisted settings: %+v err=%v", persisted, err)
		}
		ws := st.Admin.Settings.Peek()
		if ws == nil || ws.BranchDispatchMode != app.BranchDispatchConfirm || ws.ThemeMode != app.ThemeDark ||
			st.ThemeMode.Peek() != app.ThemeDark || st.Admin.SettingsThemeMode.Peek() != 2 || st.Admin.SettingsDispatchMode.Peek() != 1 {
			t.Fatalf("UI did not converge to dark+confirm: ws=%+v mode=%q themeIdx=%d dispatchIdx=%d",
				ws, st.ThemeMode.Peek(), st.Admin.SettingsThemeMode.Peek(), st.Admin.SettingsDispatchMode.Peek())
		}
	})

	t.Run("save_then_toggle", func(t *testing.T) {
		for i := 0; i < 8; i++ {
			cfgDir := filepath.Join(t.TempDir(), "cfg")
			svc, st, w, drain, waitUI := newThemeTestHarness(t, cfgDir)
			w.loadStartupTheme()
			waitUI(func() bool { return st.Admin.Settings.Peek() != nil })
			acts := w.actions()

			st.Admin.SettingsOpen.Set(true)
			confirm, dark := app.BranchDispatchConfirm, app.ThemeDark
			acts.OnSaveSettings(app.UpdateSettingsRequest{BranchDispatchMode: &confirm, ThemeMode: &dark})
			acts.OnToggleTheme()
			waitUI(func() bool {
				return w.themeInFlight.Load() == 0 && !st.Admin.SettingsSaving.Peek() && !st.Admin.SettingsOpen.Peek()
			})
			w.wg.Wait()
			drain()

			persisted, err := svc.GetSettings()
			if err != nil || persisted.BranchDispatchMode != app.BranchDispatchConfirm || persisted.ThemeMode != app.ThemeLight {
				t.Fatalf("iter %d: unexpected persisted settings: %+v err=%v", i, persisted, err)
			}
			ws := st.Admin.Settings.Peek()
			if ws == nil || ws.BranchDispatchMode != app.BranchDispatchConfirm || ws.ThemeMode != app.ThemeLight ||
				st.ThemeMode.Peek() != app.ThemeLight || st.Admin.SettingsThemeMode.Peek() != 1 || st.Admin.SettingsDispatchMode.Peek() != 1 {
				t.Fatalf("iter %d: UI did not converge: ws=%+v mode=%q themeIdx=%d dispatchIdx=%d",
					i, ws, st.ThemeMode.Peek(), st.Admin.SettingsThemeMode.Peek(), st.Admin.SettingsDispatchMode.Peek())
			}
		}
	})
}

func TestWireM5RapidDoubleToggleFailureRollback(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	_, st, w, drain, waitUI := newThemeTestHarness(t, cfgDir)
	w.loadStartupTheme()
	waitUI(func() bool { return st.Admin.Settings.Peek() != nil })
	forceSettingsSaveFailure(t, cfgDir)

	acts := w.actions()
	acts.OnToggleTheme()
	acts.OnToggleTheme()
	waitUI(func() bool { return w.themeInFlight.Load() == 0 && st.LastError.Peek() != nil })
	w.wg.Wait()
	drain()

	if st.ThemeMode.Peek() != app.ThemeSystem || st.Admin.SettingsThemeMode.Peek() != 0 {
		t.Fatalf("expected rollback to persisted system, got mode=%q idx=%d", st.ThemeMode.Peek(), st.Admin.SettingsThemeMode.Peek())
	}
}

func TestWireM5ToggleFailThenSaveSettingsFailReconciles(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	_, st, w, drain, waitUI := newThemeTestHarness(t, cfgDir)
	w.loadStartupTheme()
	waitUI(func() bool { return st.Admin.Settings.Peek() != nil })
	forceSettingsSaveFailure(t, cfgDir)

	acts := w.actions()
	st.Admin.SettingsOpen.Set(true)
	confirm, dark := app.BranchDispatchConfirm, app.ThemeDark
	acts.OnToggleTheme()
	acts.OnSaveSettings(app.UpdateSettingsRequest{BranchDispatchMode: &confirm, ThemeMode: &dark})
	waitUI(func() bool { return w.themeInFlight.Load() == 0 && !st.Admin.SettingsSaving.Peek() })
	w.wg.Wait()
	drain()

	if !st.Admin.SettingsOpen.Peek() {
		t.Fatalf("expected SettingsOpen to remain true on failure")
	}
	if st.ThemeMode.Peek() != app.ThemeSystem {
		t.Fatalf("expected active theme reconciled to persisted system, got %q", st.ThemeMode.Peek())
	}
}
