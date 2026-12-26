package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func currentCandidateSHAForLane(st *UIState, sessionID, laneID string) string {
	if laneID == "" || laneID == "main" {
		return ""
	}
	snap := st.Snapshot.Get()
	if snap.SessionID == sessionID {
		for _, t := range snap.Tributaries {
			if t.TributaryID == laneID && t.CandidateSHA != "" {
				return t.CandidateSHA
			}
		}
	}
	if tv, ok := st.TributaryViews.Get()[laneID]; ok && tv.Tributary.LatestCommitSHA != "" {
		return tv.Tributary.LatestCommitSHA
	}
	if sv := st.ActiveSession.Get(); sv != nil && sv.Session.ID == sessionID {
		if sum := findTributarySummary(sv.Tributaries, laneID); sum != nil {
			return sum.LatestCommitSHA
		}
	}
	return ""
}

func (sh *WorkbenchShell) renderQuoteChips(sessionID, activeLane string) {
	laneKey := sessionID + ":" + activeLane
	deliv := sh.state.Delivery
	ui.Dynamic(func() {
		quotes := deliv.DraftQuotes.Get()[laneKey]
		if len(quotes) == 0 {
			return
		}
		currentSHA := currentCandidateSHAForLane(sh.state, sessionID, activeLane)
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			for _, quote := range quotes {
				q := quote
				stale := controller.IsQuoteStale(q, currentSHA)
				label := q.Path
				if label == "" {
					label = q.Label
				}
				if label == "" {
					label = string(q.Source)
				}
				if q.StartLine > 0 {
					if q.EndLine > q.StartLine {
						label += fmt.Sprintf(":L%d-L%d", q.StartLine, q.EndLine)
					} else {
						label += fmt.Sprintf(":L%d", q.StartLine)
					}
				}
				bg := s.Palette.Background
				border := s.Palette.Border
				if stale {
					bg = amberBgSoft
					border = s.Palette.Warning
				}
				ui.Row().Style(
					s.Gap(4), s.Padding(2, 6), s.Radius(12), s.Align(s.Center),
					s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
				).Children(func() {
					ui.Text(label).Style(s.FontSize(11))
					if stale {
						ui.Badge("旧候选 · "+controller.ShortQuoteSHA(q.CandidateSHA)).Style(s.Background(amberBgSoft))
					} else if q.CandidateSHA != "" {
						ui.Badge("@" + controller.ShortQuoteSHA(q.CandidateSHA))
					}
					ui.Button("×").
						Label("移除引用:"+q.ID).
						OnClick(func() { deliv.RemoveQuote(laneKey, q.ID) }).
						Style(s.Padding(0, 4), s.FontSize(10))
				})
			}
		})
	})
}
