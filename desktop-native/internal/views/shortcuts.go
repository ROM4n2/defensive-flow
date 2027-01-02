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
		st.Delivery.SystemicDupOpen.Peek() ||
		st.Inspector.DiscardDialogOpen.Peek() ||
		st.Inspector.DirtyDialogOpen.Peek() ||
		(st.GitOps != nil && (st.GitOps.BranchPopoverOpen.Peek() || st.GitOps.StashPopoverOpen.Peek() || st.GitOps.StashDropDialogOpen.Peek() || st.GitOps.WorktreeModalOpen.Peek() || st.GitOps.WorktreeRemoveDialogOpen.Peek())) ||
		(st.Nav != nil && (st.Nav.RenameDialogOpen.Peek() || st.Nav.DeleteDialogOpen.Peek() || st.Nav.ShortcutsOpen.Peek() || st.Nav.SessionSearchOpen.Peek() || st.Nav.ACPSessionsOpen.Peek())) ||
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

	// Ctrl+Alt+S：切换右侧检查器的只读旁聊标签（非美式 Windows 键盘 AltGr 等同 Ctrl+Alt，可改用 /btw 或按钮入口）。
	ui.Shortcut(ui.Cmd|ui.Alt, ui.KeyS, func() {
		if sh.hasBlockingModalOpen() {
			return
		}
		insp := sh.state.Inspector
		if !insp.Collapsed.Peek() && insp.TabID() == InspectorTabSideChat {
			insp.Maximized.Set(false)
			insp.Collapsed.Set(true)
			return
		}
		insp.SetTabID(InspectorTabSideChat)
		insp.Collapsed.Set(false)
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

	// Ctrl+Shift+A：跳转到下一条待处理对话。
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyA, func() {
		if sh.hasBlockingModalOpen() || sh.actions.OnJumpNextAttention == nil {
			return
		}
		sh.actions.OnJumpNextAttention()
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

	// Ctrl+Shift+F：打开/关闭跨会话全文搜索弹窗。
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyF, func() {
		if sh.state.Nav == nil {
			return
		}
		if sh.state.Nav.SessionSearchOpen.Peek() {
			sh.state.Nav.SessionSearchOpen.Set(false)
			return
		}
		if sh.hasBlockingModalOpen() {
			return
		}
		sh.state.Nav.SessionSearchOpen.Set(true)
		if sh.actions.OnOpenSessionSearch != nil {
			sh.actions.OnOpenSessionSearch()
		}
	})

	// Ctrl+F：展开/收起当前对话内搜索条。
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		if sh.hasBlockingModalOpen() || sh.state.ActiveSession.Peek() == nil || sh.state.ChatFlow == nil {
			return
		}
		next := !sh.state.ChatFlow.ChatSearchOpen.Peek()
		sh.state.ChatFlow.ChatSearchOpen.Set(next)
		if !next {
			sh.state.ChatFlow.ChatSearchOnlyMatches.Set(false)
		}
	})

	// Ctrl+Tab / Ctrl+Shift+Tab：按 MRU 循环切换会话。
	ui.Shortcut(ui.Ctrl, ui.KeyTab, func() {
		if !sh.hasBlockingModalOpen() && sh.actions.OnCycleSession != nil {
			sh.actions.OnCycleSession(1)
		}
	})
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() {
		if !sh.hasBlockingModalOpen() && sh.actions.OnCycleSession != nil {
			sh.actions.OnCycleSession(-1)
		}
	})

	// Alt+← / Alt+→ 及鼠标侧键 KeyBack / KeyForward：导航历史回退与前进。
	goBack := func() {
		if !sh.hasBlockingModalOpen() && sh.actions.OnNavBack != nil {
			sh.actions.OnNavBack()
		}
	}
	goForward := func() {
		if !sh.hasBlockingModalOpen() && sh.actions.OnNavForward != nil {
			sh.actions.OnNavForward()
		}
	}
	ui.Shortcut(ui.Alt, ui.KeyLeft, goBack)
	ui.Shortcut(0, ui.KeyBack, goBack)
	ui.Shortcut(ui.Alt, ui.KeyRight, goForward)
	ui.Shortcut(0, ui.KeyForward, goForward)

	// F2：重命名当前活跃对话。
	ui.Shortcut(0, ui.KeyF2, func() {
		if sh.hasBlockingModalOpen() || sh.state.Nav == nil {
			return
		}
		sv := sh.state.ActiveSession.Peek()
		if sv == nil {
			return
		}
		title := sv.Session.Title
		if title == "" {
			title = "新对话"
		}
		sh.state.Nav.RenameSessionID.Set(sv.Session.ID)
		sh.state.Nav.RenameTitle.Set(title)
		sh.state.Nav.RenameDialogOpen.Set(true)
	})

	// Alt+S：暂存当前输入框草稿，若为空则打开/收起草稿暂存箱。
	ui.Shortcut(ui.Alt, ui.KeyS, func() {
		if sh.hasBlockingModalOpen() || sh.state.Media == nil {
			return
		}
		sv := sh.state.ActiveSession.Peek()
		if sv == nil {
			return
		}
		lane := normalizeLane(sh.state.ActiveLane.Peek())
		draftSig := sh.state.DraftMain
		if lane != "main" {
			draftSig = sh.state.DraftTrib
		}
		if draftSig.Peek() != "" && sh.actions.OnStashDraft != nil {
			sh.actions.OnStashDraft(sv.Session.ID + ":" + lane)
			return
		}
		sh.state.Media.DraftStashOpen.Set(!sh.state.Media.DraftStashOpen.Peek())
	})

	// Ctrl+= / Ctrl+- / Ctrl+0：全局字号缩放与重置。
	ui.Shortcut(ui.Cmd, ui.KeyEqual, func() {
		if sh.actions.OnAdjustFontScale != nil {
			sh.actions.OnAdjustFontScale(1)
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyMinus, func() {
		if sh.actions.OnAdjustFontScale != nil {
			sh.actions.OnAdjustFontScale(-1)
		}
	})
	ui.Shortcut(ui.Cmd, ui.Key0, func() {
		if sh.actions.OnResetFontScale != nil {
			sh.actions.OnResetFontScale()
		}
	})

	// Ctrl+/：打开或关闭快捷键速查表。
	ui.Shortcut(ui.Cmd, ui.KeySlash, func() {
		if sh.state.Nav == nil {
			return
		}
		if sh.state.Nav.ShortcutsOpen.Peek() {
			sh.state.Nav.ShortcutsOpen.Set(false)
			return
		}
		if sh.hasBlockingModalOpen() {
			return
		}
		sh.state.Nav.ShortcutsOpen.Set(true)
	})

	// Ctrl+Shift+C：复制当前泳道最新一条助手回复。
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyC, func() {
		if sh.hasBlockingModalOpen() || sh.state.ActiveSession.Peek() == nil {
			return
		}
		text := LatestAssistantReplyText(sh.state)
		if text == "" {
			sh.state.StatusNotice.Set("当前泳道暂无可复制的助手回复")
			return
		}
		if sh.actions.OnCopyText != nil {
			sh.actions.OnCopyText(text, "已复制最新助手回复")
		}
	})

	// Ctrl+Shift+Y / Ctrl+Shift+N：快速允许或取消首张待审批权限请求。
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyY, func() {
		if sh.hasBlockingModalOpen() || sh.actions.OnRespondPermission == nil {
			return
		}
		sv := sh.state.ActiveSession.Peek()
		if sv == nil {
			return
		}
		p, ok := firstPendingPermissionForSession(sh.state, sv.Session.ID)
		if !ok || len(p.Options) == 0 {
			return
		}
		if chosen := preferredAllowOptionID(p); chosen != "" {
			sh.actions.OnRespondPermission(p.RequestID, chosen, false)
		}
	})
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyN, func() {
		if sh.hasBlockingModalOpen() || sh.actions.OnRespondPermission == nil {
			return
		}
		sv := sh.state.ActiveSession.Peek()
		if sv == nil {
			return
		}
		if p, ok := firstPendingPermissionForSession(sh.state, sv.Session.ID); ok {
			sh.actions.OnRespondPermission(p.RequestID, "", true)
		}
	})

	// Esc（无弹窗打开）：优先关闭对话搜索条，否则中止流式回复。
	ui.Shortcut(0, ui.KeyEscape, func() {
		if sh.hasBlockingModalOpen() {
			return
		}
		if sh.state.ChatFlow != nil && sh.state.ChatFlow.ChatSearchOpen.Peek() {
			sh.state.ChatFlow.ChatSearchOpen.Set(false)
			sh.state.ChatFlow.ChatSearchOnlyMatches.Set(false)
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
