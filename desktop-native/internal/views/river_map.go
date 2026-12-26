package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func tierDotColor(t app.TributarySummary) s.Color {
	switch {
	case t.Status == "running":
		return jadeColor
	case t.ConfluenceTier == "L2" || t.Status == "error":
		return s.Palette.Danger
	case t.ConfluenceTier == "L1" || t.Status == "needs_attention":
		return s.Palette.Warning
	case t.Status == "cancelled":
		return s.Palette.TextMuted
	default:
		return jadeColor
	}
}

func tierShortLabel(t app.TributarySummary) string {
	switch {
	case t.Status == "running":
		return "运行中"
	case t.Status == "cancelled":
		return "已取消"
	case t.ConfluenceTier == "L2":
		return "L2"
	case t.ConfluenceTier == "L1":
		return "L1"
	case t.Absorbed:
		return "已汇入"
	case t.ConfluenceTier == "L0":
		return "L0"
	default:
		return ""
	}
}

func acceptanceShortLabel(t app.TributarySummary) string {
	acc := t.Acceptance
	if acc == nil || !acc.HasSpec {
		return ""
	}
	if !acc.HasEvidence {
		if acc.SpecVersion > 0 {
			return fmt.Sprintf("验收 v%d 未验证", acc.SpecVersion)
		}
		return "验收未验证"
	}
	total := acc.Counts.Passed + acc.Counts.Failed + acc.Counts.Unverified + acc.Counts.PendingManual + acc.Counts.Blocked
	return fmt.Sprintf("验收 %d/%d", acc.Counts.Passed, total)
}

func (sh *WorkbenchShell) renderRiverStreamMap(tributaries []app.TributarySummary, activeLane string) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 12),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		mainBg := s.Palette.Background
		if activeLane == "main" {
			mainBg = jadeBgSoft
		}
		ui.Button("主河道").
			OnClick(func() { sh.selectLane("main") }).
			Style(s.Padding(3, 10), s.Radius(14), s.Background(mainBg), s.TextColor(jadeColor), s.NoShrink(true))

		if len(tributaries) > 0 {
			ui.Row().Style(
				s.Grow(1),
				s.Gap(6),
				s.Align(s.Center),
				s.Overflow(s.ScrollX),
			).Children(func() {
				for _, trib := range tributaries {
					tr := trib
					bg := s.Palette.Background
					border := s.Palette.Border
					if activeLane == tr.ID {
						bg = jadeBgSoft
						border = jadeColor
					} else if tr.ConfluenceTier == "L2" {
						bg = dangerSoft
						border = s.Palette.Danger
					}
					badge := tierShortLabel(tr)
					accLabel := acceptanceShortLabel(tr)
					ui.Row().
						Label("支流:"+tr.ID).
						Tooltip(fmt.Sprintf("%s（%s）", tr.Title, tr.WorkerProfile)).
						OnClick(func() { sh.selectLane(tr.ID) }).
						Style(
							s.Gap(5),
							s.Padding(3, 9),
							s.Align(s.Center),
							s.Radius(14),
							s.Background(bg),
							s.BorderWidth(1),
							s.BorderColor(border),
							s.Cursor(s.CursorPointer),
							s.NoShrink(true),
						).Children(func() {
						ui.Text("●").Style(s.FontSize(9), s.TextColor(tierDotColor(tr)))
						ui.Text(tr.Title).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.Text))
						if badge != "" {
							ui.Badge(badge)
						}
						if accLabel != "" {
							accStyle := s.Background(s.Palette.Surface)
							if tr.Acceptance != nil && tr.Acceptance.AllRequiredPassed {
								accStyle = s.Background(jadeBgSoft)
							} else if tr.Acceptance != nil && tr.Acceptance.HasEvidence {
								accStyle = s.Background(amberBgSoft)
							}
							ui.Badge(accLabel).Style(accStyle)
						}
					})
				}
			})
		} else {
			ui.Row().Style(s.Grow(1))
		}

		ui.Button("+ 新支流").
			Tooltip("开启并行隔离支流（不阻塞主河道）").
			OnClick(func() {
				sh.selectLane("main")
				sh.state.ShowBranchDrawer.Set(true)
			}).
			Style(s.Padding(3, 10), s.Radius(14), s.NoShrink(true))
	})
}

func (sh *WorkbenchShell) renderLiveTributaryWaterCards(tributaries []app.TributarySummary) {
	var running []app.TributarySummary
	for _, tr := range tributaries {
		if tr.Status == "running" {
			running = append(running, tr)
		}
	}
	if len(running) == 0 {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		for _, trib := range running {
			tr := trib
			branch := strings.TrimPrefix(tr.WorktreeBranch, "dfs-flow/")
			ui.Row().
				Label("水牌:"+tr.ID).
				OnClick(func() { sh.selectLane(tr.ID) }).
				Style(
					s.Width(s.Fill),
					s.Padding(8, 12),
					s.Justify(s.SpaceBetween),
					s.Align(s.Center),
					s.Radius(8),
					s.Background(jadeBgSoft),
					s.BorderWidth(1),
					s.BorderColor(jadeColor),
					s.Cursor(s.CursorPointer),
				).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Badge("运行中支流").Style(s.Background(s.Palette.Surface), s.TextColor(jadeColor))
					ui.Text(tr.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(tr.WorkerProfile).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					if branch != "" {
						ui.Badge(branch)
					}
					ui.Badge("点击潜入").Style(s.Background(s.Palette.Surface), s.TextColor(jadeColor))
				})
			})
		}
	})
}

func (sh *WorkbenchShell) selectLane(laneID string) {
	sh.state.SwitchLane(laneID)
	if sh.actions.OnSelectLane != nil {
		sh.actions.OnSelectLane(laneID)
	}
}
