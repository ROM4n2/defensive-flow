package views

import (
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) hasBlockingModalOpen() bool {
	st := sh.state
	if st == nil {
		return false
	}
	return st.Admin.PaletteOpen.Peek() ||
		st.Admin.SettingsOpen.Peek() ||
		st.Controls.ModelPickerOpen.Peek() ||
		st.Controls.ContextPopoverOpen.Peek() ||
		st.DFS.ModalOpen.Peek() ||
		st.CloseConfirmOpen.Peek() ||
		st.Delivery.AcceptanceOpen.Peek() ||
		st.Delivery.HandoffPreviewOpen.Peek() ||
		st.Delivery.HandoffMenuOpen.Peek() ||
		st.Inspector.DiscardDialogOpen.Peek() ||
		st.Inspector.DirtyDialogOpen.Peek() ||
		st.ShowBranchDrawer.Peek()
}

func (sh *WorkbenchShell) registerGlobalShortcuts() {
	// Ctrl+N：在当前仓库新建对话。
	ui.Shortcut(ui.Cmd, ui.KeyN, func() {
		if sh.hasBlockingModalOpen() || sh.actions.OnNewSession == nil {
			return
		}
		repo := sh.state.SelectedRepo.Peek()
		if repo == "" {
			if sv := sh.state.ActiveSession.Peek(); sv != nil {
				repo = sv.Session.Repo
			}
		}
		if repo != "" {
			sh.actions.OnNewSession(repo, "")
		}
	})

	// Ctrl+B：折叠/展开左侧栏。
	ui.Shortcut(ui.Cmd, ui.KeyB, func() {
		sh.state.LeftCollapsed.Set(!sh.state.LeftCollapsed.Peek())
	})

	// Ctrl+\：切换右侧检查器。
	ui.Shortcut(ui.Cmd, ui.KeyBackslash, func() {
		insp := sh.state.Inspector
		next := !insp.Collapsed.Peek()
		if next {
			insp.Maximized.Set(false)
		}
		insp.Collapsed.Set(next)
	})

	// Ctrl+`：切换底部内置终端抽屉。
	ui.Shortcut(ui.Cmd, ui.KeyBackquote, func() {
		if sh.hasBlockingModalOpen() {
			return
		}
		if sh.actions.OnToggleTerminalDrawer != nil {
			sh.actions.OnToggleTerminalDrawer()
			return
		}
		sh.state.Terminal.Collapsed.Set(!sh.state.Terminal.Collapsed.Peek())
	})

	// Ctrl+Shift+M：打开模型选择器。
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyM, func() {
		if sh.hasBlockingModalOpen() {
			return
		}
		ctrl := sh.state.Controls
		snap := ctrl.Snapshot.Peek()
		for _, opt := range snap.ConfigOptions {
			if opt.Category == "model" || opt.ID == "model" {
				ctrl.ModelPickerConfigID.Set(opt.ID)
				ctrl.ModelPickerQuery.Set("")
				ctrl.ModelPickerOpen.Set(true)
				return
			}
		}
	})

	// Esc（无弹窗打开且当前泳道发送中）：中止流式回复。
	ui.Shortcut(0, ui.KeyEscape, func() {
		if sh.hasBlockingModalOpen() {
			return
		}
		sv := sh.state.ActiveSession.Peek()
		if sv == nil {
			return
		}
		sid := sv.Session.ID
		lane := normalizeLane(sh.state.ActiveLane.Peek())
		if lane == "main" {
			if sh.state.MainSending.Peek()[sid] && sh.actions.OnCancelMain != nil {
				sh.actions.OnCancelMain()
			}
			return
		}
		if sh.state.TribSending.Peek()[sid+":"+lane] && sh.actions.OnCancelTrib != nil {
			sh.actions.OnCancelTrib(lane)
		}
	})
}
