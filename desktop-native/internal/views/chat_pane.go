package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
			ui.Column().Style(s.Width(s.Fill), s.Padding(18, 24), s.Gap(14)).Children(func() {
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

		// 交互式 ACP 权限审批卡片紧邻 Composer 上方。
		sh.renderPermissionCard(sessionID)

		// Composer 仅随泳道变更重建，后台会话/支流/侧栏刷新绝不打断输入或中文 IME 组合态。
		ui.DynamicOn(func() string {
			return normalizeLane(sh.state.ActiveLane.Get())
		}, func(activeLane string) {
			sh.renderComposer(sessionID, activeLane)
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
