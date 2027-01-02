package main

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) applyStartupLayout(layout workflow.WindowLayoutConfig) {
	cfg := workflow.NormalizeWindowLayout(layout)
	w.st.LeftCollapsed.Set(cfg.LeftCollapsed)
	w.st.SidebarWidth.Set(cfg.SidebarWidth)
	w.st.Inspector.Collapsed.Set(cfg.InspectorCollapsed)
	w.st.Terminal.DockMode.Set(cfg.TerminalDock)
	w.st.FontScale.Set(cfg.FontScale)
}

func (w *runtimeWiring) restoreLastContextAfterLoad(layout workflow.WindowLayoutConfig) {
	cfg := workflow.NormalizeWindowLayout(layout)
	if w.targetSession() != "" || w.st.SelectedRepo.Peek() != "" {
		return
	}
	if cfg.LastSessionID != "" {
		for _, sess := range w.st.Sessions.Peek() {
			if sess.ID == cfg.LastSessionID {
				if acts := w.actions(); acts.OnSelectSession != nil {
					acts.OnSelectSession(sess.ID)
				}
				return
			}
		}
	}
	if cfg.LastRepo != "" {
		for _, proj := range w.st.Projects.Peek() {
			if proj.Repo == cfg.LastRepo {
				if acts := w.actions(); acts.OnSelectProject != nil {
					acts.OnSelectProject(proj.Repo)
				}
				return
			}
		}
	}
}

func (w *runtimeWiring) snapshotCurrentLayout() workflow.WindowLayoutConfig {
	cfg := workflow.WindowLayoutConfig{
		LeftCollapsed:      w.st.LeftCollapsed.Peek(),
		SidebarWidth:       w.st.SidebarWidth.Peek(),
		InspectorCollapsed: w.st.Inspector.Collapsed.Peek(),
		TerminalDock:       workflow.NormalizeTerminalDock(w.st.Terminal.DockMode.Peek()),
		FontScale:          workflow.ClampFontScale(w.st.FontScale.Peek()),
		LastRepo:           w.activeRepo(),
		LastSessionID:      w.targetSession(),
	}
	if w.captureWindowBoundsFn != nil {
		b := w.captureWindowBoundsFn()
		cfg.Width = b.Width
		cfg.Height = b.Height
		cfg.X = b.X
		cfg.Y = b.Y
		cfg.HasPos = b.HasPos
		cfg.Maximized = b.Maximized
	}
	return workflow.NormalizeWindowLayout(cfg)
}

func (w *runtimeWiring) persistCurrentLayout() {
	if w.ctrl == nil || w.skipLayoutPersist {
		return
	}
	w.layoutPersistOnce.Do(func() {
		cfg := w.snapshotCurrentLayout()
		_, _ = w.ctrl.UpdateSettings(app.UpdateSettingsRequest{WindowLayout: &cfg})
	})
}

func (w *runtimeWiring) persistLayoutAsync() {
	if w.ctrl == nil || w.skipLayoutPersist {
		return
	}
	cfg := w.snapshotCurrentLayout()
	w.runAsync(func() {
		_, _ = w.ctrl.UpdateSettings(app.UpdateSettingsRequest{WindowLayout: &cfg})
	})
}
