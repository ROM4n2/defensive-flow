package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderDiffReviewQueue() {
	rq := sh.state.ReviewQueue
	ui.Dynamic(func() {
		comments := rq.Comments.Get()
		if len(comments) == 0 {
			return
		}
		expanded := rq.QueueExpanded.Get()
		chevron := iconChevronDown
		if !expanded {
			chevron = iconChevronRight
		}
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(6, 10),
			s.Gap(6),
			s.Background(Semantic.AccentSoft),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(Semantic.AccentBorder),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer)).OnClick(func() {
					rq.QueueExpanded.Set(!expanded)
				}).Children(func() {
					ui.Icon(chevron).Style(s.Width(12), s.Height(12), s.TextColor(Semantic.Accent))
					ui.Text(fmt.Sprintf("Diff 批注队列 (%d)", len(comments))).
						Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(Semantic.Accent))
				})
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Button("回填输入框").Label("回填批注队列").OnClick(func() {
						if sh.actions.OnFillReviewToComposer != nil {
							sh.actions.OnFillReviewToComposer(controller.FormatDiffReviewBundle(comments))
						}
					}).Style(styleSoftAccentBtn, s.Padding(2, 8), s.FontSize(11))
					ui.Button("一键发送").Label("一键发送批注队列").OnClick(func() {
						if sh.actions.OnSendReviewBundle != nil {
							sh.actions.OnSendReviewBundle(controller.FormatDiffReviewBundle(comments))
						}
					}).Style(stylePrimaryBtn, s.Padding(2, 8), s.FontSize(11))
					ui.Button("清空").Label("清空批注队列").OnClick(func() {
						rq.Comments.Set(nil)
					}).Style(s.Padding(2, 8), s.FontSize(11), s.Radius(6))
				})
			})
			if !expanded {
				return
			}
			for _, item := range comments {
				c := item
				loc := c.Path
				if c.StartLine > 0 {
					if c.EndLine > c.StartLine {
						loc = fmt.Sprintf("%s:L%d-L%d", c.Path, c.StartLine, c.EndLine)
					} else {
						loc = fmt.Sprintf("%s:L%d", c.Path, c.StartLine)
					}
				}
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(4, 8), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6),
					s.Radius(6), s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
						ui.Text(loc).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
						ui.Text(c.Comment).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.MaxLines(2))
					})
					iconButton(iconClose, "移除批注:"+c.ID, func() {
						rq.RemoveComment(c.ID)
					}, s.Padding(2), s.TextColor(s.Palette.TextMuted))
				})
			}
		})
	})
}
