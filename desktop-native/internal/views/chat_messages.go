package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (sh *WorkbenchShell) renderHistoryMessage(sessionID, laneID string, m app.SessionMessage, fallbackProfile string, builderIDs []string, defaultWorker, retryPrompt string) {
	isUser := m.Sender == "user"
	if isUser {
		ui.Column().Group().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(4)).Children(func() {
			ui.Box().Style(
				s.MaxWidth(640),
				s.Padding(10, 14),
				s.Radius(14),
				s.Background(Semantic.UserBubbleBg),
			).Children(func() {
				ui.Column().Style(s.Gap(6)).Children(func() {
					renderMessageAttachmentChips(m.Attachments)
					ui.Text(m.Content).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
				})
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				sh.renderMessageActionBar(sessionID, laneID, m, true, retryPrompt, sh.actions.OnAskSideChat)
				if !m.CreatedAt.IsZero() {
					localAt := m.CreatedAt.Local()
					ui.Text(localAt.Format("15:04")).
						Tooltip(localAt.Format("2006-01-02 15:04:05")).
						Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				}
			})
		})
		return
	}

	who := fallbackProfile
	if m.ProfileID != "" {
		who = m.ProfileID
	}
	// 助手消息去盒子化：直接以开放排版呈现在画布上，结构化卡片仍保持清晰边界。
	ui.Column().Group().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(who).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			if m.Status == "cancelled" {
				ui.Badge("已取消").Style(
					s.Background(Semantic.SubtleBg),
					s.TextColor(s.Palette.TextMuted),
				)
			} else if m.Status == "error" {
				ui.Badge("出错").Style(
					s.Background(Semantic.DangerSoft),
					s.TextColor(Semantic.Danger),
					s.BorderWidth(1),
					s.BorderColor(Semantic.DangerBorder),
				)
			}
			if !m.CreatedAt.IsZero() {
				localAt := m.CreatedAt.Local()
				ui.Text(localAt.Format("15:04")).
					Tooltip(localAt.Format("2006-01-02 15:04:05")).
					Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			}
			sh.renderMessageActionBar(sessionID, laneID, m, false, retryPrompt, sh.actions.OnAskSideChat)
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			sh.renderExecutionProcessBar(
				m.ID,
				func() string { return m.Thinking },
				m.ThinkingMs,
				func() []app.SessionToolEvent { return m.Tools },
				false,
				func() bool { return m.Content != "" },
			)
			if m.Content != "" {
				markdown.View(m.Content, &sh.state.ChatMDOptions)
			} else if m.Error != "" {
				ui.Text(m.Error).Style(s.FontSize(12), s.TextColor(Semantic.Danger))
			}
			if m.Compaction != nil {
				sh.renderCompactionCard(m.ID, *m.Compaction)
			}
			if len(m.BranchProposals) > 0 {
				sh.renderBranchProposalCards(m.ID, m.BranchProposals, builderIDs, defaultWorker)
			}
			if m.Confluence != nil {
				sh.renderConfluenceCard(sessionID, *m.Confluence)
			}
			if m.WorkerResult != nil {
				tribID := ""
				if laneID != "main" {
					tribID = laneID
				}
				sh.renderWorkerResultCard(tribID, *m.WorkerResult)
			}
			if m.VerifyResult != nil {
				curSHA := currentCandidateSHAForLane(sh.state, sessionID, laneID)
				sh.renderVerifyResultCard(m.ID, *m.VerifyResult, curSHA)
			}
		})
	})
}

func (sh *WorkbenchShell) renderLiveTurnOverlays(sessionID, laneKey string) {
	isMain := strings.HasSuffix(laneKey, ":main")
	ui.Dynamic(func() {
		opt := ""
		if isMain {
			opt = sh.state.OptimisticMain.Get()[sessionID]
		} else {
			opt = sh.state.OptimisticTrib.Get()[laneKey]
		}
		if opt != "" {
			ui.Column().Style(s.Width(s.Fill), s.Align(s.End)).Children(func() {
				ui.Box().Style(
					s.MaxWidth(640),
					s.Padding(10, 14),
					s.Radius(14),
					s.Background(Semantic.UserBubbleBg),
				).Children(func() {
					ui.Text(opt).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
				})
			})
		}
	})

	// 仅在活跃消息 ID 变更时重建流式气泡，避免每次增量都摧毁 markdown.Stream。
	ui.DynamicOn(func() string {
		st, ok := sh.state.Streams.Get()[laneKey]
		if !ok || st.Done {
			return ""
		}
		if st.MessageID == "" {
			return "pending"
		}
		return st.MessageID
	}, func(msgID string) {
		if msgID == "" {
			return
		}
		getStream := func() controller.LaneStreamState { return sh.state.Streams.Get()[laneKey] }
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if p := getStream().ProfileID; p != "" {
						return p
					}
					if sv := sh.state.ActiveSession.Get(); sv != nil {
						return sv.Session.ProfileID
					}
					return ""
				}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				ui.Badge("回复中…").Style(
					s.Background(Semantic.AccentSoft),
					s.TextColor(Semantic.Accent),
				)
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				sh.renderExecutionProcessBar(
					msgID,
					func() string { return getStream().Thinking },
					0,
					func() []app.SessionToolEvent { return getStream().Tools },
					true,
					func() bool { return getStream().Text != "" },
				)
				markdown.Stream(
					func() string { return getStream().Text },
					func() bool { return false },
					&sh.state.ChatMDOptions,
				)
			})
		})
	})
}
