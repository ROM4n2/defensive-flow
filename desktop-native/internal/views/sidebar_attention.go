package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderSidebarAttentionQueue() {
	ui.Dynamic(func() {
		sessions := sh.state.Sessions.Get()
		activeSess := sh.state.ActiveSession.Get()
		snap := sh.state.Snapshot.Get()
		permsBy := sh.state.Controls.PendingPermsBySession.Get()
		bgReasons := sh.state.ChatFlow.BackgroundAttention.Get()
		items := controller.CollectAttentionItems(sessions, activeSess, snap, permsBy, bgReasons)
		if len(items) == 0 {
			return
		}
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(8, 10),
			s.Gap(6),
			s.Radius(8),
			s.Background(Semantic.WarningSoft),
			s.BorderWidth(1),
			s.BorderColor(Semantic.WarningBorder),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(iconAlert).Style(s.Width(13), s.Height(13), s.TextColor(Semantic.WarningText), s.NoShrink(true))
					ui.Text(fmt.Sprintf("待处理队列 (%d)", len(items))).Style(
						s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(Semantic.WarningText), s.MaxLines(1),
					)
				})
				ui.Button("下一条").
					Label("跳转下一条待处理对话").
					Tooltip("跳转到下一条待处理对话 ("+ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyA)+")").
					OnClick(func() {
						if sh.actions.OnJumpNextAttention != nil {
							sh.actions.OnJumpNextAttention()
							return
						}
						if sh.actions.OnSelectSession != nil {
							sh.actions.OnSelectSession(items[0].SessionID)
						}
					}).
					Style(s.Padding(2, 7), s.FontSize(11), s.Radius(5))
			})
			limit := min(len(items), 3)
			for _, it := range items[:limit] {
				item := it
				ui.ButtonBase().
					Label("处理待办:"+item.Title).
					Tooltip(item.Title+" · "+item.Reason).
					OnClick(func() {
						if sh.actions.OnSelectSession != nil {
							sh.actions.OnSelectSession(item.SessionID)
						}
					}).
					Style(
						s.Width(s.Fill),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Gap(6),
						s.Padding(4, 6),
						s.Radius(5),
						s.Background(Semantic.CardBg),
						s.BorderWidth(1),
						s.BorderColor(Semantic.WarningBorder),
						s.Cursor(s.CursorPointer),
						styleRowHover,
					).
					Children(func() {
						ui.Text(item.Title).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Grow(1))
						ui.Text(item.Reason).Style(s.FontSize(10), s.TextColor(Semantic.WarningText), s.MaxLines(1), s.NoShrink(true))
					})
			}
			if len(items) > limit {
				ui.Text(fmt.Sprintf("还有 %d 条待处理对话…", len(items)-limit)).Style(
					s.FontSize(10), s.TextColor(Semantic.WarningText),
				)
			}
		})
	})
}
