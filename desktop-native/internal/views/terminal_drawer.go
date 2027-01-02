package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderTerminalDrawer() {
	term := sh.state.Terminal

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		// 顶部工具栏：左侧标签页 + 新建按钮；右侧引用选区 / 清屏 / 外部打开 / 收起。
		ui.Row().Style(
			stylePanelHeader,
			s.Width(s.Fill),
			s.Padding(5, 10),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(6),
			s.Wrap(true),
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Icon(iconTerminal).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Dynamic(func() {
					tabs := term.Tabs.Get()
					activeID := term.ActiveTabID.Get()
					if activeID == "" && len(tabs) > 0 {
						activeID = tabs[0].ID
					}
					for _, t := range tabs {
						tab := t
						isActive := tab.ID == activeID
						pillBg := Semantic.SubtleBg
						pillBorder := s.Palette.Border
						labelColor := s.Palette.TextMuted
						if isActive {
							pillBg = Semantic.AccentSoft
							pillBorder = Semantic.AccentBorder
							labelColor = Semantic.Accent
						}
						lbl := tab.Label
						if lbl == "" {
							lbl = tab.ID
						}
						ui.Row().Style(
							s.Gap(4), s.Padding(2, 6, 2, 8), s.Radius(6), s.Align(s.Center),
							s.Background(pillBg), s.BorderWidth(1), s.BorderColor(pillBorder),
						).Children(func() {
							ui.ButtonBase().
								Label("切换终端:" + tab.ID).
								OnClick(func() {
									if sh.actions.OnSelectTerminalTab != nil {
										sh.actions.OnSelectTerminalTab(tab.ID)
									} else {
										term.ActiveTabID.Set(tab.ID)
									}
								}).
								Style(s.Gap(4), s.Align(s.Center), s.Cursor(s.CursorPointer)).
								Children(func() {
									ui.Text(lbl).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(labelColor), s.MaxLines(1))
									if tab.Interactive != nil && tab.Interactive.Phase == "awaiting_human" {
										ui.Text("待接管").Style(s.FontSize(10), s.TextColor(Semantic.WarningText))
									} else if tab.Exited {
										ui.Text(fmt.Sprintf("已退出(%d)", tab.ExitCode)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
									}
								})
							ui.ButtonBase().
								Label("关闭终端:" + tab.ID).
								Tooltip("关闭此终端标签").
								OnClick(func() {
									if sh.actions.OnCloseTerminalTab != nil {
										sh.actions.OnCloseTerminalTab(tab.ID)
									}
								}).
								Style(s.Padding(2), s.Radius(4), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Cursor(s.CursorPointer)).
								Children(func() {
									ui.Icon(iconClose).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted))
								})
						})
					}
				})

				ui.ButtonBase().
					Label("新建内置终端").
					Tooltip("在当前仓库或 Worktree 新建内置终端").
					OnClick(func() {
						dir, label := sh.preferredTerminalTarget()
						if sh.actions.OnOpenEmbeddedTerminal != nil {
							sh.actions.OnOpenEmbeddedTerminal(dir, label)
						}
					}).
					Style(
						styleRowHover, s.Padding(3, 8), s.Gap(4), s.Align(s.Center), s.Radius(6),
						s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
					).
					Children(func() {
						ui.Icon(iconPlus).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
						ui.Text("新建").Style(s.FontSize(11), s.TextColor(s.Palette.Text))
					})

				if sh.actions.OnStartInteractiveCommand != nil {
					ui.ButtonBase().
						Label("受控运行").
						Tooltip("以可人工接管模式启动交互命令（FLOW-C2 / #16）").
						OnClick(func() {
							sh.state.Terminal.TermRunOpen.Set(!sh.state.Terminal.TermRunOpen.Peek())
						}).
						Style(
							styleRowHover, s.Padding(3, 8), s.Gap(4), s.Align(s.Center), s.Radius(6),
							s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
						).
						Children(func() {
							ui.Text("受控运行").Style(s.FontSize(11), s.TextColor(Semantic.Accent))
						})
				}
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Dynamic(func() {
					active, ok := term.ActiveTabRead()
					btnStyle := s.Of(s.Padding(3, 8), s.FontSize(11), s.Radius(6), s.Background(Semantic.CardBg), s.TextColor(s.Palette.Text), s.BorderWidth(1), s.BorderColor(s.Palette.Border))

					ui.Button("引用选区").
						Label("引用终端选区到对话").
						Disabled(!ok || !active.HasSelection).
						OnClick(func() {
							if ok && sh.actions.OnQuoteTerminalSelection != nil {
								sh.actions.OnQuoteTerminalSelection(active.ID)
							}
						}).
						Style(btnStyle)
					ui.Button("清屏").
						Label("清空终端屏幕").
						Disabled(!ok).
						OnClick(func() {
							if ok && sh.actions.OnClearTerminal != nil {
								sh.actions.OnClearTerminal(active.ID)
							}
						}).
						Style(btnStyle)
					ui.Button("外部打开").
						Label("在外部终端打开当前目录").
						Disabled(!ok || active.Dir == "").
						OnClick(func() {
							if ok && active.Dir != "" && sh.actions.OnOpenTerminal != nil {
								sh.actions.OnOpenTerminal(active.Dir)
							}
						}).
						Style(btnStyle)
					dock := workflow.NormalizeTerminalDock(term.DockMode.Get())
					dockLabel, nextDock := "停靠右侧", workflow.TerminalDockRight
					if dock == workflow.TerminalDockRight {
						dockLabel, nextDock = "停靠底部", workflow.TerminalDockBottom
					}
					ui.Button(dockLabel).
						Label("切换终端停靠位置").
						Tooltip("在底部抽屉与右侧检查器之间切换（不销毁会话）").
						OnClick(func() { sh.switchTerminalDock(nextDock) }).
						Style(btnStyle)
				})
				iconButton(iconClose, "收起内置终端", func() {
					term.Collapsed.Set(true)
					if workflow.NormalizeTerminalDock(term.DockMode.Peek()) == workflow.TerminalDockRight && sh.state.Inspector.TabID() == InspectorTabTerminal {
						sh.state.Inspector.SetTabID(sh.state.Inspector.TabsState().FallbackTab())
					}
				}, s.TextColor(s.Palette.TextMuted))
			})
		})

		sh.renderInteractiveLaunchBar()
		// 主体区：错误信息 + 按激活标签挂载的 TerminalPane。
		ui.Dynamic(func() {
			if errMsg := term.Error.Get(); errMsg != "" {
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(6, 12),
					s.Background(Semantic.DangerSoft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(Semantic.DangerBorder),
				).Children(func() {
					ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
				})
			}
			if active, ok := term.ActiveTabRead(); ok && active.Interactive != nil {
				sh.renderInteractiveTerminalBar(*active.Interactive)
			}
		})

		ui.DynamicOn(func() string {
			tabs := term.Tabs.Get()
			if len(tabs) == 0 {
				return ""
			}
			activeID := term.ActiveTabID.Get()
			for _, t := range tabs {
				if t.ID == activeID {
					return t.ID
				}
			}
			return tabs[0].ID
		}, func(activeID string) {
			if activeID == "" {
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Padding(16)).Children(func() {
					ui.Text("按 Ctrl+` 或点击「新建」在当前仓库打开内置终端").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			var pane TerminalPane
			for _, t := range term.Tabs.Peek() {
				if t.ID == activeID {
					pane = t.Pane
					break
				}
			}
			if pane == nil {
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Padding(16)).Children(func() {
					ui.Text("终端实例不可用").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				pane.Render()
			})
		})
	})
}

