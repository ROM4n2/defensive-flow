package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderRightInspector() {
	insp := sh.state.Inspector
	ts := insp.TabsState()

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 0, 1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		// 顶部标签与工具栏：使用 ui.SegmentedBase 紧凑样式并允许折行，防止 320px 窄栏重叠。
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(6, 10),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(6),
			s.Wrap(true),
			stylePanelHeader,
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.DynamicOn(func() string {
					activeID := ts.ResolveActiveTabID(insp)
					pVis := ts.PreviewVisible.Get() || activeID == InspectorTabPreview
					tVis := ts.TerminalVisible.Get() || activeID == InspectorTabTerminal
					return fmt.Sprintf("%v|%v", pVis, tVis)
				}, func(_ string) {
					visible := VisibleTabsFor(
						ts.ResolveActiveTabIDPeek(insp),
						ts.PreviewVisible.Peek(),
						ts.TerminalVisible.Peek(),
					)
					seg := ui.SegmentedBase(ts.SegIndex)
					seg.Group.Label("检查器标签").Style(
						s.Direction(s.Horizontal),
						s.Gap(2),
						s.Padding(2),
						s.Radius(7),
						s.Background(Semantic.SubtleBg),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Wrap(true),
					).Children(func() {
						for _, tab := range visible {
							t := tab
							seg.Segment().
								Label(t.Label).
								Style(
									s.Padding(3, 7),
									s.Radius(5),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
									s.Checked(s.Background(Semantic.CardBg)),
								).
								Children(func() {
									ui.Text(t.Label).Style(
										s.FontSize(11),
										s.FontWeight(s.Medium),
										s.TextColor(func() s.Color {
											if ts.ResolveActiveTabID(insp) == t.ID {
												return s.Palette.Text
											}
											return s.Palette.TextMuted
										}),
										s.MaxLines(1),
									)
								})
						}
					})
				})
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
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Dynamic(func() {
					refreshing := insp.GraphLoading.Get() || insp.DiffLoading.Get() || insp.WTLoading.Get()
					stamp := insp.LastRefreshedAt.Get()
					tip := "刷新当前面板"
					if refreshing {
						tip = "刷新中…"
					} else if stamp != "" {
						tip = "刷新当前面板（同步 " + stamp + "）"
					}
					iconButton(iconRefresh, "刷新当前面板", func() {
						if sh.actions.OnRefreshInspector != nil {
							sh.actions.OnRefreshInspector()
						}
					}, s.TextColor(s.Palette.TextMuted)).Tooltip(tip).Disabled(refreshing)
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

		// 主体区按稳定字符串 Tab ID 切换，各标签保持独立状态与滚动位置。
		ui.DynamicOn(func() string {
			return ts.ResolveActiveTabID(insp)
		}, func(tabID string) {
			switch tabID {
			case InspectorTabDiff:
				sh.renderDiffTab()
			case InspectorTabFiles:
				sh.renderFilesTab()
			case InspectorTabSideChat:
				ui.DynamicOn(func() string {
					if sv := sh.state.ActiveSession.Get(); sv != nil {
						return sv.Session.ID
					}
					return ""
				}, func(sid string) {
					RenderSideChatTab(sid, sh.state.SideChat, sh.actions.SideChatActions)
				})
			case InspectorTabPreview:
				RenderArtifactPreviewTab(sh.state.Artifacts, sh.actions.OnCopyText, func(q controller.EvidenceQuote) {
					sid := ""
					if sv := sh.state.ActiveSession.Peek(); sv != nil {
						sid = sv.Session.ID
					}
					if sid == "" {
						sh.state.StatusNotice.Set("请先选择或创建会话")
						return
					}
					if sh.state.SideChat != nil {
						sh.state.SideChat.AddQuote(sid, q)
					}
					insp.SetTabID(InspectorTabSideChat)
				})
			case InspectorTabTerminal:
				sh.renderTerminalDrawer()
			default:
				sh.renderGitGraphTab()
			}
		})
	})

	// 兼容外部直接写 ActiveTab(0/1/2) 的调用方与现有单测。
	ui.Watch(insp.ActiveTab.Get, func(idx, _ int) {
		if idx >= 0 && idx <= 2 && idx != ts.LastSyncedLegacy() {
			ts.SyncFromLegacyTab(insp, idx)
		}
	})

	segWatchInit := false
	ui.Watch(ts.SegIndex.Get, func(idx, prev int) {
		if !segWatchInit {
			segWatchInit = true
			return
		}
		if idx == prev {
			return
		}
		visible := ts.VisibleTabsPeek()
		if idx < 0 || idx >= len(visible) {
			return
		}
		nextID := visible[idx].ID
		if nextID == ts.ActiveTabID.Peek() {
			return
		}
		ts.SetActiveTab(insp, nextID)
		if sh.actions.OnChangeInspectorTab != nil {
			sh.actions.OnChangeInspectorTab(nextID)
		}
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
