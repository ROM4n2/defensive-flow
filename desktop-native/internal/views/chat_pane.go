package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var starterPrompts = []string{
	"介绍一下这个项目的定位、目录结构和当前状态",
	"梳理当前仓库最近的改动与未完成任务",
	"帮我评估一个新需求的实现思路",
}

// renderChatPane 保持外层布局、ScrollView、流式气泡与 Composer 稳定，
// 避免后台支流/会话更新或侧栏折叠摧毁输入焦点、中文 IME 组合态与 markdown.Stream。
func (sh *WorkbenchShell) renderChatPane(sessionID string) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Dynamic(func() {
			sv := sh.state.ActiveSession.Get()
			if sv == nil || sv.Session.ID != sessionID {
				return
			}
			sh.renderChatHeader(sv)
		})

		ui.Dynamic(func() {
			sv := sh.state.ActiveSession.Get()
			if sv == nil || sv.Session.ID != sessionID {
				return
			}
			activeLane := normalizeLane(sh.state.ActiveLane.Get())
			sh.renderRiverStreamMap(sv.Tributaries, activeLane)
		})

		ui.Dynamic(func() {
			sv := sh.state.ActiveSession.Get()
			activeLane := normalizeLane(sh.state.ActiveLane.Get())
			if sv == nil || sv.Session.ID != sessionID || activeLane == "main" {
				return
			}
			tribViews := sh.state.TributaryViews.Get()
			tv, hasView := tribViews[activeLane]
			summary := findTributarySummary(sv.Tributaries, activeLane)
			sh.renderTributaryBanner(sessionID, activeLane, tv, summary, hasView)

			snap := sh.state.Snapshot.Get()
			if tribSnap, ok := findTributarySnapshot(snap, sessionID, activeLane); ok {
				sh.renderRecoveryActionBanner(tribSnap)
				sh.renderGuardApprovalBanner(tribSnap, filterGuardApprovals(snap, tribSnap))
			}
		})

		ui.ScrollView().TrackScroll(sh.state.ChatScroll).Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 20), s.Gap(12)).Children(func() {
				ui.Dynamic(func() {
					sv := sh.state.ActiveSession.Get()
					if sv == nil || sv.Session.ID != sessionID {
						return
					}
					activeLane := normalizeLane(sh.state.ActiveLane.Get())
					isMain := activeLane == "main"
					_, builderIDs := splitAgentRoleIDs(sh.state.Agents.Get())
					defaultWorker := sh.state.WorkerProfile.Get()
					if defaultWorker == "" && len(builderIDs) > 0 {
						defaultWorker = builderIDs[0]
					}
					tribViews := sh.state.TributaryViews.Get()
					activeTribView, hasTribView := tribViews[activeLane]
					messages := sv.Messages
					if !isMain {
						messages = activeTribView.Messages
					}
					laneKey := sessionID + ":" + activeLane

					if len(messages) == 0 {
						sh.renderEmptyChatNotice(isMain, sv.Session.RepoName, laneKey)
					} else {
						for _, msg := range messages {
							m := msg
							fb := sv.Session.ProfileID
							if !isMain && hasTribView && activeTribView.Tributary.WorkerProfile != "" {
								fb = activeTribView.Tributary.WorkerProfile
							}
							sh.renderHistoryMessage(sessionID, activeLane, m, fb, builderIDs, defaultWorker)
						}
					}
					if isMain {
						sh.renderLiveTributaryWaterCards(sv.Tributaries)
					}
				})

				ui.DynamicOn(func() string {
					return sessionID + ":" + normalizeLane(sh.state.ActiveLane.Get())
				}, func(laneKey string) {
					sh.renderLiveTurnOverlays(sessionID, laneKey)
				})
			})
		})

		// Composer 仅随泳道变更重建，后台会话/支流/侧栏刷新绝不打断输入或中文 IME 组合态。
		ui.DynamicOn(func() string {
			return normalizeLane(sh.state.ActiveLane.Get())
		}, func(activeLane string) {
			sh.renderComposer(sessionID, activeLane)
		})
	})
}

