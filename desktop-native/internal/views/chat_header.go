package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var starterPrompts = []string{
	"介绍一下这个项目的定位、目录结构和当前状态",
	"梳理当前仓库最近的改动与未完成任务",
	"帮我评估一个新需求的实现思路",
}

func (sh *WorkbenchShell) renderChatHeader(sv *app.SessionView) {
	collapsed := sh.state.LeftCollapsed.Get()
	rt := sv.RuntimeStatus
	title := sv.Session.Title
	if title == "" {
		title = "新对话"
	}
	ui.Row().Style(
		stylePanelHeader, s.Width(s.Fill), s.Padding(8, 16), s.Justify(s.SpaceBetween), s.Align(s.Center),
	).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if collapsed {
				iconButton(iconSidebarExpand, "展开左侧栏", func() {
					sh.state.LeftCollapsed.Set(false)
				})
			}
			ui.Dynamic(func() {
				canBack := sh.state.Nav != nil && sh.state.Nav.CanNavBack.Get()
				canFwd := sh.state.Nav != nil && sh.state.Nav.CanNavForward.Get()
				ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
					iconButton(iconArrowLeft, "后退导航", func() {
						if sh.actions.OnNavBack != nil {
							sh.actions.OnNavBack()
						}
					}, s.Padding(3), s.TextColor(s.Palette.TextMuted)).Disabled(!canBack).Tooltip("后退 (Alt+←)")
					iconButton(iconArrowRight, "前进导航", func() {
						if sh.actions.OnNavForward != nil {
							sh.actions.OnNavForward()
						}
					}, s.Padding(3), s.TextColor(s.Palette.TextMuted)).Disabled(!canFwd).Tooltip("前进 (Alt+→)")
				})
			})
			ui.Text(sv.Session.RepoName+" /").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			if rt.Turns > 0 {
				ui.Badge(fmt.Sprintf("长会话 · 第 %d 轮", rt.Turns)).Style(
					s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder),
				)
			}
			if rt.Containment != nil && rt.Containment.Mode != "" {
				label := rt.Containment.Mode
				switch label {
				case "tool-policy", "acp-policy", "read-only":
					label = "只读护栏"
				case "plan":
					label = "只读 · plan"
				}
				if rt.Containment.MCPAttached {
					label += " · MCP"
				}
				ui.Badge(label).Style(
					s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				)
			}
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			sh.renderChatOutlinePopover(sv.Messages)
			sh.renderDFSStatusBadge()
			if sh.actions.OnExportSessionMarkdown != nil {
				lane := normalizeLane(sh.state.ActiveLane.Peek())
				exportBtn := ui.PopoverMenuButton("导出 MD", func(m *ui.Menu) {
					m.Item("保存 Markdown（精简）…").OnClick(func() {
						sh.actions.OnExportSessionMarkdown(sv.Session.ID, lane, app.SessionExportClean, true)
					})
					m.Item("保存完整 Markdown（含思考与工具）…").OnClick(func() {
						sh.actions.OnExportSessionMarkdown(sv.Session.ID, lane, app.SessionExportFull, true)
					})
					m.Separator()
					m.Item("复制脱敏 Markdown").OnClick(func() {
						sh.actions.OnExportSessionMarkdown(sv.Session.ID, lane, app.SessionExportClean, false)
					})
				}, ui.PopoverMenuButtonOptions{
					Placement: ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4},
				})
				exportBtn.Label("导出对话 Markdown").Tooltip("导出或复制当前对话为脱敏 Markdown").Style(
					s.Padding(5, 9), s.FontSize(12), s.Radius(6),
					s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				)
				if sh.state.Nav != nil {
					exportBtn.Disabled(sh.state.Nav.ExportBusy)
				}
			}
			sh.terminalDrawerToggleButton()
			ui.ButtonBase().
				Label("终端打开仓库").
				Tooltip("在终端打开仓库目录").
				OnClick(func() {
					if sh.actions.OnOpenTerminal != nil {
						sh.actions.OnOpenTerminal(sv.Session.Repo)
					}
				}).
				Style(
					styleRowHover, s.Padding(5, 10), s.Gap(6), s.Align(s.Center),
					s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
				).
				Children(func() {
					ui.Icon(iconTerminal).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
					ui.Text("终端打开仓库").Style(s.FontSize(12), s.TextColor(s.Palette.Text))
				})
			sh.inspectorToggleButton()
		})
	})
}

