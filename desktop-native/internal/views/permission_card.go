package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func permissionNeedsExpand(p workflow.PermissionPrompt) bool {
	det := strings.TrimSpace(p.Detail)
	return len(p.Paths) > 2 || len(det) > 180 || strings.Count(det, "\n") >= 4
}

func (sh *WorkbenchShell) togglePermExpanded(reqID string) {
	if sh.permExpanded == nil || reqID == "" {
		return
	}
	cur := sh.permExpanded.Peek()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		if v {
			next[k] = true
		}
	}
	if next[reqID] {
		delete(next, reqID)
	} else {
		next[reqID] = true
	}
	sh.permExpanded.Set(next)
}

func (sh *WorkbenchShell) renderPermissionCard(sessionID string) {
	ui.Dynamic(func() {
		prompts := sh.state.Controls.PendingPermissions.Get()
		if len(prompts) == 0 {
			return
		}
		var expandedMap map[string]bool
		if sh.permExpanded != nil {
			expandedMap = sh.permExpanded.Get()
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
				needsExpand := permissionNeedsExpand(p)
				expanded := needsExpand && expandedMap[p.RequestID]
				det := strings.TrimSpace(p.Detail)
				hasAlwaysAllow := false
				for _, opt := range p.Options {
					if opt.Kind == "allow_always" {
						hasAlwaysAllow = true
						break
					}
				}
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
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							if needsExpand {
								toggleLabel := "展开完整参数"
								if expanded {
									toggleLabel = "收起详情"
								}
								reqID := p.RequestID
								ui.ButtonBase().
									Label(toggleLabel).
									OnClick(func() {
										sh.togglePermExpanded(reqID)
									}).
									Style(s.Padding(1, 6), s.Radius(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(Semantic.SubtleBg))).
									Children(func() {
										ui.Text(toggleLabel).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(Semantic.Accent))
									})
							}
							if p.Kind != "" {
								ui.Text(p.Kind).Style(
									s.FontSize(10), s.Padding(1, 6), s.Radius(4),
									s.Background(Semantic.SubtleBg), s.TextColor(Semantic.WarningText),
								)
							}
						})
					})
					if len(p.Paths) > 0 {
						pathsStyle := s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						if !expanded {
							pathsStyle = s.Of(pathsStyle, s.MaxLines(2))
						}
						ui.Text("路径: "+strings.Join(p.Paths, ", ")).Style(pathsStyle)
					}
					if det != "" {
						detStyle := s.Of(
							s.FontSize(11), s.Width(s.Fill),
							s.Padding(4, 6), s.Radius(4),
							s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.Text),
						)
						if !expanded {
							detStyle = s.Of(detStyle, s.MaxLines(4))
						}
						ui.Text(det).Style(detStyle)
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
							case "allow_always":
								btnStyle = s.Of(
									s.Padding(4, 10), s.Radius(6),
									s.Background(Semantic.WarningSoft),
									s.BorderWidth(1), s.BorderColor(Semantic.WarningBorder),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
								)
								textColor = Semantic.WarningText
							case "reject_once", "reject_always":
								btnStyle = s.Of(styleSoftDangerBtn, s.Padding(4, 10))
								textColor = Semantic.Danger
							}
							label := o.Name
							if strings.TrimSpace(label) == "" {
								label = o.ID
							}
							isAlways := o.Kind == "allow_always"
							ui.ButtonBase().
								Label("审批:"+label).
								OnClick(func() {
									if sh.actions.OnRespondPermission != nil {
										sh.actions.OnRespondPermission(p.RequestID, o.ID, false)
									}
								}).
								Style(btnStyle).
								Children(func() {
									ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
										if isAlways {
											ui.Icon(iconAlert).Style(s.Width(12), s.Height(12), s.TextColor(Semantic.WarningText))
										}
										ui.Text(label).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(textColor))
										if isAlways && !strings.Contains(label, "永久") && !strings.Contains(label, "始终") {
											ui.Text("永久").Style(
												s.FontSize(9), s.FontWeight(s.Semibold),
												s.Padding(0, 4), s.Radius(3),
												s.Background(Semantic.SubtleBg), s.TextColor(Semantic.WarningText),
											)
										}
									})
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
							hint := "请手动点击审批选项 · Ctrl+Shift+N 取消"
							if preferredAllowOptionID(p) != "" {
								hint = "Ctrl+Shift+Y 允许一次 · Ctrl+Shift+N 取消"
							}
							ui.Text(hint).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
						}
					})
					if hasAlwaysAllow {
						ui.Text("含永久授权选项：请核对完整参数后手动点击，快捷键不会自动触发").
							Style(s.FontSize(10), s.TextColor(Semantic.WarningText))
					}
				})
			}
		})
	})
}