func (sh *WorkbenchShell) preferredTerminalTarget() (dir, label string) {
	if sv := sh.state.ActiveSession.Peek(); sv != nil {
		lane := normalizeLane(sh.state.ActiveLane.Peek())
		if lane != "main" {
			if tv, ok := sh.state.TributaryViews.Peek()[lane]; ok && tv.Tributary.WorktreePath != "" {
				return tv.Tributary.WorktreePath, tv.Tributary.Title
			}
			if sum := findTributarySummary(sv.Tributaries, lane); sum != nil && sum.WorktreePath != "" {
				return sum.WorktreePath, sum.Title
			}
		}
		if sv.Session.Repo != "" {
			return sv.Session.Repo, sv.Session.RepoName
		}
	}
	return sh.state.SelectedRepo.Peek(), ""
}

func (sh *WorkbenchShell) switchTerminalDock(dock string) {
	next := workflow.NormalizeTerminalDock(dock)
	if sh.actions.OnSetTerminalDock != nil {
		sh.actions.OnSetTerminalDock(next)
		return
	}
	term := sh.state.Terminal
	insp := sh.state.Inspector
	ts := insp.TabsState()
	wasOpen := !term.Collapsed.Peek()
	term.DockMode.Set(next)
	if next == workflow.TerminalDockRight {
		if wasOpen || len(term.Tabs.Peek()) > 0 {
			ts.SetTerminalVisible(insp, true)
		}
		if wasOpen {
			insp.SetTabID(InspectorTabTerminal)
			insp.Collapsed.Set(false)
		}
		return
	}
	ts.SetTerminalVisible(insp, false)
	if insp.TabID() == InspectorTabTerminal {
		insp.SetTabID(ts.FallbackTab())
	}
}

