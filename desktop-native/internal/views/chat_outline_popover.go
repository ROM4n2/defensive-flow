package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderChatOutlinePopover(messages []app.SessionMessage) {
	if sh.state.Nav == nil || len(messages) == 0 {
		return
	}
	entries := controller.BuildTurnOutline(messages)
	if len(entries) == 0 {
		return
	}
	open := sh.state.Nav.OutlinePopoverOpen
	anchor := ui.ButtonBase().
		Label("对话大纲").
		Tooltip("按提问轮次快速跳转").
		OnClick(func() { open.Set(!open.Peek()) }).
		Style(
			styleRowHover, s.Padding(5, 9), s.Gap(4), s.Align(s.Center),
			s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
		).
		Children(func() {
			ui.Text(fmt.Sprintf("大纲 (%d)", len(entries))).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.MaxLines(1))
		})
	ui.Popover(anchor, open, func(panel ui.Element) {
		panel.Style(s.Width(320), s.MaxHeight(360), s.Padding(8), s.Gap(6))
		ui.Text(fmt.Sprintf("提问大纲 · %d 轮", len(entries))).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				total := len(messages)
				for idx, e := range entries {
					entry := e
					turnNo := idx + 1
					ui.ButtonBase().
						Label("大纲跳转:" + entry.MessageID).
						OnClick(func() {
							open.Set(false)
							if sh.state.ChatFlow != nil {
								sh.state.ChatFlow.ChatAutoFollow.Set(false)
							}
							maxY := sh.state.ChatScroll.MaxY()
							if maxY > 0 && total > 0 {
								ratio := float32(entry.MessageIndex) / float32(total)
								sh.state.ChatScroll.ScrollTo(0, maxY*ratio)
							}
						}).
						Style(styleRowHover, s.Width(s.Fill), s.Padding(6, 8), s.Radius(6), s.Background(Semantic.SubtleBg), s.Cursor(s.CursorPointer)).
						Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Badge(fmt.Sprintf("#%d", turnNo)).Style(s.Background(Semantic.CardBg), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
								ui.Text(entry.Preview).Style(s.Grow(1), s.FontSize(11), s.TextColor(s.Palette.Text), s.MaxLines(1))
								if entry.TimeLabel != "" {
									ui.Text(entry.TimeLabel).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								}
							})
						})
				}
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
}
