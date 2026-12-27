package views

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderRightInspector() {
	insp := sh.state.Inspector

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 0, 1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		// 顶部标签与工具栏：统一使用 ui.Segmented 规避 MyGo #4487。
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(6, 10),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(8),
			stylePanelHeader,
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Segmented(insp.ActiveTab, "Git Graph", "改动 Diff", "项目文件").Label("检查器标签")
				ui.Dynamic(func() {
					if wt := insp.WTDiff.Get(); wt != nil && len(wt.Files) > 0 {
						ui.Badge(fmt.Sprintf("%d", len(wt.Files))).Style(
							s.Background(Semantic.WarningSoft),
							s.TextColor(Semantic.WarningText),
							s.BorderWidth(1),
							s.BorderColor(Semantic.WarningBorder),
						)
					}
				})
			})
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Dynamic(func() {
					refreshing := insp.GraphLoading.Get() || insp.DiffLoading.Get() || insp.WTLoading.Get()
					stamp := insp.LastRefreshedAt.Get()
					if refreshing {
						ui.Text("刷新中…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					} else if stamp != "" {
						ui.Text("同步 "+stamp).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					}
					iconButton(iconRefresh, "刷新当前面板", func() {
						if sh.actions.OnRefreshInspector != nil {
							sh.actions.OnRefreshInspector()
						}
					}, s.TextColor(s.Palette.TextMuted)).Disabled(refreshing)
				})
				ui.Dynamic(func() {
					maxed := insp.Maximized.Get()
					lbl := "放大右侧面板"
					svg := iconMaximize
					if maxed {
						lbl = "恢复分屏"
						svg = iconRestore
					}
					iconButton(svg, lbl, func() {
						insp.Maximized.Set(!insp.Maximized.Peek())
					}, s.TextColor(s.Palette.TextMuted))
				})
				iconButton(iconClose, "收起右侧面板", func() {
					insp.Maximized.Set(false)
					insp.Collapsed.Set(true)
				}, s.TextColor(s.Palette.TextMuted))
			})
		})

		// 主体区按 ActiveTab 重建，内部保持各标签独立状态与滚动位置。
		ui.DynamicOn(insp.ActiveTab.Get, func(tab int) {
			switch tab {
			case 1:
				sh.renderDiffTab()
			case 2:
				sh.renderFilesTab()
			default:
				sh.renderGitGraphTab()
			}
		})
	})

	tabWatchInit := false
	ui.Watch(insp.ActiveTab.Get, func(idx, prev int) {
		if !tabWatchInit {
			tabWatchInit = true
			return
		}
		if idx == prev || sh.actions.OnChangeInspectorTab == nil {
			return
		}
		sh.actions.OnChangeInspectorTab(insp.TabID())
	})
}

func (sh *WorkbenchShell) inspectorToggleButton() {
	insp := sh.state.Inspector
	ui.Dynamic(func() {
		open := !insp.Collapsed.Get()
		label := "检查器"
		attrs := []s.Attr{s.Padding(4, 10), s.FontSize(12), s.Radius(6)}
		if open {
			label = "收起检查器"
			attrs = append(attrs,
				s.Background(Semantic.AccentSoft),
				s.TextColor(Semantic.Accent),
				s.BorderWidth(1),
				s.BorderColor(Semantic.AccentBorder),
			)
		} else {
			attrs = append(attrs,
				s.Background(Semantic.SubtleBg),
				s.TextColor(s.Palette.Text),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				styleRowHover,
			)
		}
		ui.Button(label).
			Label("切换右侧检查器").
			OnClick(func() {
				next := !insp.Collapsed.Peek()
				if next {
					insp.Maximized.Set(false)
				}
				insp.Collapsed.Set(next)
			}).
			Style(attrs...)
	})
}
