package views

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderPermissionCard(sessionID string) {
	ui.Dynamic(func() {
		prompts := sh.state.Controls.PendingPermissions.Get()
		if len(prompts) == 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16, 4, 16), s.Gap(8)).Children(func() {
			shownHint := false
			for _, pr := range prompts {
				p := pr
				if p.SessionKey != "" && p.SessionKey != sessionID {
					continue
				}
				isFirstCard := !shownHint
				shownHint = true
				ui.Column().Style(
					styleCard,
					s.Width(s.Fill),
					s.Padding(10, 12),
					s.Gap(6),
					s.Background(Semantic.WarningSoft),
					s.BorderWidth(1),
					s.BorderColor(Semantic.WarningBorder),
				).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Icon(iconAlert).Style(s.Width(14), s.Height(14), s.TextColor(Semantic.WarningText))
							title := strings.TrimSpace(p.Title)
							if title == "" {
								title = "等待权限审批"
							}
							ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
						})
						if p.Kind != "" {
							ui.Text(p.Kind).Style(
								s.FontSize(10), s.Padding(1, 6), s.Radius(4),
								s.Background(Semantic.SubtleBg), s.TextColor(Semantic.WarningText),
							)
						}
					})
					if len(p.Paths) > 0 {
						ui.Text("路径: "+strings.Join(p.Paths, ", ")).
							Style(s.FontSize(11), s.MaxLines(2), s.TextColor(s.Palette.TextMuted))
					}
					if det := strings.TrimSpace(p.Detail); det != "" {
						ui.Text(det).Style(
							s.FontSize(11), s.MaxLines(4),
							s.Padding(4, 6), s.Radius(4),
							s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.Text),
						)
					}
					ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
						for _, opt := range p.Options {
							o := opt
							btnStyle := s.Of(
								styleRowHover, s.Padding(4, 10), s.Radius(6),
								s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
								s.Cursor(s.CursorPointer),
							)
							textColor := s.Palette.Text
							switch o.Kind {
							case "allow_once":
								btnStyle = s.Of(stylePrimaryBtn, s.Padding(4, 10))
								textColor = s.Palette.AccentText
							case "reject_once", "reject_always":
								btnStyle = s.Of(styleSoftDangerBtn, s.Padding(4, 10))
								textColor = Semantic.Danger
							}
							label := o.Name
							if strings.TrimSpace(label) == "" {
								label = o.ID
							}
							ui.ButtonBase().
								Label("审批:"+label).
								OnClick(func() {
									if sh.actions.OnRespondPermission != nil {
										sh.actions.OnRespondPermission(p.RequestID, o.ID, false)
									}
								}).
								Style(btnStyle).
								Children(func() {
									ui.Text(label).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(textColor))
								})
						}
						ui.ButtonBase().
							Label("审批:取消").
							OnClick(func() {
								if sh.actions.OnRespondPermission != nil {
									sh.actions.OnRespondPermission(p.RequestID, "", true)
								}
							}).
							Style(s.Padding(4, 8), s.Radius(6), s.Cursor(s.CursorPointer)).
							Children(func() {
								ui.Text("取消").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							})
						if isFirstCard {
							ui.Text("Ctrl+Shift+Y 允许 · Ctrl+Shift+N 取消").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
						}
					})
				})
			}
		})
	})
}