func (sh *WorkbenchShell) terminalDrawerToggleButton() {
	term := sh.state.Terminal
	ui.Dynamic(func() {
		dock := workflow.NormalizeTerminalDock(term.DockMode.Get())
		open := !term.Collapsed.Get()
		tip := "切换底部内置终端抽屉（Ctrl+`）"
		if dock == workflow.TerminalDockRight {
			open = open && !sh.state.Inspector.Collapsed.Get() && sh.state.Inspector.TabsState().ResolveActiveTabID(sh.state.Inspector) == InspectorTabTerminal
			tip = "切换右侧内置终端（Ctrl+`）"
		}
		attrs := []s.Attr{s.Padding(4, 9), s.Gap(5), s.Align(s.Center), s.Radius(6), s.Cursor(s.CursorPointer)}
		fg := s.Palette.Text
		if open {
			fg = Semantic.Accent
			attrs = append(attrs, s.Background(Semantic.AccentSoft), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder))
		} else {
			attrs = append(attrs, styleRowHover, s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		}
		ui.ButtonBase().
			Label("内置终端").
			Tooltip(tip).
			OnClick(func() {
				if sh.actions.OnToggleTerminalDrawer != nil {
					sh.actions.OnToggleTerminalDrawer()
					return
				}
				if dock == workflow.TerminalDockRight {
					if !open {
						term.Collapsed.Set(false)
						sh.state.Inspector.TabsState().SetTerminalVisible(sh.state.Inspector, true)
						sh.state.Inspector.SetTabID(InspectorTabTerminal)
						sh.state.Inspector.Collapsed.Set(false)
						return
					}
					term.Collapsed.Set(true)
					ts := sh.state.Inspector.TabsState()
					ts.SetTerminalVisible(sh.state.Inspector, false)
					if sh.state.Inspector.TabID() == InspectorTabTerminal {
						sh.state.Inspector.SetTabID(ts.FallbackTab())
					}
					return
				}
				term.Collapsed.Set(!term.Collapsed.Peek())
			}).
			Style(attrs...).
			Children(func() {
				ui.Icon(iconTerminal).Style(s.Width(13), s.Height(13), s.TextColor(fg))
				ui.Text("内置终端").Style(s.FontSize(12), s.TextColor(fg))
			})
	})
}
