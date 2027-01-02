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
	who := fallbackProfile
	if isUser {
		who = "你"
	} else if m.ProfileID != "" {
		who = m.ProfileID
	}
	align := s.Start
	maxW := float32(840)
	padV, padH := float32(12), float32(16)
	bg := Semantic.CardBg
	border := s.Palette.Border
	if isUser {
		align = s.End
		maxW = 760
		padV, padH = 10, 14
		bg = Semantic.UserBubbleBg
		border = Semantic.AccentBorder
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(align), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if isUser {
				ui.Badge(who).Style(
					s.Background(Semantic.AccentSoft),
					s.TextColor(Semantic.Accent),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
				)
			} else {
				ui.Badge(who).Style(
					s.Background(Semantic.SubtleBg),
					s.TextColor(s.Palette.TextMuted),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				)
			}
			if m.Status == "cancelled" {
				ui.Badge("已取消").Style(
					s.Background(Semantic.SubtleBg),
					s.TextColor(s.Palette.TextMuted),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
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
			sh.renderMessageActionBar(sessionID, laneID, m, isUser, retryPrompt, sh.actions.OnAskSideChat)
		})
		ui.Column().Style(
			s.MaxWidth(maxW),
			s.Padding(padV, padH),
			s.Gap(10),
			s.Radius(12),
			s.Background(bg),
			s.BorderWidth(1),
			s.BorderColor(border),
		).Children(func() {
			if isUser {
				renderMessageAttachmentChips(m.Attachments)
				ui.Text(m.Content).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
				return
			}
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
			ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(6)).Children(func() {
				ui.Badge("你").Style(
					s.Background(Semantic.AccentSoft),
					s.TextColor(Semantic.Accent),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
				)
				ui.Box().Style(
					s.MaxWidth(760),
					s.Padding(10, 14),
					s.Radius(12),
					s.Background(Semantic.UserBubbleBg),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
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
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Badge(func() string {
					if p := getStream().ProfileID; p != "" {
						return p
					}
					if sv := sh.state.ActiveSession.Get(); sv != nil {
						return sv.Session.ProfileID
					}
					return ""
				}).Style(
					s.Background(Semantic.SubtleBg),
					s.TextColor(s.Palette.TextMuted),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				)
				ui.Badge("回复中…").Style(
					s.Background(Semantic.AccentSoft),
					s.TextColor(Semantic.Accent),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
				)
			})
			ui.Column().Style(
				s.MaxWidth(840),
				s.Padding(12, 16),
				s.Gap(10),
				s.Radius(12),
				s.Background(Semantic.CardBg),
				s.BorderWidth(1),
				s.BorderColor(Semantic.AccentBorder),
			).Children(func() {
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
