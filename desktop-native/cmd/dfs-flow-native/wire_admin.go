package main

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) beginAgentsOp() uint64 {
	seq := w.agentsSeq.Add(1)
	w.agentsInFlight.Add(1)
	w.post(func() {
		if w.agentsInFlight.Load() > 0 {
			w.st.Admin.AgentsBusy.Set(true)
		}
	})
	return seq
}

func (w *runtimeWiring) endAgentsOp() {
	if w.agentsInFlight.Add(-1) <= 0 {
		w.post(func() {
			if w.agentsInFlight.Load() <= 0 {
				w.st.Admin.AgentsBusy.Set(false)
			}
		})
	}
}

func (w *runtimeWiring) applyAgentsCatalogIfLatest(seq uint64, cat app.AgentsCatalogResult) {
	avail := make([]app.AgentAvailability, 0, len(cat.Agents))
	for _, entry := range cat.Agents {
		avail = append(avail, app.AgentAvailability{
			Profile:      entry.Profile,
			Available:    entry.Available,
			ResolvedPath: entry.ResolvedPath,
			Error:        entry.Error,
			Diagnostic:   entry.Diagnostic,
		})
	}
	w.post(func() {
		if w.agentsSeq.Load() != seq {
			return
		}
		w.st.Admin.SyncAgentsCatalog(cat)
		w.st.Agents.Set(avail)
		if w.st.WorkerProfile.Peek() == "" {
			for _, a := range avail {
				if a.Profile.SupportsRole("builder") {
					w.st.WorkerProfile.Set(a.Profile.ID)
					break
				}
			}
		}
	})
}

func (w *runtimeWiring) beginDiagOp() uint64 {
	seq := w.diagSeq.Add(1)
	w.diagInFlight.Add(1)
	w.post(func() {
		if w.diagInFlight.Load() > 0 {
			w.st.Admin.DiagLoading.Set(true)
		}
	})
	return seq
}

func (w *runtimeWiring) endDiagOp() {
	if w.diagInFlight.Add(-1) <= 0 {
		w.post(func() {
			if w.diagInFlight.Load() <= 0 {
				w.st.Admin.DiagLoading.Set(false)
			}
		})
	}
}

func (w *runtimeWiring) loadAgentsInitialAsync() {
	seq := w.beginAgentsOp()
	w.runAsync(func() {
		defer w.endAgentsOp()
		cat, err := w.ctrl.ListAgents()
		if err != nil {
			return
		}
		w.applyAgentsCatalogIfLatest(seq, cat)
	})
}

func (w *runtimeWiring) openAgentsAsync() {
	w.st.Admin.ActiveView.Set("agents")
	w.loadAgentsInitialAsync()
}

func (w *runtimeWiring) openSettingsAsync() {
	admin := w.st.Admin
	admin.SettingsOpen.Set(true)
	admin.DiagNotice.Set("")
	admin.DiagError.Set("")
	w.refreshSpeechModelsAsync()
	seq := w.beginDiagOp()
	w.runAsync(func() {
		defer w.endDiagOp()
		_, _ = w.ctrl.GetSettings()
		cat := w.ctrl.ListExtensions()
		w.post(func() { admin.Extensions.Set(cat) })
		logView, err := w.ctrl.ReadDiagLog(80)
		w.post(func() {
			if w.diagSeq.Load() != seq {
				return
			}
			if err != nil {
				admin.DiagError.Set(err.Error())
				return
			}
			cp := logView
			admin.DiagLog.Set(&cp)
		})
	})
}

func (w *runtimeWiring) refreshDiagLogAsync() {
	admin := w.st.Admin
	admin.DiagError.Set("")
	w.refreshSpeechModelsAsync()
	seq := w.beginDiagOp()
	w.runAsync(func() {
		defer w.endDiagOp()
		logView, err := w.ctrl.ReadDiagLog(80)
		w.post(func() {
			if w.diagSeq.Load() != seq {
				return
			}
			if err != nil {
				admin.DiagError.Set(err.Error())
				return
			}
			cp := logView
			admin.DiagLog.Set(&cp)
		})
	})
}

func (w *runtimeWiring) exportDiagLogAsync() {
	admin := w.st.Admin
	admin.DiagNotice.Set("")
	admin.DiagError.Set("")
	w.runAsync(func() {
		res, err := w.ctrl.ExportDiagLog("")
		w.post(func() {
			if err != nil {
				admin.DiagError.Set(err.Error())
				return
			}
			admin.DiagNotice.Set(fmt.Sprintf("已导出（%d 条）：%s", res.EntryCount, res.ExportPath))
		})
	})
}

