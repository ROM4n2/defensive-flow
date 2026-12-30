package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderProjectHomeHeader(repo string) {
	ui.Dynamic(func() {
		info := sh.state.ProjectInfo.Get()
		projects := sh.state.Projects.Get()
		collapsed := sh.state.LeftCollapsed.Get()
		name := projectDisplayName(repo, info, projects)

		ui.Row().Style(
			stylePanelHeader,
			s.Width(s.Fill),
			s.Padding(8, 14),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
		).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				if collapsed {
					iconButton(iconSidebarExpand, "展开左侧栏", func() {
						sh.state.LeftCollapsed.Set(false)
					}, s.TextColor(s.Palette.TextMuted))
				}
				ui.Text(name).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				if info != nil && info.Branch != "" {
					ui.Row().Style(
						s.Align(s.Center),
						s.Gap(4),
						s.Padding(2, 8),
						s.Radius(12),
						s.Background(Semantic.AccentSoft),
						s.BorderWidth(1),
						s.BorderColor(Semantic.AccentBorder),
					).Children(func() {
						ui.Icon(iconGitBranch).Style(s.Width(12), s.Height(12), s.TextColor(Semantic.Accent))
						ui.Text(info.Branch).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(Semantic.Accent))
					})
				}
				if info != nil {
					if info.Clean {
						ui.Badge("工作树干净").Style(
							s.Background(Semantic.SuccessSoft),
							s.TextColor(Semantic.Success),
						)
					} else {
						ui.Badge("有未提交改动").Style(
							s.Background(Semantic.WarningSoft),
							s.TextColor(Semantic.WarningText),
							s.BorderWidth(1),
							s.BorderColor(Semantic.WarningBorder),
						)
					}
				}
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				sh.renderDFSStatusBadge()
				sh.terminalDrawerToggleButton()
				ui.ButtonBase().
					Label("终端").
					Tooltip("在外部终端打开仓库").
					OnClick(func() {
						if sh.actions.OnOpenTerminal != nil {
							sh.actions.OnOpenTerminal(repo)
						}
					}).
					Style(
						s.Align(s.Center),
						s.Gap(5),
						s.Padding(4, 10),
						s.Radius(6),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed)),
						s.Cursor(s.CursorPointer),
					).
					Children(func() {
						ui.Icon(iconTerminal).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
						ui.Text("终端").Style(s.FontSize(12), s.TextColor(s.Palette.Text))
					})
				sh.inspectorToggleButton()
			})
		})
	})
}

func (sh *WorkbenchShell) renderEmptyWelcome() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Dynamic(func() {
			if sh.state.LeftCollapsed.Get() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(8, 14)).Children(func() {
					iconButton(iconSidebarExpand, "展开左侧栏", func() {
						sh.state.LeftCollapsed.Set(false)
					}, s.TextColor(s.Palette.TextMuted))
				})
			}
		})
		ui.Column().Style(
			s.Grow(1),
			s.Width(s.Fill),
			s.Justify(s.Center),
			s.Align(s.Center),
			s.Padding(24),
		).Children(func() {
			ui.Column().Style(
				styleCardRaised,
				s.Width(s.Fill),
				s.MaxWidth(520),
				s.Padding(28, 32),
				s.Align(s.Center),
				s.Gap(14),
			).Children(func() {
				ui.Box().Style(
					s.Padding(12),
					s.Radius(12),
					s.Background(Semantic.AccentSoft),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
				).Children(func() {
					ui.Icon(iconFolderOpen).Style(s.Width(24), s.Height(24), s.TextColor(Semantic.Accent))
				})
				ui.Text("dfs-flow 工作台").Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				ui.Text("从左侧选择或添加一个本地 Git 项目，开启只读护栏保护下的协调者对话与并行隔离支流。").Style(
					s.FontSize(13),
					s.TextColor(s.Palette.TextMuted),
				)
				ui.Row().Style(s.Gap(12), s.Wrap(true), s.Justify(s.Center)).Children(func() {
					renderEmptyHintPill(iconCheck, "主河道只读护栏")
					renderEmptyHintPill(iconGitBranch, "并行隔离支流")
					renderEmptyHintPill(iconAgents, "多 Agent 协同")
				})
				ui.ButtonBase().
					Label("添加项目").
					OnClick(func() {
						if sh.actions.OnAddProject != nil {
							sh.actions.OnAddProject()
						}
					}).
					Style(stylePrimaryBtn, s.Padding(8, 18), s.Gap(6), s.Align(s.Center)).
					Children(func() {
						ui.Icon(iconPlus).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.AccentText))
						ui.Text("添加项目").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.AccentText))
					})
			})
		})
	})
}

func renderEmptyHintPill(svg *ui.SVG, text string) {
	ui.Row().Style(
		s.Align(s.Center),
		s.Gap(4),
		s.Padding(4, 8),
		s.Radius(6),
		s.Background(Semantic.SubtleBg),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Icon(svg).Style(s.Width(12), s.Height(12), s.TextColor(Semantic.Accent))
		ui.Text(text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}
