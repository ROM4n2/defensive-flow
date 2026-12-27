package views

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderCommitDetailDrawer() {
	insp := sh.state.Inspector
	sha := insp.SelectedCommitSHA.Get()
	detail, hasDetail := insp.CommitDetailCache.Get()[sha]
	filterFile := insp.CommitFilterFile.Get()

	shortSHA := sha
	if len(shortSHA) > 8 {
		shortSHA = shortSHA[:8]
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.MaxHeight(300),
		s.Background(Semantic.CardBg),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(6, 10), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6),
			stylePanelHeader,
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1)).Children(func() {
				ui.Text(shortSHA).Style(
					s.Font("monospace"), s.FontSize(11),
					s.Padding(1, 6), s.Radius(4),
					s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent),
					s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder),
					s.NoShrink(true),
				)
				if hasDetail && detail.Subject != "" {
					ui.Text(detail.Subject).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.MaxLines(1), s.TextColor(s.Palette.Text))
				}
			})
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				if hasDetail && sh.actions.OnOpenCommitInDiff != nil {
					ui.Button("在改动 Diff 中查看").OnClick(func() {
						sh.actions.OnOpenCommitInDiff(detail)
					}).Style(styleSoftAccentBtn, s.Padding(2, 7), s.FontSize(11))
				}
				ui.Button("复制 SHA").OnClick(func() {
					if sh.actions.OnCopyText != nil {
						sh.actions.OnCopyText(sha, "Commit SHA")
					}
				}).Style(
					s.Padding(2, 7), s.FontSize(11), s.Radius(6),
					s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.Text),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border), styleRowHover,
				)
				iconButton(iconClose, "关闭提交详情", func() {
					insp.CommitDetailOpen.Set(false)
				}, s.TextColor(s.Palette.TextMuted))
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(6)).Children(func() {
				if insp.CommitDetailLoading.Get() && !hasDetail {
					ui.Text("正在加载改动文件与 Diff…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					return
				}
				if errMsg := insp.CommitDetailError.Get(); errMsg != "" {
					ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
					return
				}
				if !hasDetail {
					return
				}
				if detail.Body != "" {
					ui.Text(detail.Body).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
				}
				ui.Text(fmt.Sprintf("变更文件（%d）", len(detail.Files))).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				for _, f := range detail.Files {
					file := f
					rowStyle := s.Of(
						s.Width(s.Fill), s.Padding(3, 6), s.Justify(s.SpaceBetween), s.Align(s.Center),
						s.Background(Semantic.SubtleBg), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
						styleRowHover,
					)
					if filterFile == file.Path {
						rowStyle = s.Of(
							s.Width(s.Fill), s.Padding(3, 6), s.Justify(s.SpaceBetween), s.Align(s.Center),
							s.Background(Semantic.AccentSoft), s.Radius(6), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder),
						)
					}
					ui.Row().Style(rowStyle).Children(func() {
						ui.Button(file.Path).
							Label("筛选:"+file.Path).
							OnClick(func() {
								if insp.CommitFilterFile.Peek() == file.Path {
									insp.CommitFilterFile.Set("")
								} else {
									insp.CommitFilterFile.Set(file.Path)
								}
							}).Style(s.Padding(1, 5), s.FontSize(11))
						ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
							ui.Text(fmt.Sprintf("+%d", file.Additions)).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(Semantic.Success))
							ui.Text(fmt.Sprintf("-%d", file.Deletions)).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(Semantic.Danger))
							if sh.actions.OnOpenRepoFile != nil {
								ui.Button("打开").Label("打开文件:"+file.Path).OnClick(func() {
									sh.actions.OnOpenRepoFile(file.Path)
								}).Style(styleSoftAccentBtn, s.Padding(1, 6), s.FontSize(10))
							}
						})
					})
				}
				if detail.Patch != "" {
					shown := filterPatchByExactFile(detail.Patch, filterFile)
					ui.Text(shown).Style(
						s.Font("monospace"), s.FontSize(11), s.Padding(8), s.Radius(6),
						s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
						s.TextColor(s.Palette.Text),
					)
				}
			})
		})
	})
}
