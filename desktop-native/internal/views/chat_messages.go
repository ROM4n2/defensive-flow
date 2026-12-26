package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func (sh *WorkbenchShell) renderHistoryMessage(sessionID, laneID string, m app.SessionMessage, fallbackProfile string, builderIDs []string, defaultWorker string) {
	isUser := m.Sender == "user"
	who := fallbackProfile
	if isUser {
		who = "你"
	} else if m.ProfileID != "" {
		who = m.ProfileID
	}
	align := s.Start
	bg := s.Palette.Surface
	if isUser {
		align = s.End
		bg = jadeBgSoft
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(align), s.Gap(4)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(who).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			if m.Status == "cancelled" {
				ui.Badge("已取消")
			} else if m.Status == "error" {
				ui.Badge("出错").Style(s.Background(dangerSoft))
			}
		})
		ui.Column().Style(
			s.MaxWidth(820),
			s.Padding(10, 14),
			s.Gap(8),
			s.Radius(10),
			s.Background(bg),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			if isUser {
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
				markdown.View(m.Content, &sh.state.MDOptions)
			} else if m.Error != "" {
				ui.Text(m.Error).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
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
			ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(4)).Children(func() {
				ui.Text("你").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Text(opt).Style(s.Padding(8, 12), s.Radius(10), s.Background(jadeBgSoft), s.FontSize(13))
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
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if p := getStream().ProfileID; p != "" {
						return p
					}
					if sv := sh.state.ActiveSession.Get(); sv != nil {
						return sv.Session.ProfileID
					}
					return ""
				}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Badge("回复中…").Style(s.Background(jadeBgSoft), s.TextColor(jadeColor))
			})
			ui.Column().Style(
				s.MaxWidth(820),
				s.Padding(10, 14),
				s.Gap(8),
				s.Radius(10),
				s.Background(s.Palette.Surface),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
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
					&sh.state.MDOptions,
				)
			})
		})
	})
}
