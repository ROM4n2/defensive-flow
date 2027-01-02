package main

import (
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (w *runtimeWiring) loadStartupTheme() {
	if w.ctrl == nil {
		return
	}
	seq := w.themeSeq.Load()
	ws, err := w.ctrl.GetSettings()
	if err != nil {
		return
	}
	w.post(func() {
		if w.themeSeq.Load() != seq || w.themeInFlight.Load() > 0 {
			return
		}
		w.st.SyncSettings(ws)
		w.syncSidebarExternalSessions()
	})
}

func (w *runtimeWiring) applySettingsCallback(ws app.WorkbenchSettings) {
	if w.themeInFlight.Load() > 0 {
		cp := ws
		w.st.Admin.Settings.Set(&cp)
		if ws.BranchDispatchMode == app.BranchDispatchConfirm {
			w.st.Admin.SettingsDispatchMode.Set(1)
		} else {
			w.st.Admin.SettingsDispatchMode.Set(0)
		}
		return
	}
	if w.quota != nil {
		w.quota.SyncSettings(ws)
	}
	w.st.SyncSettings(ws)
	w.syncSidebarExternalSessions()
	w.syncVoiceAvailability()
}

func persistedThemeMode(st *views.UIState) string {
	if st != nil && st.Admin != nil {
		if ws := st.Admin.Settings.Peek(); ws != nil {
			switch ws.ThemeMode {
			case app.ThemeLight, app.ThemeDark:
				return ws.ThemeMode
			}
		}
	}
	return app.ThemeSystem
}

func syncThemeSelection(st *views.UIState, mode string) {
	st.SyncThemeMode(mode)
	switch mode {
	case app.ThemeLight:
		st.Admin.SettingsThemeMode.Set(1)
	case app.ThemeDark:
		st.Admin.SettingsThemeMode.Set(2)
	default:
		st.Admin.SettingsThemeMode.Set(0)
	}
}

func (w *runtimeWiring) saveSettings(req app.UpdateSettingsRequest) {
	if w.ctrl == nil {
		return
	}
	w.st.Admin.SettingsSaving.Set(true)
	seq := w.themeSeq.Add(1)
	w.themeInFlight.Add(1)
	w.runAsync(func() {
		w.themePersistMu.Lock()
		effReq := req
		if w.themeSeq.Load() != seq {
			effReq.ThemeMode = nil
		}
		ws, err := w.ctrl.UpdateSettings(effReq)
		w.post(func() {
			w.themeInFlight.Add(-1)
			w.st.Admin.SettingsSaving.Set(false)
			if w.themeSeq.Load() != seq {
				if err == nil {
					cp := ws
					w.st.Admin.Settings.Set(&cp)
					if ws.BranchDispatchMode == app.BranchDispatchConfirm {
						w.st.Admin.SettingsDispatchMode.Set(1)
					} else {
						w.st.Admin.SettingsDispatchMode.Set(0)
					}
					w.st.Admin.SettingsSidebarExternal.Set(ws.SidebarExternalSessions)
					w.syncSidebarExternalSessions()
					w.st.Admin.SettingsOpen.Set(false)
				}
				return
			}
			if err != nil {
				w.st.SyncThemeMode(persistedThemeMode(w.st))
				return
			}
			if w.quota != nil {
				w.quota.SyncSettings(ws)
			}
			w.st.SyncSettings(ws)
			w.syncSidebarExternalSessions()
			w.st.Admin.SettingsOpen.Set(false)
		})
		w.themePersistMu.Unlock()
	})
}

func (w *runtimeWiring) toggleTheme() {
	prev := w.st.ThemeMode.Peek()
	if prev != app.ThemeLight && prev != app.ThemeDark {
		prev = app.ThemeSystem
	}
	next := views.NextThemeMode(prev)
	syncThemeSelection(w.st, next)

	if w.ctrl == nil {
		return
	}
	seq := w.themeSeq.Add(1)
	w.themeInFlight.Add(1)
	reqMode := next
	w.runAsync(func() {
		w.themePersistMu.Lock()
		var ws app.WorkbenchSettings
		var err error
		skipped := w.themeSeq.Load() != seq
		if !skipped {
			ws, err = w.ctrl.UpdateSettings(app.UpdateSettingsRequest{ThemeMode: &reqMode})
		}
		w.post(func() {
			w.themeInFlight.Add(-1)
			if skipped || w.themeSeq.Load() != seq {
				return
			}
			if err != nil {
				syncThemeSelection(w.st, persistedThemeMode(w.st))
				if w.st.LastError.Peek() == nil {
					w.st.LastError.Set(&app.AppError{Code: "input", Message: err.Error()})
				}
				return
			}
			w.st.SyncSettings(ws)
		})
		w.themePersistMu.Unlock()
	})
}
