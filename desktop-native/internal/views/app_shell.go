package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WorkbenchShell 组装 Wave M1 原生工作台顶层分栏、错误/状态条与窗口关闭确认弹窗。
type WorkbenchShell struct {
	state        *UIState
	actions      Actions
	permExpanded *ui.Signal[map[string]bool]
}

// NewWorkbenchShell 创建顶层工作台视图壳。
func NewWorkbenchShell(state *UIState, actions Actions) *WorkbenchShell {
	if state == nil {
		state = NewUIState()
	}
	return &WorkbenchShell{
		state:        state,
		actions:      actions,
		permExpanded: ui.NewSignalFunc(map[string]bool{}, nil),
	}
}

// State 返回视图共享信号状态。
func (sh *WorkbenchShell) State() *UIState { return sh.state }

// Render 渲染完整工作台根视图。
func (sh *WorkbenchShell) Render() {
	sh.registerGlobalShortcuts()
	ui.Themed(func() *ui.Theme {
		mode := sh.state.ThemeMode.Get()
		var prefs ui.Preferences
		var systemDark bool
		if ctx := ui.Current(); ctx != nil {
			prefs = ctx.Preferences()
			if mode == app.ThemeSystem || (mode != app.ThemeLight && mode != app.ThemeDark) {
				systemDark = ctx.Theme().Dark
			}
		}
		if fs := workflow.ClampFontScale(sh.state.FontScale.Get()); fs != 1.0 {
			if prefs.TextScale > 0 {
				prefs.TextScale *= fs
			} else {
				prefs.TextScale = fs
			}
		}
		return BuildTheme(mode, systemDark, prefs)
	}).Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
	).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Background(s.Palette.Background),
		).Children(func() {
			sh.renderTopBanners()

			ui.Split(sh.state.SidebarWidth, sh.renderSidebar, func() {
				SafeRender(sh.state, sh.actions.OnRenderPanic, sh.renderCenterPane)
			}).
				Collapsed(sh.state.LeftCollapsed).
				Limits(ui.SplitLimits{FirstMin: 210, FirstMax: 360}).
				Reset(264).
				Style(s.Grow(1), s.Width(s.Fill))

			sh.renderAppOverlays()
		})

		sh.renderAcceptanceDrawer()
		sh.renderHandoffMenuDialog()
		sh.renderHandoffPreviewModal()
		sh.renderModelPickerDialog()
		sh.renderDFSModal()
		sh.renderSessionRenameDialog()
		sh.renderSessionDeleteDialog()
		sh.renderShortcutsModal()
		sh.renderWorktreeModal()
		sh.renderSessionSearchModal()
		sh.renderACPSessionsModal()
		sh.renderSystemicDupModal()

		var buttonHandled bool
		ui.AlertDialog(
			sh.state.CloseConfirmOpen,
			"确认关闭工作台",
			"当前有执行中的步骤，关闭窗口将中止本轮、保存停止状态并释放目录锁。确认关闭？",
			ui.AlertButton{
				Label: "继续等待",
				OnClick: func() {
					buttonHandled = true
					if sh.actions.OnCancelClose != nil {
						sh.actions.OnCancelClose()
					}
				},
			},
			ui.AlertButton{
				Label:       "中止并关闭",
				Destructive: true,
				OnClick: func() {
					buttonHandled = true
					if sh.actions.OnConfirmClose != nil {
						sh.actions.OnConfirmClose()
					}
				},
			},
		)

		// Escape 被动关闭 AlertDialog 不会触发按钮 OnClick，此处仅在非按钮关闭时回调 OnCancelClose。
		ui.Watch(sh.state.CloseConfirmOpen.Get, func(open, prev bool) {
			if open {
				buttonHandled = false
				return
			}
			if prev && !buttonHandled && sh.actions.OnCancelClose != nil {
				sh.actions.OnCancelClose()
			}
		})
	})
}

func (sh *WorkbenchShell) renderCenterPane() {
	insp := sh.state.Inspector
	renderCenter := func() {
		ui.DynamicOn(func() string {
			return sh.state.Admin.ActiveView.Get()
		}, func(view string) {
			if view == "agents" {
				sh.renderAgentsView()
				return
			}
			// 仅在活跃会话 ID 真正变更时切换 ProjectHome / ChatPane，避免后台刷新摧毁输入框与流式气泡。
			ui.DynamicOn(func() string {
				sv := sh.state.ActiveSession.Get()
				if sv == nil {
					return ""
				}
				return sv.Session.ID
			}, func(sessionID string) {
				if sessionID == "" {
					sh.renderProjectHome()
					return
				}
				sh.renderChatPane(sessionID)
			})
		})
	}

	renderCenterWithTerminal := func() {
		// 保持 SplitVertical 常驻以保住 ChatPane 零重建；仅 bottom 停靠位挂载终端抽屉，严禁双挂载。
		ui.SplitVertical(sh.state.Terminal.Height, renderCenter, func() {
			ui.DynamicOn(func() string {
				return workflow.NormalizeTerminalDock(sh.state.Terminal.DockMode.Get())
			}, func(dock string) {
				if dock == workflow.TerminalDockRight {
					return
				}
				sh.renderTerminalDrawer()
			})
		}).
			Second().
			Collapsed(func() bool {
				return sh.state.Terminal.Collapsed.Get() ||
					workflow.NormalizeTerminalDock(sh.state.Terminal.DockMode.Get()) == workflow.TerminalDockRight
			}).
			Limits(ui.SplitLimits{SecondMin: 160, SecondMax: 520}).
			Reset(260).
			Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
	}

	ui.DynamicOn(func() bool {
		return insp.Maximized.Get() && !insp.Collapsed.Get()
	}, func(maxed bool) {
		if maxed {
			sh.renderRightInspector()
			return
		}
		ui.Split(insp.Width, renderCenterWithTerminal, sh.renderRightInspector).
			Second().
			Collapsed(insp.Collapsed).
			Limits(ui.SplitLimits{SecondMin: 320, SecondMax: 920}).
			Reset(440).
			Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
	})
}
