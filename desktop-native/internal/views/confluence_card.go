package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func confluenceTierMeta(tier string) (label string, bg, border s.Color) {
	switch tier {
	case "L2":
		return "L2 · 需主河道共议", dangerSoft, s.Palette.Danger
	case "L1":
		return "L1 · 支流内消化", amberBgSoft, s.Palette.Warning
	case "L0":
		return "L0 · 平静汇流", jadeBgSoft, jadeColor
	default:
		if tier == "" {
			tier = "汇流"
		}
		return tier, s.Palette.Background, s.Palette.Border
	}
}

func (sh *WorkbenchShell) renderConfluenceCard(sessionID string, card app.ConfluenceCard) {
	tierLabel, tierBg, tierBorder := confluenceTierMeta(card.Tier)
	totalAdd, totalDel := 0, 0
	for _, f := range card.Files {
		totalAdd += f.Additions
		totalDel += f.Deletions
	}
	shortSHA := card.CommitSHA
	if len(shortSHA) > 8 {
		shortSHA = shortSHA[:8]
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Gap(6),
		s.Radius(8),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(tierBorder),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(card.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				ui.Badge(tierLabel).Style(s.Background(tierBg))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				if card.WorkerProfile != "" {
					ui.Text(card.WorkerProfile).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
				if shortSHA != "" {
					ui.Badge("commit " + shortSHA)
				}
				if card.NoEdit {
					ui.Badge("无代码改动")
				} else if len(card.Files) > 0 {
					ui.Text(fmt.Sprintf("%d 文件 +%d -%d", len(card.Files), totalAdd, totalDel)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
				if card.VerifyRan {
					if card.VerifyPassed {
						ui.Badge("验证通过").Style(s.Background(jadeBgSoft), s.TextColor(jadeColor))
					} else {
						ui.Badge(fmt.Sprintf("验证失败(%d)", card.VerifyExitCode)).Style(s.Background(dangerSoft))
					}
				}
				if acc := card.Acceptance; acc != nil {
					bg := s.Palette.Surface
					if acc.AllRequiredPassed {
						bg = jadeBgSoft
					} else if acc.HasEvidence {
						bg = amberBgSoft
					}
					el := ui.Badge(acc.Label).Style(s.Background(bg))
					if acc.GateReason != "" {
						el.Tooltip(acc.GateReason)
					}
				}
			})
		})

		if card.Reason != "" {
			ui.Text(card.Reason).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
		if card.Summary != "" {
			ui.Text(card.Summary).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
		}
		if card.SystemicSuggestion != "" {
			ui.Column().Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(6), s.Background(amberBgSoft)).Children(func() {
				ui.Text("体系改进建议（主动上浮）").Style(s.FontSize(11), s.FontWeight(s.Semibold))
				ui.Text(card.SystemicSuggestion).Style(s.FontSize(12))
			})
		}

		absorbBusyKey := sessionID + ":" + card.TributaryID + ":absorb"
		verifyBusyKey := sessionID + ":" + card.TributaryID + ":verify"
		busyMap := sh.state.TribBusy.Get()
		absorbing := busyMap[absorbBusyKey]
		verifying := busyMap[verifyBusyKey]

		ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Button("潜入支流").OnClick(func() {
				sh.selectLane(card.TributaryID)
			}).Style(s.Padding(3, 8), s.FontSize(11))

			absorbLabel := "汇入主线"
			if card.Absorbed {
				absorbLabel = "已汇入主线"
			} else if absorbing {
				absorbLabel = "汇入中…"
			}
			ui.Button(absorbLabel).Disabled(card.Absorbed || absorbing).OnClick(func() {
				if sh.actions.OnAbsorbTrib != nil {
					sh.actions.OnAbsorbTrib(card.TributaryID)
				}
			}).Style(s.Padding(3, 8), s.FontSize(11), s.Background(jadeBgSoft), s.TextColor(jadeColor))

			if card.CommitSHA != "" {
				ui.Button("核对 Diff").OnClick(func() {
					if sh.actions.OnInspectConfluenceDiff != nil {
						sh.actions.OnInspectConfluenceDiff(card)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
			if card.WorktreeDir != "" {
				vl := "运行测试"
				if verifying {
					vl = "运行中…"
				}
				ui.Button(vl).Disabled(verifying).OnClick(func() {
					if sh.actions.OnVerifyTrib != nil {
						sh.actions.OnVerifyTrib(card.TributaryID)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
			if sessionID != "" && card.Acceptance != nil {
				ui.Button("验收详情").OnClick(func() {
					if sh.actions.OnOpenAcceptance != nil {
						sh.actions.OnOpenAcceptance(sessionID, card.TributaryID, card.Title)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
			if card.WorktreeDir != "" {
				ui.Button("打开 Worktree").OnClick(func() {
					if sh.actions.OnOpenTerminal != nil {
						sh.actions.OnOpenTerminal(card.WorktreeDir)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
			if card.CommitSHA != "" {
				ui.Button("复制合并命令").OnClick(func() {
					if sh.actions.OnCopyText != nil {
						sh.actions.OnCopyText("git merge --ff-only "+card.CommitSHA, "已复制本地合并命令（绝不自动合并）")
					}
				}).Style(s.Padding(3, 8), s.FontSize(11))
			}
		})
	})
}