func (sh *WorkbenchShell) renderTributaryBanner(
	sessionID string,
	tribID string,
	tv app.TributaryView,
	summary *app.TributarySummary,
	hasView bool,
) {
	title, wtPath, absorbed, curWorker := tribID, "", false, ""
	if hasView && tv.Tributary.Title != "" {
		title, wtPath, absorbed, curWorker = tv.Tributary.Title, tv.Tributary.WorktreePath, tv.Tributary.Absorbed, tv.Tributary.WorkerProfile
	} else if summary != nil {
		if summary.Title != "" {
			title = summary.Title
		}
		wtPath, absorbed, curWorker = summary.WorktreePath, summary.Absorbed, summary.WorkerProfile
	}
	busyMap := sh.state.TribBusy.Get()
	verifying := busyMap[sessionID+":"+tribID+":verify"]
	absorbing := busyMap[sessionID+":"+tribID+":absorb"]

	ui.Row().Style(
		s.Width(s.Fill), s.Padding(7, 16), s.Justify(s.SpaceBetween), s.Align(s.Center),
		s.Background(Semantic.SubtleBg), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("返回主河道").
				OnClick(func() { sh.selectLane("main") }).
				Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
			ui.Icon(iconGitBranch).Style(s.Width(13), s.Height(13), s.TextColor(Semantic.Accent))
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			sh.renderTributaryHandoffButton(sessionID, tribID, curWorker)
			if sh.actions.OnOpenAcceptance != nil {
				ui.Button("验收详情").
					OnClick(func() { sh.actions.OnOpenAcceptance(sessionID, tribID, title) }).
					Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
			}
			vLabel := "运行测试"
			if verifying {
				vLabel = "测试中…"
			}
			ui.Button(vLabel).Disabled(verifying).OnClick(func() {
				if sh.actions.OnVerifyTrib != nil {
					sh.actions.OnVerifyTrib(tribID)
				}
			}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
			if wtPath != "" {
				ui.Button("打开 Worktree").OnClick(func() {
					if sh.actions.OnOpenTerminal != nil {
						sh.actions.OnOpenTerminal(wtPath)
					}
				}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
			}
			lbl := "汇入主线"
			if absorbed {
				lbl = "已汇入"
			} else if absorbing {
				lbl = "汇入中…"
			}
			absorbStyle := s.Of(styleSoftAccentBtn, s.Padding(4, 10), s.FontSize(11))
			if absorbed || absorbing {
				absorbStyle = s.Of(s.Padding(4, 10), s.FontSize(11), s.Radius(6), s.Background(Semantic.CardBg), s.TextColor(s.Palette.TextMuted))
			}
			ui.Button(lbl).Disabled(absorbed || absorbing).OnClick(func() {
				if sh.actions.OnAbsorbTrib != nil {
					sh.actions.OnAbsorbTrib(tribID)
				}
			}).Style(absorbStyle)
		})
	})
}

func (sh *WorkbenchShell) renderEmptyChatNotice(isMain bool, repoName, laneKey string) {
	ui.Dynamic(func() {
		if _, hasStream := sh.state.Streams.Get()[laneKey]; hasStream {
			return
		}
		if !isMain {
			ui.Column().Style(s.Width(s.Fill), s.Padding(28, 16), s.Align(s.Center)).Children(func() {
				ui.Text("正在加载支流消息…").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			})
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(24, 12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(styleCard, s.MaxWidth(640), s.Width(s.Fill), s.Padding(24, 24), s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Padding(8), s.Radius(10), s.Background(Semantic.AccentSoft), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder)).Children(func() {
					ui.Icon(iconAgents).Style(s.Width(18), s.Height(18), s.TextColor(Semantic.Accent))
				})
				ui.Text("和协调者自然聊聊「"+repoName+"」").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				ui.Text("主河道保持上下文连续；需要并行实施时随时点「+ 新支流」或输入 /branch 分出隔离 Worktree。").Style(
					s.FontSize(12), s.TextColor(s.Palette.TextMuted),
				)
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.Center)).Children(func() {
					for _, prompt := range starterPrompts {
						p := prompt
						ui.Button(p).OnClick(func() { sh.state.DraftMain.Set(p) }).Style(
							s.Padding(6, 12), s.FontSize(12), s.Radius(8),
							s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.Text),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.SurfaceHover)),
						)
					}
				})
			})
		})
	})
}
