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
		return Semantic.Accent
	case t.ConfluenceTier == "L2" || t.Status == "error":
		return Semantic.Danger
	case t.ConfluenceTier == "L1" || t.Status == "needs_attention":
		return Semantic.Warning
	case t.Status == "cancelled":
		return s.Palette.TextMuted
	case t.Absorbed || t.ConfluenceTier == "L0":
		return Semantic.Success
	default:
		return Semantic.Success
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
		s.Padding(6, 16),
		s.Gap(8),
		s.Align(s.Center),
		s.Background(Semantic.HeaderBg),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		mainBg := Semantic.SubtleBg
		mainText := s.Palette.Text
		mainBorder := s.Palette.Border
		mainBorderW := float32(1)
		if activeLane == "main" {
			mainBg = Semantic.AccentSoft
			mainText = Semantic.Accent
			mainBorder = Semantic.Accent
			mainBorderW = 1.5
		}
		ui.Button("主河道").
			OnClick(func() { sh.selectLane("main") }).
			Style(
				s.Padding(4, 12),
				s.Radius(14),
				s.FontSize(12),
				s.FontWeight(s.Semibold),
				s.Background(mainBg),
				s.TextColor(mainText),
				s.BorderWidth(mainBorderW),
				s.BorderColor(mainBorder),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.NoShrink(true),
			)

		if len(tributaries) > 0 {
			ui.Row().Style(
				s.Grow(1),
				s.Gap(6),
				s.Align(s.Center),
				s.Overflow(s.ScrollX),
			).Children(func() {
				for _, trib := range tributaries {
					tr := trib
					bg := Semantic.SubtleBg
					border := s.Palette.Border
					borderW := float32(1)
					if activeLane == tr.ID {
						bg = Semantic.AccentSoft
						border = Semantic.Accent
						borderW = 1.5
					} else if tr.ConfluenceTier == "L2" || tr.Status == "error" {
						bg = Semantic.DangerSoft
						border = Semantic.DangerBorder
					}
					badge := tierShortLabel(tr)
					accLabel := acceptanceShortLabel(tr)
					ui.Row().
						Label("支流:"+tr.ID).
						Tooltip(fmt.Sprintf("%s（%s）", tr.Title, tr.WorkerProfile)).
						OnClick(func() { sh.selectLane(tr.ID) }).
						Style(
							s.Gap(6),
							s.Padding(4, 10),
							s.Align(s.Center),
							s.Radius(14),
							s.Background(bg),
							s.BorderWidth(borderW),
							s.BorderColor(border),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
							s.Cursor(s.CursorPointer),
							s.NoShrink(true),
						).Children(func() {
						ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(tierDotColor(tr)))
						ui.Text(tr.Title).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.Text))
						if badge != "" {
							ui.Badge(badge).Style(
								s.Background(Semantic.CardBg),
								s.TextColor(s.Palette.TextMuted),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
							)
						}
						if accLabel != "" {
							accStyle := s.Of(s.Background(Semantic.CardBg), s.TextColor(s.Palette.TextMuted))
							if tr.Acceptance != nil && tr.Acceptance.AllRequiredPassed {
								accStyle = s.Of(s.Background(Semantic.SuccessSoft), s.TextColor(Semantic.Success))
							} else if tr.Acceptance != nil && tr.Acceptance.HasEvidence {
								accStyle = s.Of(s.Background(Semantic.WarningSoft), s.TextColor(Semantic.WarningText))
							}
							ui.Badge(accLabel).Style(accStyle)
						}
					})
				}
			})
		} else {
			ui.Row().Style(s.Grow(1))
		}

		ui.ButtonBase().
			Label("+ 新支流").
			Tooltip("开启并行隔离支流（不阻塞主河道）").
			OnClick(func() {
				sh.selectLane("main")
				sh.state.ShowBranchDrawer.Set(true)
			}).
			Style(styleSoftAccentBtn, s.Padding(4, 10), s.Radius(14), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).
			Children(func() {
				ui.Icon(iconPlus).Style(s.Width(12), s.Height(12))
				ui.Text("新支流").Style(s.FontSize(12), s.FontWeight(s.Semibold))
			})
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
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		for _, trib := range running {
			tr := trib
			branch := strings.TrimPrefix(tr.WorktreeBranch, "dfs-flow/")
			ui.Row().
				Label("水牌:"+tr.ID).
				OnClick(func() { sh.selectLane(tr.ID) }).
				Style(
					s.Width(s.Fill),
					s.Padding(10, 14),
					s.Justify(s.SpaceBetween),
					s.Align(s.Center),
					s.Radius(10),
					s.Background(Semantic.AccentSoft),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Cursor(s.CursorPointer),
				).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Badge("运行中支流").Style(
						s.Background(Semantic.CardBg),
						s.TextColor(Semantic.Accent),
						s.BorderWidth(1),
						s.BorderColor(Semantic.AccentBorder),
					)
					ui.Text(tr.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(tr.WorkerProfile).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					if branch != "" {
						ui.Badge(branch).Style(
							s.Background(Semantic.CardBg),
							s.TextColor(s.Palette.TextMuted),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
						)
					}
					ui.Badge("点击潜入").Style(
						s.Background(Semantic.CardBg),
						s.TextColor(Semantic.Accent),
						s.BorderWidth(1),
						s.BorderColor(Semantic.AccentBorder),
					)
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
