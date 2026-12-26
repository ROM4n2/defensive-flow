package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (sh *WorkbenchShell) renderWorkerResultCard(tribID string, card app.WorkerDispatchCard) {
	shortSHA := card.CommitSHA
	if len(shortSHA) > 8 {
		shortSHA = shortSHA[:8]
	}
	totalAdd, totalDel := 0, 0
	for _, f := range card.Files {
		totalAdd += f.Additions
		totalDel += f.Deletions
	}
	badge := "commit " + shortSHA
	badgeBg := jadeBgSoft
	if card.Error != "" {
		badge = "提交异常"
		badgeBg = dangerSoft
	} else if card.NoEdit {
		badge = "无文件改动"
		badgeBg = s.Palette.Background
	}

	ui.Column().Style(
		s.Width(s.Fill), s.Padding(8, 10), s.Gap(6), s.Radius(8),
		s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("Worker · "+card.ProfileID).Style(s.FontSize(12), s.FontWeight(s.Semibold))
			ui.Badge(badge).Style(s.Background(badgeBg))
		})
		if card.Brief != "" {
			ui.Text(card.Brief).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
		if len(card.Files) > 0 {
			ui.Text(fmt.Sprintf("改动 %d 个文件 · +%d -%d", len(card.Files), totalAdd, totalDel)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			limit := min(len(card.Files), 8)
			for _, f := range card.Files[:limit] {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(f.Path).Style(s.FontSize(11), s.MaxLines(1))
					ui.Text(fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			}
		}
		if card.Error != "" {
			ui.Text(card.Error).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		}
		ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
			if card.CommitSHA != "" {
				ui.Button("核对 Diff").OnClick(func() {
					if sh.actions.OnInspectWorkerDiff != nil {
						sh.actions.OnInspectWorkerDiff(card)
					}
				}).Style(s.Padding(2, 8), s.FontSize(11))
			}
			if card.WorktreeDir != "" && tribID != "" {
				verifying := false
				if sv := sh.state.ActiveSession.Peek(); sv != nil {
					verifying = sh.state.TribBusy.Get()[sv.Session.ID+":"+tribID+":verify"]
				}
				lbl := "运行测试"
				if verifying {
					lbl = "测试中…"
				}
				ui.Button(lbl).Disabled(verifying).OnClick(func() {
					if sh.actions.OnVerifyTrib != nil {
						sh.actions.OnVerifyTrib(tribID)
					}
				}).Style(s.Padding(2, 8), s.FontSize(11))
			}
			if card.WorktreeDir != "" {
				ui.Button("打开 Worktree").OnClick(func() {
					if sh.actions.OnOpenTerminal != nil {
						sh.actions.OnOpenTerminal(card.WorktreeDir)
					}
				}).Style(s.Padding(2, 8), s.FontSize(11))
			}
			if card.CommitSHA != "" {
				ui.Button("复制合并命令").OnClick(func() {
					if sh.actions.OnCopyText != nil {
						sh.actions.OnCopyText("git merge --ff-only "+card.CommitSHA, "已复制本地合并命令（绝不自动合并）")
					}
				}).Style(s.Padding(2, 8), s.FontSize(11))
			}
		})
	})
}

func (sh *WorkbenchShell) renderVerifyResultCard(msgID string, card app.SessionVerifyCard, currentSHA string) {
	deliv := sh.state.Delivery
	historical := card.Stale || (currentSHA != "" && card.CommitSHA != currentSHA)
	defaultOpen := !card.Passed
	open, has := deliv.VerifyExpanded.Get()[msgID]
	if !has {
		open = defaultOpen
	}

	statusText := "通过"
	badgeBg := jadeBgSoft
	if !card.Passed {
		statusText = fmt.Sprintf("退出码 %d", card.ExitCode)
		badgeBg = dangerSoft
	}
	if historical {
		statusText = "历史结果 · " + statusText
		badgeBg = s.Palette.Background
	}
	border := s.Palette.Border
	if !historical && !card.Passed {
		border = s.Palette.Danger
	} else if !historical && card.Passed {
		border = jadeColor
	}

	cmdStr := strings.Join(card.Command, " ")
	shortSHA := card.CommitSHA
	if len(shortSHA) > 8 {
		shortSHA = shortSHA[:8]
	}

	ui.Column().Style(
		s.Width(s.Fill), s.Padding(8, 10), s.Gap(6), s.Radius(8),
		s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Cursor(s.CursorPointer)).
			Label("验证卡片:"+msgID).
			OnClick(func() { deliv.ToggleVerifyExpanded(msgID, defaultOpen) }).
			Children(func() {
				ui.Text(cmdStr).Style(s.FontSize(12), s.MaxLines(1), s.FontWeight(s.Semibold))
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					if shortSHA != "" {
						ui.Text(shortSHA).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					}
					ui.Badge(statusText).Style(s.Background(badgeBg))
					ui.Text(fmt.Sprintf("%.1fs", float64(card.DurationMs)/1000)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			})

		if !open || card.Output == "" {
			return
		}
		ed := deliv.VerifyEditorFor(msgID, card.Output)
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Button("引用到对话").
				Label("引用验证:"+msgID).
				OnClick(func() {
					if sh.actions.OnQuoteEvidence == nil {
						return
					}
					q := extractEditorQuote(ed, controller.QuoteSourceVerify, cmdStr, card.CommitSHA, card.Output, "verify:"+msgID)
					sh.actions.OnQuoteEvidence(q)
				}).Style(s.Padding(2, 8), s.FontSize(11))
		})
		editor.View(ed).Style(s.Width(s.Fill), s.Height(180))
	})
}

func extractEditorQuote(ed *editor.State, src controller.QuoteSource, label, candidateSHA, fullText, idPrefix string) controller.EvidenceQuote {
	sel := ed.Selection()
	if !sel.Empty() {
		start := ed.Buffer.Pos(sel.Start())
		end := ed.Buffer.Pos(sel.End())
		return controller.EvidenceQuote{
			ID:           fmt.Sprintf("%s:%d-%d", idPrefix, start.Line+1, end.Line+1),
			Source:       src,
			Label:        label,
			StartLine:    start.Line + 1,
			EndLine:      end.Line + 1,
			CandidateSHA: candidateSHA,
			Snippet:      ed.SelectedText(),
		}
	}
	trimmed := strings.TrimSuffix(strings.ReplaceAll(fullText, "\r\n", "\n"), "\n")
	lines := strings.Split(trimmed, "\n")
	startIdx := max(0, len(lines)-controller.MaxQuoteLines)
	tail := strings.Join(lines[startIdx:], "\n")
	return controller.EvidenceQuote{
		ID:           fmt.Sprintf("%s:tail-%d", idPrefix, len(lines)),
		Source:       src,
		Label:        label,
		StartLine:    startIdx + 1,
		EndLine:      len(lines),
		CandidateSHA: candidateSHA,
		Snippet:      tail,
		Truncated:    startIdx > 0,
	}
}
