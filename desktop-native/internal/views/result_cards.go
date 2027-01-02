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
	badgeBg, badgeFg := Semantic.SuccessSoft, Semantic.Success
	if card.Error != "" {
		badge = "提交异常"
		badgeBg, badgeFg = Semantic.DangerSoft, Semantic.Danger
	} else if card.NoEdit {
		badge = "无文件改动"
		badgeBg, badgeFg = Semantic.SubtleBg, s.Palette.TextMuted
	}

	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(10, 12), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("Worker · "+card.ProfileID).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Badge(badge).Style(s.Background(badgeBg), s.TextColor(badgeFg))
		})
		if card.Brief != "" {
			ui.Text(card.Brief).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
		if len(card.Files) > 0 {
			ui.Text(fmt.Sprintf("改动 %d 个文件 · +%d -%d", len(card.Files), totalAdd, totalDel)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			limit := min(len(card.Files), 8)
			for _, f := range card.Files[:limit] {
				ui.Row().Style(styleRowHover, s.Width(s.Fill), s.Padding(2, 4), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(f.Path).Style(s.FontSize(11), s.MaxLines(1), s.TextColor(s.Palette.Text))
					ui.Text(fmt.Sprintf("+%d -%d", f.Additions, f.Deletions)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			}
		}
		if card.Error != "" {
			ui.Text(card.Error).Style(s.FontSize(12), s.TextColor(Semantic.Danger))
		}
		ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
			if card.CommitSHA != "" {
				ui.Button("核对 Diff").OnClick(func() {
					if sh.actions.OnInspectWorkerDiff != nil {
						sh.actions.OnInspectWorkerDiff(card)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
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
				}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
			}
			if card.WorktreeDir != "" {
				ui.Button("打开 Worktree").OnClick(func() {
					if sh.actions.OnOpenTerminal != nil {
						sh.actions.OnOpenTerminal(card.WorktreeDir)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
			}
			if card.CommitSHA != "" {
				ui.Button("从此提交分叉").
					Label("分叉提交:"+shortSHA).
					Tooltip("基于此历史提交在隔离 Worktree 开启新支流（零破坏性回退）").
					OnClick(func() {
						sh.state.BranchBaseSHA.Set(card.CommitSHA)
						if sh.state.BranchTitle.Peek() == "" {
							sh.state.BranchTitle.Set("分叉 @ " + shortSHA)
						}
						sh.selectLane("main")
						sh.state.ShowBranchDrawer.Set(true)
					}).Style(styleSoftAccentBtn, s.Padding(3, 8), s.FontSize(11))
				if tribID != "" && sh.actions.OnCompareCommits != nil {
					if sv := sh.state.ActiveSession.Peek(); sv != nil {
						if ts := findTributarySummary(sv.Tributaries, tribID); ts != nil && ts.LatestCommitSHA != "" && ts.LatestCommitSHA != card.CommitSHA {
							latestSHA := ts.LatestCommitSHA
							ui.Button("对比最新").
								Label("对比最新:"+shortSHA).
								OnClick(func() {
									sh.actions.OnCompareCommits(card.CommitSHA, latestSHA)
								}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
						}
					}
				}
				ui.Button("复制合并命令").OnClick(func() {
					if sh.actions.OnCopyText != nil {
						sh.actions.OnCopyText("git merge --ff-only "+card.CommitSHA, "已复制本地合并命令（绝不自动合并）")
					}
				}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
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
	badgeBg, badgeFg := Semantic.SuccessSoft, Semantic.Success
	border := Semantic.AccentBorder
	if !card.Passed {
		statusText = fmt.Sprintf("退出码 %d", card.ExitCode)
		badgeBg, badgeFg = Semantic.DangerSoft, Semantic.Danger
		border = Semantic.DangerBorder
	}
	if historical {
		statusText = "历史结果 · " + statusText
		badgeBg, badgeFg = Semantic.SubtleBg, s.Palette.TextMuted
		border = s.Palette.Border
	}

	cmdStr := strings.Join(card.Command, " ")
	shortSHA := card.CommitSHA
	if len(shortSHA) > 8 {
		shortSHA = shortSHA[:8]
	}

	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(10, 12), s.Gap(6), s.BorderColor(border)).Children(func() {
		ui.Row().Style(styleRowHover, s.Width(s.Fill), s.Padding(2, 4), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Cursor(s.CursorPointer)).
			Label("验证卡片:" + msgID).
			OnClick(func() { deliv.ToggleVerifyExpanded(msgID, defaultOpen) }).
			Children(func() {
				chevron := iconChevronRight
				if open {
					chevron = iconChevronDown
				}
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1)).Children(func() {
					ui.Icon(chevron).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
					ui.Text(cmdStr).Style(s.FontSize(12), s.MaxLines(1), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					if shortSHA != "" {
						ui.Text(shortSHA).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					}
					ui.Badge(statusText).Style(s.Background(badgeBg), s.TextColor(badgeFg))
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
				}).Style(styleSoftAccentBtn, s.Padding(3, 8), s.FontSize(11))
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

// extractFileEditorQuote 从只读代码/文本预览器提取选区引用（无选区时截取头部有界行数）。
func extractFileEditorQuote(ed *editor.State, filePath, fullText string) controller.EvidenceQuote {
	if ed != nil {
		sel := ed.Selection()
		if !sel.Empty() {
			start := ed.Buffer.Pos(sel.Start())
			end := ed.Buffer.Pos(sel.End())
			return controller.EvidenceQuote{
				ID:        fmt.Sprintf("file:%s:%d-%d", filePath, start.Line+1, end.Line+1),
				Source:    controller.QuoteSourceFile,
				Label:     filePath,
				Path:      filePath,
				StartLine: start.Line + 1,
				EndLine:   end.Line + 1,
				Snippet:   ed.SelectedText(),
			}
		}
	}
	trimmed := strings.TrimSuffix(strings.ReplaceAll(fullText, "\r\n", "\n"), "\n")
	lines := strings.Split(trimmed, "\n")
	endIdx := min(controller.MaxQuoteLines, len(lines))
	head := strings.Join(lines[:endIdx], "\n")
	return controller.EvidenceQuote{
		ID:        fmt.Sprintf("file:%s:1-%d", filePath, endIdx),
		Source:    controller.QuoteSourceFile,
		Label:     filePath,
		Path:      filePath,
		StartLine: 1,
		EndLine:   endIdx,
		Snippet:   head,
		Truncated: len(lines) > controller.MaxQuoteLines,
	}
}
