package views

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderProjectExternalSessions(repo string) {
	nav := sh.state.Nav
	if nav == nil || nav.ExternalSessions == nil || nav.ExternalSessionsLoading == nil {
		return
	}
	ui.Dynamic(func() {
		items := nav.ExternalSessions.Get()
		loading := nav.ExternalSessionsLoading.Get()
		if len(items) == 0 && !loading {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Divider()
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				header := fmt.Sprintf("本仓库近期外部会话（%d）", len(items))
				if loading && len(items) == 0 {
					header = "正在扫描本仓库近期外部会话…"
				}
				ui.Text(header).Style(
					s.FontSize(12),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.TextMuted),
				)
				ui.Button("刷新").Label("刷新本仓库外部会话").OnClick(func() {
					if sh.actions.OnRefreshExternalSessions != nil {
						sh.actions.OnRefreshExternalSessions(repo)
					}
				}).Style(
					s.Padding(2, 8),
					s.FontSize(11),
					s.Radius(6),
					s.Background(Semantic.SubtleBg),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				)
			})
			for _, ext := range items {
				item := ext
				title := item.Title
				if title == "" {
					title = item.RemoteSessionID
				}
				ts := ""
				if parsed, err := time.Parse(time.RFC3339, item.UpdatedAt); err == nil {
					ts = shortRelativeTime(parsed)
				}
				ui.Row().
					Label("接力外部会话:" + item.RemoteSessionID).
					OnClick(func() {
						if sh.actions.OnAttachExternalSession != nil {
							sh.actions.OnAttachExternalSession(repo, item.ProfileID, item.RemoteSessionID, item.Title)
						}
					}).
					Style(
						styleRowHover,
						s.Width(s.Fill),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Padding(8, 12),
						s.Background(Semantic.SubtleBg),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Cursor(s.CursorPointer),
					).
					Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1)).Children(func() {
							ui.Badge(item.SourceLabel).Style(
								s.Background(Semantic.AccentSoft),
								s.TextColor(Semantic.Accent),
								s.BorderWidth(1),
								s.BorderColor(Semantic.AccentBorder),
							)
							ui.Text(title).Style(s.FontSize(13), s.MaxLines(1), s.TextColor(s.Palette.Text))
						})
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							if ts != "" {
								ui.Text(ts).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							}
							ui.Badge("一键接力").Style(
								s.Background(Semantic.CardBg),
								s.TextColor(s.Palette.TextMuted),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
							)
						})
					})
			}
		})
	})
}
