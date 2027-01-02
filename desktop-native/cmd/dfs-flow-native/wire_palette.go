package main

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) dispatchPaletteCommand(commandID string) {
	switch commandID {
	case "project.add":
		if fn := w.actions().OnAddProject; fn != nil {
			fn()
		}
	case "session.new":
		repo := w.currentRepoPeek()
		if repo != "" {
			if fn := w.actions().OnNewSession; fn != nil {
				fn(repo, "")
			}
		}
	case "session.rename":
		if w.st.Nav != nil {
			if sv := w.st.ActiveSession.Peek(); sv != nil {
				title := sv.Session.Title
				if title == "" {
					title = "新对话"
				}
				w.st.Nav.RenameSessionID.Set(sv.Session.ID)
				w.st.Nav.RenameTitle.Set(title)
				w.st.Nav.RenameDialogOpen.Set(true)
			}
		}
	case "session.next_attention":
		w.jumpNextAttention()
	case "session.copy_last_reply":
		text := views.LatestAssistantReplyText(w.st)
		if text == "" {
			w.st.StatusNotice.Set("当前泳道暂无可复制的助手回复")
			return
		}
		if w.copyTextFn != nil {
			w.copyTextFn(text)
			w.st.StatusNotice.Set("已复制最新助手回复")
			return
		}
		w.st.StatusNotice.Set("剪贴板不可用")
	case "side_chat.toggle":
		insp := w.st.Inspector
		if !insp.Collapsed.Peek() && insp.TabID() == views.InspectorTabSideChat {
			insp.Maximized.Set(false)
			insp.Collapsed.Set(true)
			return
		}
		insp.SetTabID(views.InspectorTabSideChat)
		insp.Collapsed.Set(false)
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
	case "quota.refresh":
		if w.quota != nil {
			w.quota.RefreshAsync(true)
			w.st.StatusNotice.Set("正在刷新本地订阅额度…")
		}
	case "settings.open":
		w.openSettingsAsync()
	case "diag.export":
		w.exportDiagLogAsync()
	case "terminal.toggle":
		w.toggleTerminalDrawer()
	case "terminal.toggle_dock":
		next := workflow.TerminalDockRight
		if workflow.NormalizeTerminalDock(w.st.Terminal.DockMode.Peek()) == workflow.TerminalDockRight {
			next = workflow.TerminalDockBottom
		}
		w.setTerminalDock(next)
	case "terminal.open_repo":
		if repo := w.currentRepoPeek(); repo != "" {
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
	case "inspector.diff":
		insp := w.st.Inspector
		insp.SetTabID(views.InspectorTabDiff)
		insp.Collapsed.Set(false)
		if repo := w.currentRepoPeek(); repo != "" {
			w.loadWTDiffAsync(repo)
		}
	case "theme.toggle":
		w.toggleTheme()
	}
}

func (w *runtimeWiring) currentRepoPeek() string {
	repo := strings.TrimSpace(w.st.SelectedRepo.Peek())
	if repo == "" {
		if sv := w.st.ActiveSession.Peek(); sv != nil {
			repo = strings.TrimSpace(sv.Session.Repo)
		}
	}
	return repo
}
