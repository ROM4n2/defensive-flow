package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderSidebar() {
	sidebarCol := ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		styleSidebarShell,
	)
	if sh.state.Nav != nil {
		sidebarCol.
			OnFileDragHover(func(over bool) {
				sh.state.Nav.SidebarDropHover.Set(over)
			}).
			OnFileDrop(func(paths []string) {
				sh.state.Nav.SidebarDropHover.Set(false)
				if sh.actions.OnDropProjectDirs != nil {
					sh.actions.OnDropProjectDirs(paths)
				}
			})
	}
	sidebarCol.Children(func() {
		ui.Dynamic(func() {
			if sh.state.Nav == nil || !sh.state.Nav.SidebarDropHover.Get() {
				return
			}
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(6, 12), s.Justify(s.Center), s.Align(s.Center),
				s.Background(Semantic.AccentSoft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(Semantic.AccentBorder),
			).Children(func() {
				ui.Text("松开以添加 Git 项目文件夹").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(Semantic.Accent))
			})
		})
		// 极简单行顶栏：品牌字标 + 无边框常用操作图标（支持拖拽移动无边框窗口）。
		ui.Row().DragWindow().Style(
			s.Width(s.Fill),
			headerTitleBarStyle(6, 12, 8, alwaysTrue, alwaysFalse),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
		).Children(func() {
			ui.Text("dfs-flow").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
				iconButton(iconPlus, "添加项目", func() {
					if sh.actions.OnAddProject != nil {
						sh.actions.OnAddProject()
					}
				}, s.TextColor(s.Palette.TextMuted)).Tooltip("添加项目")
				iconButton(iconCommand, "命令面板", func() {
					sh.state.Admin.PaletteQuery.Set("")
					sh.state.Admin.PaletteSelectedIdx.Set(0)
					if sh.actions.OnOpenPalette != nil {
						sh.actions.OnOpenPalette()
					}
					sh.state.Admin.PaletteOpen.Set(true)
				}, s.TextColor(s.Palette.TextMuted)).Tooltip("命令面板 (Ctrl+K)")
				iconButton(iconSidebarCollapse, "收起左侧栏", func() {
					sh.state.LeftCollapsed.Set(true)
				}, s.TextColor(s.Palette.TextMuted)).Tooltip("收起左侧栏")
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(4, 10, 10, 10), s.Gap(8)).Children(func() {
				sh.renderSidebarAttentionQueue()

				// 项目分组标题与刷新按钮。
				ui.Row().Style(s.Width(s.Fill), s.Padding(2, 4, 0, 4), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Text("项目").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
					ui.Dynamic(func() {
						loading := sh.state.LoadingProjects.Get()
						tip := "刷新项目"
						if loading {
							tip = "刷新中…"
						}
						iconButton(iconRefresh, "刷新项目", func() {
							if sh.actions.OnRefreshProjects != nil {
								sh.actions.OnRefreshProjects()
							}
						}, s.Padding(3), s.TextColor(s.Palette.TextMuted)).Disabled(sh.state.LoadingProjects).Tooltip(tip)
					})
				})

				sh.renderSidebarFilterBar()
				sh.renderProjectTree()
			})
		})

		sh.renderQuotaCapsule(sh.state.Quota, sh.actions.QuotaActions)
		// 底部统一静默导航栏：Agents + 设置 + 主题切换。
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(6, 8),
			s.Gap(4),
			s.Align(s.Center),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.ButtonBase().
				OnClick(func() {
					if sh.actions.OnOpenAgents != nil {
						sh.actions.OnOpenAgents()
						return
					}
					sh.state.Admin.ActiveView.Set("agents")
				}).
				Style(
					styleGhostBtn,
					s.Grow(1),
					s.Justify(s.Center),
					s.Align(s.Center),
					s.Gap(5),
					s.Padding(6, 8),
				).
				Children(func() {
					ui.Icon(iconAgents).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
					ui.Text(func() string {
						agents := sh.state.Agents.Get()
						avail := 0
						for _, a := range agents {
							if a.Available {
								avail++
							}
						}
						if avail > 0 {
							return fmt.Sprintf("Agents (%d)", avail)
						}
						return "Agents"
					}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
				})

			ui.ButtonBase().
				Label("设置").
				OnClick(func() {
					if sh.actions.OnOpenSettings != nil {
						sh.actions.OnOpenSettings()
						return
					}
					sh.state.Admin.SettingsOpen.Set(true)
				}).
				Style(
					styleGhostBtn,
					s.Grow(1),
					s.Justify(s.Center),
					s.Align(s.Center),
					s.Gap(5),
					s.Padding(6, 8),
				).
				Children(func() {
					ui.Icon(iconSettings).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
					ui.Text("设置").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
				})

			ui.Dynamic(func() {
				mode := sh.state.ThemeMode.Get()
				var systemDark bool
				if ctx := ui.Current(); ctx != nil && (mode == app.ThemeSystem || (mode != app.ThemeLight && mode != app.ThemeDark)) {
					systemDark = ctx.Theme().Dark
				}
				svg := themeIconForMode(mode, systemDark)
				tip := fmt.Sprintf("外观主题：%s（点击切换）", ThemeModeLabel(mode))
				iconButton(svg, "切换外观主题", func() {
					if sh.actions.OnToggleTheme != nil {
						sh.actions.OnToggleTheme()
						return
					}
					sh.state.SyncThemeMode(NextThemeMode(sh.state.ThemeMode.Peek()))
				}, s.TextColor(s.Palette.TextMuted)).Tooltip(tip)
			})
		})
	})
}