func (sh *WorkbenchShell) renderChatHeader(sv *app.SessionView) {
	collapsed := sh.state.LeftCollapsed.Get()
	rt := sv.RuntimeStatus
	title := sv.Session.Title
	if title == "" {
		title = "新对话"
	}
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(8, 14),
		s.Justify(s.SpaceBetween),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if collapsed {
				ui.Button("⟩").Label("展开左侧栏").OnClick(func() {
					sh.state.LeftCollapsed.Set(false)
				}).Style(s.Padding(2, 6))
			}
			ui.Text(sv.Session.RepoName+" /").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			if rt.Turns > 0 {
				ui.Badge(fmt.Sprintf("长会话 · 第 %d 轮", rt.Turns)).Style(s.Background(jadeBgSoft), s.TextColor(jadeColor))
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
				ui.Badge(label)
			}
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Button("终端打开仓库").OnClick(func() {
				if sh.actions.OnOpenTerminal != nil {
					sh.actions.OnOpenTerminal(sv.Session.Repo)
				}
			}).Style(s.Padding(4, 10), s.FontSize(12))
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
	title := tribID
	wtPath := ""
	absorbed := false
	curWorker := ""
	if hasView && tv.Tributary.Title != "" {
		title = tv.Tributary.Title
		wtPath = tv.Tributary.WorktreePath
		absorbed = tv.Tributary.Absorbed
		curWorker = tv.Tributary.WorkerProfile
	} else if summary != nil {
		if summary.Title != "" {
			title = summary.Title
		}
		wtPath = summary.WorktreePath
		absorbed = summary.Absorbed
		curWorker = summary.WorkerProfile
	}
	verifyBusyKey := sessionID + ":" + tribID + ":verify"
	absorbBusyKey := sessionID + ":" + tribID + ":absorb"
	busyMap := sh.state.TribBusy.Get()
	verifying := busyMap[verifyBusyKey]
	absorbing := busyMap[absorbBusyKey]

	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 12),
		s.Justify(s.SpaceBetween),
		s.Align(s.Center),
		s.Background(s.Palette.Background),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("返回主河道").OnClick(func() { sh.selectLane("main") }).Style(s.Padding(3, 8), s.FontSize(11))
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			sh.renderTributaryHandoffButton(sessionID, tribID, curWorker)
			if sh.actions.OnOpenAcceptance != nil {
				ui.Button("验收详情").OnClick(func() {
					sh.actions.OnOpenAcceptance(sessionID, tribID, title)
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
			vLabel := "运行测试"
			if verifying {
				vLabel = "测试中…"
			}
			ui.Button(vLabel).Disabled(verifying).OnClick(func() {
				if sh.actions.OnVerifyTrib != nil {
					sh.actions.OnVerifyTrib(tribID)
				}
			}).Style(s.Padding(3, 8), s.FontSize(11))
			if wtPath != "" {
				ui.Button("打开 Worktree").OnClick(func() {
					if sh.actions.OnOpenTerminal != nil {
						sh.actions.OnOpenTerminal(wtPath)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
			lbl := "汇入主线"
			if absorbed {
				lbl = "已汇入"
			} else if absorbing {
				lbl = "汇入中…"
			}
			ui.Button(lbl).Disabled(absorbed || absorbing).OnClick(func() {
				if sh.actions.OnAbsorbTrib != nil {
					sh.actions.OnAbsorbTrib(tribID)
				}
			}).Style(s.Padding(3, 8), s.FontSize(11), s.Background(jadeBgSoft), s.TextColor(jadeColor))
		})
	})
}

func (sh *WorkbenchShell) renderEmptyChatNotice(isMain bool, repoName, laneKey string) {
	ui.Dynamic(func() {
		if _, hasStream := sh.state.Streams.Get()[laneKey]; hasStream {
			return
		}
		if !isMain {
			ui.Text("正在加载支流消息…").Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(24, 12), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("和协调者自然聊聊「"+repoName+"」").Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			ui.Text("主河道保持上下文连续；需要并行实施时随时点「+ 新支流」或输入 /branch 分出隔离 Worktree。").Style(
				s.FontSize(12), s.TextColor(s.Palette.TextMuted),
			)
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.Center)).Children(func() {
				for _, prompt := range starterPrompts {
					p := prompt
					ui.Button(p).OnClick(func() { sh.state.DraftMain.Set(p) }).Style(s.Padding(5, 10), s.FontSize(12))
				}
			})
		})
	})
}

func normalizeLane(lane string) string {
	if lane == "" {
		return "main"
	}
	return lane
}

func findTributarySummary(list []app.TributarySummary, id string) *app.TributarySummary {
	for i := range list {
		if list[i].ID == id {
			tr := list[i]
			return &tr
		}
	}
	return nil
}

func splitAgentRoleIDs(agents []app.AgentAvailability) (coordIDs, builderIDs []string) {
	for _, a := range agents {
		if a.Profile.SupportsRole("planner") {
			coordIDs = append(coordIDs, a.Profile.ID)
		}
		if a.Profile.SupportsRole("builder") {
			builderIDs = append(builderIDs, a.Profile.ID)
		}
	}
	return coordIDs, builderIDs
}

func findTributarySnapshot(snap workflow.SessionSnapshot, sessionID, tribID string) (workflow.TributarySnapshot, bool) {
	if snap.SessionID != sessionID {
		return workflow.TributarySnapshot{}, false
	}
	for _, t := range snap.Tributaries {
		if t.TributaryID == tribID {
			return t, true
		}
	}
	return workflow.TributarySnapshot{}, false
}

func findLastCoordinatorReply(messages []app.SessionMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Sender == "assistant" && m.Kind != "confluence" && m.Content != "" {
			return m.Content
		}
	}
	return ""
}
