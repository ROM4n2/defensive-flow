package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func confluenceTierMeta(tier string) (label string, bg, fg, border s.Color) {
	switch tier {
	case "L2":
		return "L2 · 需主河道共议", Semantic.DangerSoft, Semantic.Danger, Semantic.DangerBorder
	case "L1":
		return "L1 · 支流内消化", Semantic.WarningSoft, Semantic.WarningText, Semantic.WarningBorder
	case "L0":
		return "L0 · 平静汇流", Semantic.SuccessSoft, Semantic.Success, Semantic.AccentBorder
	default:
		if tier == "" {
			tier = "汇流"
		}
		return tier, Semantic.SubtleBg, s.Palette.TextMuted, s.Palette.Border
	}
}

func (sh *WorkbenchShell) renderConfluenceCard(sessionID string, card app.ConfluenceCard) {
	tierLabel, tierBg, tierFg, tierBorder := confluenceTierMeta(card.Tier)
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
		styleCardRaised,
		s.Width(s.Fill),
		s.Padding(12, 14),
		s.Gap(8),
		s.BorderColor(tierBorder),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(card.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				ui.Badge(tierLabel).Style(
					s.Background(tierBg), s.TextColor(tierFg),
					s.BorderWidth(1), s.BorderColor(tierBorder),
				)
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				if card.WorkerProfile != "" {
					ui.Text(card.WorkerProfile).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
				if shortSHA != "" {
					ui.Badge("commit "+shortSHA).Style(s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
				}
				if card.NoEdit {
					ui.Badge("无代码改动").Style(s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
				} else if len(card.Files) > 0 {
					ui.Text(fmt.Sprintf("%d 文件 +%d -%d", len(card.Files), totalAdd, totalDel)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
				if card.VerifyRan {
					if card.VerifyPassed {
						ui.Badge("验证通过").Style(s.Background(Semantic.SuccessSoft), s.TextColor(Semantic.Success))
					} else {
						ui.Badge(fmt.Sprintf("验证失败(%d)", card.VerifyExitCode)).Style(s.Background(Semantic.DangerSoft), s.TextColor(Semantic.Danger))
					}
				}
				if acc := card.Acceptance; acc != nil {
					bg, fg := Semantic.SubtleBg, s.Palette.TextMuted
					if acc.AllRequiredPassed {
						bg, fg = Semantic.SuccessSoft, Semantic.Success
					} else if acc.HasEvidence {
						bg, fg = Semantic.WarningSoft, Semantic.WarningText
					}
					el := ui.Badge(acc.Label).Style(s.Background(bg), s.TextColor(fg))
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
			ui.Column().Style(
				s.Width(s.Fill), s.Padding(8, 10), s.Gap(6), s.Radius(8),
				s.Background(Semantic.WarningSoft), s.BorderWidth(1), s.BorderColor(Semantic.WarningBorder),
			).Children(func() {
				ui.Text("体系改进建议（主动上浮）").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(Semantic.WarningText))
				ui.Text(card.SystemicSuggestion).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
				ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Button("回喂主河道处理").Label("回喂主河道处理").OnClick(func() {
						if sh.actions.OnFeedSystemicSuggestion != nil {
							sh.actions.OnFeedSystemicSuggestion(card)
						}
					}).Style(s.Padding(3, 9), s.FontSize(11), s.Radius(6), s.Background(Semantic.CardBg), s.TextColor(s.Palette.Text), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					ui.Button("复制脱敏 Issue 草稿").Label("复制脱敏 Issue 草稿").OnClick(func() {
						if sh.actions.OnCopySystemicIssueDraft != nil {
							sh.actions.OnCopySystemicIssueDraft(card)
						}
					}).Style(s.Padding(3, 9), s.FontSize(11), s.Radius(6), s.Background(Semantic.CardBg), s.TextColor(s.Palette.Text), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					ui.Button("查重 (gh)").Label("查重 (gh)").OnClick(func() {
						if sh.actions.OnCheckSystemicDuplicates != nil {
							sh.actions.OnCheckSystemicDuplicates(card)
						}
					}).Style(s.Padding(3, 9), s.FontSize(11), s.Radius(6), s.Background(Semantic.CardBg), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder))
				})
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
			}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))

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
			}).Style(styleSoftAccentBtn, s.Padding(4, 10), s.FontSize(11))

			if card.CommitSHA != "" {
				ui.Button("核对 Diff").OnClick(func() {
					if sh.actions.OnInspectConfluenceDiff != nil {
						sh.actions.OnInspectConfluenceDiff(card)
					}
				}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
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
				}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
			}
			if sessionID != "" && card.Acceptance != nil {
				ui.Button("验收详情").OnClick(func() {
					if sh.actions.OnOpenAcceptance != nil {
						sh.actions.OnOpenAcceptance(sessionID, card.TributaryID, card.Title)
					}
				}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
			}
			if card.WorktreeDir != "" {
				ui.Button("打开 Worktree").OnClick(func() {
					if sh.actions.OnOpenTerminal != nil {
						sh.actions.OnOpenTerminal(card.WorktreeDir)
					}
				}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
			}
			if card.CommitSHA != "" {
				ui.Button("复制合并命令").OnClick(func() {
					if sh.actions.OnCopyText != nil {
						sh.actions.OnCopyText("git merge --ff-only "+card.CommitSHA, "已复制本地合并命令（绝不自动合并）")
					}
				}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
			}
		})
	})
}
