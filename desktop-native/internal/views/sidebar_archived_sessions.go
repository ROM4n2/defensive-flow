package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderArchivedSessionsSection() {
	ui.Dynamic(func() {
		sessions := sh.state.Sessions.Get()
		query := sh.state.ChatFlow.SidebarQuery.Get()
		archived := controller.FilterArchivedSessions(sessions, query)
		if len(archived) == 0 {
			return
		}
		expanded := sh.state.ChatFlow.ArchivedSessionsOpen.Get() || strings.TrimSpace(query) != ""
		caret := iconChevronRight
		if expanded {
			caret = iconChevronDown
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(6, 0, 0, 0), s.Gap(3)).Children(func() {
			ui.ButtonBase().
				Label("切换已归档对话").
				OnClick(func() {
					sh.state.ChatFlow.ArchivedSessionsOpen.Set(!sh.state.ChatFlow.ArchivedSessionsOpen.Peek())
				}).
				Style(
					s.Width(s.Fill),
					s.Justify(s.Start),
					s.Align(s.Center),
					s.Gap(5),
					s.Padding(4, 6),
					s.Radius(5),
					s.Cursor(s.CursorPointer),
					styleRowHover,
				).
				Children(func() {
					ui.Icon(caret).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
					ui.Text(fmt.Sprintf("已归档对话 (%d)", len(archived))).Style(
						s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted),
					)
				})
			if !expanded {
				return
			}
			for _, sess := range archived {
				item := sess
				title := item.Title
				if title == "" {
					title = "新对话"
				}
				ui.Row().Group().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Gap(4),
					s.Padding(3, 6, 3, 18),
					s.Radius(5),
					styleRowHover,
				).Children(func() {
					ui.Column().
						Label("已归档:"+title).
						Tooltip(title).
						OnClick(func() {
							if sh.actions.OnSelectSession != nil {
								sh.actions.OnSelectSession(item.ID)
							}
						}).
						Style(s.Grow(1), s.Gap(1), s.Cursor(s.CursorPointer)).
						Children(func() {
							ui.Text(title).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
							if item.RepoName != "" {
								ui.Text(item.RepoName).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
							}
						})
					if sh.actions.OnToggleArchiveSession != nil {
						ui.Button("恢复").
							Label("取消归档:"+title).
							Tooltip("恢复到项目列表").
							OnClick(func() {
								sh.actions.OnToggleArchiveSession(item.ID, false)
							}).
							Style(s.Padding(2, 6), s.FontSize(10), s.Radius(4), s.NoShrink(true))
					}
				})
			}
		})
	})
}
