package views

import (
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderComposerCompletion(
	sessionID, mode string,
	draftSig *ui.Signal[string],
	applyCompletion func(controller.CompletionItem),
) {
	ui.Dynamic(func() {
		if sh.state.CompletionDismissed.Get() {
			return
		}
		var tribs []app.TributarySummary
		if sv := sh.state.ActiveSession.Get(); sv != nil && sv.Session.ID == sessionID {
			tribs = sv.Tributaries
		}
		agentCmds := sh.state.Controls.Snapshot.Get().Commands
		files := sh.state.ChatFlow.MentionFiles.Get()
		menu := controller.ResolveCompletionWithFiles(mode, draftSig.Get(), tribs, files, agentCmds...)
		if menu == nil || len(menu.Items) == 0 {
			return
		}
		activeIdx := sh.state.CompletionIdx.Get() % len(menu.Items)
		ui.ScrollView().Style(
			styleModalPanel,
			s.Width(s.Fill),
			s.MaxHeight(220),
			s.Padding(6),
			s.Gap(2),
		).Children(func() {
			for idx, it := range menu.Items {
				item := it
				selected := idx == activeIdx
				rowStyle := s.Of(
					styleRowHover,
					s.Width(s.Fill),
					s.Padding(6, 10),
					s.Gap(8),
					s.Align(s.Center),
					s.Cursor(s.CursorPointer),
				)
				if selected {
					rowStyle = s.Of(
						s.Width(s.Fill),
						s.Padding(6, 10),
						s.Gap(8),
						s.Align(s.Center),
						s.Radius(6),
						s.Background(Semantic.AccentSoft),
						s.BorderWidth(1),
						s.BorderColor(Semantic.AccentBorder),
						s.Cursor(s.CursorPointer),
					)
				}
				labelColor := s.Palette.Text
				if selected {
					labelColor = Semantic.Accent
				}
				badgeText := ""
				if menu.Kind == controller.CompletionSlash {
					if item.Source == "agent" {
						badgeText = "原生"
					} else {
						badgeText = "内置"
					}
				} else if menu.Kind == controller.CompletionMention {
					if item.Source == "file" {
						badgeText = "文件"
					} else {
						badgeText = "支流"
					}
				}
				row := ui.Row()
				row.Label("补全:"+item.Label).
					OnClick(func() { applyCompletion(item) }).
					Style(rowStyle).
					Children(func() {
						ui.Text(item.Label).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(labelColor))
						if badgeText != "" {
							ui.Text(badgeText).Style(
								s.FontSize(10), s.Padding(1, 5), s.Radius(4),
								s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted),
							)
						}
						desc := item.Description
						if item.InputHint != "" {
							if desc != "" {
								desc += " · "
							}
							desc += "<" + item.InputHint + ">"
						}
						ui.Text(desc).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.TextMuted))
					})
				if selected {
					row.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
				}
			}
		})
	})
}