func (w *runtimeWiring) dispatchPaletteCommand(commandID string) {
	switch commandID {
	case "project.add":
		if fn := w.actions().OnAddProject; fn != nil {
			fn()
		}
	case "session.new":
		repo := strings.TrimSpace(w.st.SelectedRepo.Peek())
		if repo == "" {
			if sv := w.st.ActiveSession.Peek(); sv != nil {
				repo = sv.Session.Repo
			}
		}
		if repo != "" {
			if fn := w.actions().OnNewSession; fn != nil {
				fn(repo, "")
			}
		}
	case "session.fork":
		if sv := w.st.ActiveSession.Peek(); sv != nil {
			w.forkSessionAsync(sv.Session.ID, "")
		}
	case "session.attach_acp":
		w.openACPSessionsAsync()
	case "session.search_all":
		if w.st.Nav != nil {
			w.st.Nav.SessionSearchOpen.Set(true)
			w.openSessionSearch()
		}
	case "git.worktrees":
		w.openWorktreesAsync()
	case "session.copy_md":
		w.exportSessionMarkdownAsync("", "", app.SessionExportClean, false)
	case "session.export_md":
		w.exportSessionMarkdownAsync("", "", app.SessionExportClean, true)
	case "session.export_md_full":
		w.exportSessionMarkdownAsync("", "", app.SessionExportFull, true)
	case "shortcuts.open":
		if w.st.Nav != nil {
			w.st.Nav.ShortcutsOpen.Set(true)
		}
	case "view.agents":
		w.openAgentsAsync()
	case "settings.open":
		w.openSettingsAsync()
	case "diag.export":
		w.exportDiagLogAsync()
	case "terminal.open_repo":
		repo := strings.TrimSpace(w.st.SelectedRepo.Peek())
		if repo == "" {
			if sv := w.st.ActiveSession.Peek(); sv != nil {
				repo = sv.Session.Repo
			}
		}
		if repo != "" {
			w.runAsync(func() { _ = w.ctrl.OpenTerminal(repo) })
		}
	case "ui.toggle_left":
		w.st.LeftCollapsed.Set(!w.st.LeftCollapsed.Peek())
	case "ui.toggle_right":
		insp := w.st.Inspector
		next := !insp.Collapsed.Peek()
		insp.Collapsed.Set(next)
		if next {
			insp.Maximized.Set(false)
		}
	case "theme.toggle":
		w.toggleTheme()
	}
}

func (w *runtimeWiring) adminActions() views.AdminActions {
	admin := w.st.Admin
	return views.AdminActions{
		OnOpenAgents: w.openAgentsAsync,
		OnBackToWorkbench: func() {
			admin.ActiveView.Set("workbench")
		},
		OnRefreshAgents: func() {
			seq := w.beginAgentsOp()
			w.runAsync(func() {
				defer w.endAgentsOp()
				if cat, err := w.ctrl.RefreshAgents(); err == nil {
					w.applyAgentsCatalogIfLatest(seq, cat)
				}
			})
		},
		OnSaveDefaultRoles: func(roles workflow.RoleBindings) {
			seq := w.beginAgentsOp()
			w.runAsync(func() {
				defer w.endAgentsOp()
				if cat, err := w.ctrl.UpdateDefaultRoles(roles); err == nil {
					w.applyAgentsCatalogIfLatest(seq, cat)
				}
			})
		},
		OnSaveCustomAgent: func(prof app.AgentProfile) {
			seq := w.beginAgentsOp()
			w.runAsync(func() {
				defer w.endAgentsOp()
				if cat, err := w.ctrl.SaveCustomAgent(prof); err == nil {
					w.applyAgentsCatalogIfLatest(seq, cat)
					w.post(func() { admin.ResetAgentForm() })
				}
			})
		},
		OnDeleteCustomAgent: func(id string) {
			seq := w.beginAgentsOp()
			w.runAsync(func() {
				defer w.endAgentsOp()
				if cat, err := w.ctrl.DeleteCustomAgent(id); err == nil {
					w.applyAgentsCatalogIfLatest(seq, cat)
				}
			})
		},
		OnOpenSettings: w.openSettingsAsync,
		OnSaveSettings: w.saveSettings,
		OnPickSettingsDir: func() {
			if w.pickDirFn == nil {
				return
			}
			w.runAsync(func() {
				picked, err := w.pickDirFn("选择本地目录")
				if err != nil || strings.TrimSpace(picked) == "" {
					return
				}
				w.post(func() { admin.SettingsCustomDir.Set(strings.TrimSpace(picked)) })
			})
		},
		OnRefreshDiagLog: w.refreshDiagLogAsync,
		OnCopyDiagLog: func(rawTail string) {
			admin.DiagNotice.Set("")
			admin.DiagError.Set("")
			if strings.TrimSpace(rawTail) == "" {
				admin.DiagNotice.Set("当前暂无诊断日志可复制")
				return
			}
			if w.copyTextFn == nil {
				admin.DiagError.Set("剪贴板不可用，请点击「导出快照」")
				return
			}
			w.copyTextFn(rawTail)
			count := 0
			if log := admin.DiagLog.Peek(); log != nil {
				count = len(log.Entries)
			}
			admin.DiagNotice.Set(fmt.Sprintf("已复制最近 %d 条日志", count))
		},
		OnExportDiagLog: w.exportDiagLogAsync,
		OnOpenPalette: func() {
			if len(admin.Extensions.Peek().Commands) == 0 && w.ctrl != nil {
				cat := w.ctrl.ListExtensions()
				admin.Extensions.Set(cat)
			}
		},
		OnRunPaletteCommand: w.dispatchPaletteCommand,
		OnToggleTheme:       w.toggleTheme,
		OnRenderPanic: func(message, stack string) {
			w.runAsync(func() {
				if w.ctrl != nil {
					w.ctrl.RecordClientDiag("ui.panic_boundary", "render_error", message, stack)
				}
			})
		},
		SpeechSettingsActions: views.SpeechSettingsActions{
			OnRefreshSpeechModels:  w.refreshSpeechModelsAsync,
			OnDownloadSpeechModel:  w.downloadSpeechModelAsync,
			OnCancelSpeechDownload: w.cancelSpeechDownload,
			OnDeleteSpeechModel:    w.deleteSpeechModelAsync,
		},
	}
}
