package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WorkbenchShell 组装 Wave M1 原生工作台顶层分栏、错误/状态条与窗口关闭确认弹窗。
type WorkbenchShell struct {
	state   *UIState
	actions Actions
}

// NewWorkbenchShell 创建顶层工作台视图壳。
func NewWorkbenchShell(state *UIState, actions Actions) *WorkbenchShell {
	if state == nil {
		state = NewUIState()
	}
	return &WorkbenchShell{state: state, actions: actions}
}

// State 返回视图共享信号状态。
func (sh *WorkbenchShell) State() *UIState { return sh.state }

// Render 渲染完整工作台根视图。
func (sh *WorkbenchShell) Render() {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
	).Children(func() {
		sh.renderTopBanners()

		ui.Split(sh.state.SidebarWidth, sh.renderSidebar, sh.renderCenterPane).
			Collapsed(sh.state.LeftCollapsed).
			Limits(ui.SplitLimits{FirstMin: 210, FirstMax: 360}).
			Reset(264).
			Style(s.Grow(1), s.Width(s.Fill))
	})

	sh.renderAcceptanceDrawer()
	sh.renderHandoffMenuDialog()
	sh.renderHandoffPreviewModal()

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
}

func (sh *WorkbenchShell) renderTopBanners() {
	ui.Dynamic(func() {
		errVal := sh.state.LastError.Get()
		notice := sh.state.StatusNotice.Get()
		if errVal == nil && notice == "" {
			return
		}
		if errVal != nil {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(6, 12),
				s.Justify(s.SpaceBetween),
				s.Align(s.Center),
				s.Background(dangerSoft),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
			).Children(func() {
				msg := errVal.Message
				if errVal.Code != "" {
					msg = "[" + errVal.Code + "] " + msg
				}
				ui.Text(msg).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Grow(1))
				ui.Button("关闭提示").OnClick(func() { sh.state.LastError.Set(nil) }).Style(s.Padding(2, 8), s.FontSize(11))
			})
		}
		if notice != "" {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(5, 12),
				s.Justify(s.SpaceBetween),
				s.Align(s.Center),
				s.Background(jadeBgSoft),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Text(notice).Style(s.FontSize(12), s.TextColor(jadeColor), s.Grow(1))
				ui.Button("×").Label("关闭状态提示").OnClick(func() { sh.state.StatusNotice.Set("") }).Style(s.Padding(1, 6), s.FontSize(11))
			})
		}
	})
}

func (sh *WorkbenchShell) renderCenterPane() {
	insp := sh.state.Inspector
	renderCenter := func() {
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
	}

	ui.DynamicOn(func() bool {
		return insp.Maximized.Get() && !insp.Collapsed.Get()
	}, func(maxed bool) {
		if maxed {
			sh.renderRightInspector()
			return
		}
		ui.Split(insp.Width, renderCenter, sh.renderRightInspector).
			Second().
			Collapsed(insp.Collapsed).
			Limits(ui.SplitLimits{SecondMin: 280, SecondMax: 920}).
			Reset(430).
			Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
	})
}
