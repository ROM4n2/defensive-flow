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
		// 品牌栏与收起按钮。
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(10, 12),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Badge("flow").Style(
					s.Background(Semantic.AccentSoft),
					s.TextColor(Semantic.Accent),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
				)
				ui.Text("dfs-flow").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
			iconButton(iconSidebarCollapse, "收起左侧栏", func() {
				sh.state.LeftCollapsed.Set(true)
			}, s.TextColor(s.Palette.TextMuted))
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(8)).Children(func() {
				// 顶部主操作与快捷导航。
				ui.ButtonBase().
					Label("添加项目").
					OnClick(func() {
						if sh.actions.OnAddProject != nil {
							sh.actions.OnAddProject()
						}
					}).
					Style(stylePrimaryBtn, s.Width(s.Fill), s.Padding(7, 12), s.Gap(6), s.Align(s.Center), s.Justify(s.Center)).
					Children(func() {
						ui.Icon(iconPlus).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.AccentText))
						ui.Text("添加项目").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.AccentText))
					})

				ui.ButtonBase().
					Label("命令面板").
					Tooltip("打开命令面板 (Ctrl+K)").
					OnClick(func() {
						sh.state.Admin.PaletteQuery.Set("")
						sh.state.Admin.PaletteSelectedIdx.Set(0)
						if sh.actions.OnOpenPalette != nil {
							sh.actions.OnOpenPalette()
						}
						sh.state.Admin.PaletteOpen.Set(true)
					}).
					Style(
						s.Width(s.Fill),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Padding(6, 10),
						s.Radius(6),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed)),
						s.Cursor(s.CursorPointer),
					).
					Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Icon(iconCommand).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
							ui.Text("命令面板").Style(s.FontSize(12), s.TextColor(s.Palette.Text))
						})
						ui.Text("Ctrl+K").Style(styleKeycap)
					})

				ui.ButtonBase().
					OnClick(func() {
						if sh.actions.OnOpenAgents != nil {
							sh.actions.OnOpenAgents()
							return
						}
						sh.state.Admin.ActiveView.Set("agents")
					}).
					Style(
						s.Width(s.Fill),
						s.Justify(s.Start),
						s.Align(s.Center),
						s.Gap(6),
						s.Padding(6, 10),
						s.Radius(6),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.Pressed(s.Background(s.Palette.SurfacePressed)),
						s.Cursor(s.CursorPointer),
					).
					Children(func() {
						ui.Icon(iconAgents).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
						ui.Text(func() string {
							agents := sh.state.Agents.Get()
							avail := 0
							for _, a := range agents {
								if a.Available {
									avail++
								}
							}
							return fmt.Sprintf("Agents 管理 (%d/%d)", avail, len(agents))
						}).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
					})

				ui.Button("插件 · 预留").
					Disabled(true).
					Tooltip("插件扩展槽位已按 ADR-0009/0011 预留").
					Style(s.Width(s.Fill), s.FontSize(12))

				ui.Divider()

				// 项目分组标题与刷新按钮。
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Text("项目").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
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
						}, s.TextColor(s.Palette.TextMuted)).Disabled(sh.state.LoadingProjects).Tooltip(tip)
					})
				})

				sh.renderSidebarFilterBar()
				sh.renderProjectTree()
			})
		})

		// 底部设置入口与外观主题快捷切换。
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(8, 10),
			s.Gap(6),
			s.Align(s.Center),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.ButtonBase().
				Label("设置与诊断").
				OnClick(func() {
					if sh.actions.OnOpenSettings != nil {
						sh.actions.OnOpenSettings()
						return
					}
					sh.state.Admin.SettingsOpen.Set(true)
				}).
				Style(
					s.Grow(1),
					s.Justify(s.Center),
					s.Align(s.Center),
					s.Gap(6),
					s.Padding(6, 10),
					s.Radius(6),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
					s.Cursor(s.CursorPointer),
				).
				Children(func() {
					ui.Icon(iconSettings).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					ui.Text("设置与诊断").Style(s.FontSize(12), s.TextColor(s.Palette.Text))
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
				}, s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.TextColor(s.Palette.Text)).Tooltip(tip)
			})
		})
	})
}
