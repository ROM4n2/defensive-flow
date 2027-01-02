package views

import (
	"fmt"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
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
			// 仅在存在并行支流或处于支流视图时显示河道条，避免 0 支流主河道出现双顶栏压顶。
			if len(sv.Tributaries) == 0 && activeLane == "main" {
				return
			}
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

		ui.Dynamic(func() {
			sv := sh.state.ActiveSession.Get()
			if sv == nil || sv.Session.ID != sessionID {
				return
			}
			activeLane := normalizeLane(sh.state.ActiveLane.Get())
			messages := sv.Messages
			if activeLane != "main" {
				messages = sh.state.TributaryViews.Get()[activeLane].Messages
			}
			sh.renderChatSearchBar(messages)
		})

		ui.ScrollView().TrackScroll(sh.state.ChatScroll).Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(20, 24), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(820), s.Gap(20)).Children(func() {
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
						onlyMatches := sh.state.ChatFlow != nil && sh.state.ChatFlow.ChatSearchOpen.Get() && sh.state.ChatFlow.ChatSearchOnlyMatches.Get()
						var matchSet map[int]bool
						if onlyMatches {
							matchSet = make(map[int]bool)
							for _, idx := range controller.ChatSearchMatches(messages, sh.state.ChatFlow.ChatSearchQuery.Get()) {
								matchSet[idx] = true
							}
						}
						lastUserPrompt := ""
						lastDayKey := ""
						shownCount := 0
						nowLocal := time.Now()
						for idx, msg := range messages {
							m := msg
							retryPrompt := ""
							if m.Sender == "user" {
								if m.Content != "" {
									lastUserPrompt = m.Content
								}
							} else {
								retryPrompt = lastUserPrompt
							}
							if onlyMatches && !matchSet[idx] {
								continue
							}
							if dayKey := controller.ChatDayKey(m.CreatedAt); dayKey != "" && dayKey != lastDayKey {
								lastDayKey = dayKey
								dayLabel := controller.FormatChatDayLabel(m.CreatedAt, nowLocal)
								ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(4, 0)).Children(func() {
									ui.Badge(dayLabel).Style(
										s.Background(Semantic.SubtleBg),
										s.TextColor(s.Palette.TextMuted),
										s.BorderWidth(1),
										s.BorderColor(s.Palette.Border),
									)
								})
							}
							shownCount++
							fb := sv.Session.ProfileID
							if !isMain && hasTribView && activeTribView.Tributary.WorkerProfile != "" {
								fb = activeTribView.Tributary.WorkerProfile
							}
							sh.renderHistoryMessage(sessionID, activeLane, m, fb, builderIDs, defaultWorker, retryPrompt)
						}
						if onlyMatches && shownCount == 0 {
							ui.Text("当前筛选词无匹配消息").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(12, 4))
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
		})

		// 上滑离底时浮出「回到底部」快捷按钮；贴底时自动跟随新消息。
		ui.Dynamic(func() {
			if sh.state.ChatFlow.ChatAutoFollow.Get() || sh.state.ChatScroll.MaxY() <= 48 {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(4, 16, 0, 16)).Children(func() {
				ui.ButtonBase().
					Label("回到底部").
					OnClick(func() { sh.state.ScrollChatToBottom() }).
					Style(
						styleRowHover, s.Padding(4, 12), s.Gap(5), s.Align(s.Center), s.Radius(14),
						s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder),
						s.Cursor(s.CursorPointer),
					).
					Children(func() {
						ui.Icon(iconArrowDown).Style(s.Width(12), s.Height(12), s.TextColor(Semantic.Accent))
						ui.Text("回到底部").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(Semantic.Accent))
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

	// 仅在会话/泳道初次渲染、新消息到达或流式增量到来且处于贴底态时自动滚动；
	// 展开历史消息的过程栏/工具详情不会误把视口拉到底部。
	pendingScrollBottom := true
	contentSigInit := false
	contentSig := func() string {
		activeLane := normalizeLane(sh.state.ActiveLane.Get())
		laneKey := sessionID + ":" + activeLane
		msgCount := 0
		if sv := sh.state.ActiveSession.Get(); sv != nil && sv.Session.ID == sessionID {
			if activeLane == "main" {
				msgCount = len(sv.Messages)
			} else if tv, ok := sh.state.TributaryViews.Get()[activeLane]; ok {
				msgCount = len(tv.Messages)
			}
		}
		opt := ""
		if activeLane == "main" {
			opt = sh.state.OptimisticMain.Get()[sessionID]
		} else {
			opt = sh.state.OptimisticTrib.Get()[laneKey]
		}
		st := sh.state.Streams.Get()[laneKey]
		return fmt.Sprintf("%s|%d|%d|%s|%d|%d|%d", laneKey, msgCount, len(opt), st.MessageID, len(st.Text), len(st.Thinking), len(st.Tools))
	}
	ui.Watch(contentSig, func(_, _ string) {
		if !contentSigInit {
			contentSigInit = true
			return
		}
		if sh.state.ChatFlow.ChatAutoFollow.Peek() {
			pendingScrollBottom = true
			if maxY := sh.state.ChatScroll.MaxY(); maxY > 0 {
				sh.state.ChatScroll.ScrollTo(0, maxY)
				pendingScrollBottom = false
			}
		}
	})

	ui.Watch(sh.state.ChatScroll.MaxY, func(nextMax, _ float32) {
		if nextMax > 0 && pendingScrollBottom && sh.state.ChatFlow.ChatAutoFollow.Peek() {
			sh.state.ChatScroll.ScrollTo(0, nextMax)
			pendingScrollBottom = false
		}
	})

	yWatchInit := false
	ui.Watch(sh.state.ChatScroll.Y, func(nextY, _ float32) {
		if !yWatchInit {
			yWatchInit = true
			return
		}
		maxY := sh.state.ChatScroll.MaxY()
		if maxY <= 48 {
			return
		}
		gap := maxY - nextY
		if gap > 48 && sh.state.ChatFlow.ChatAutoFollow.Peek() {
			sh.state.ChatFlow.ChatAutoFollow.Set(false)
		} else if gap <= 24 && !sh.state.ChatFlow.ChatAutoFollow.Peek() {
			sh.state.ChatFlow.ChatAutoFollow.Set(true)
		}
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
