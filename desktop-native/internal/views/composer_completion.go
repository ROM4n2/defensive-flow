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
		menu := controller.ResolveCompletion(mode, draftSig.Get(), tribs)
		if menu == nil || len(menu.Items) == 0 {
			return
		}
		activeIdx := sh.state.CompletionIdx.Get() % len(menu.Items)
		ui.Column().Style(
			styleModalPanel,
			s.Width(s.Fill),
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
				ui.Row().
					Label("补全:" + item.Label).
					OnClick(func() { applyCompletion(item) }).
					Style(rowStyle).
					Children(func() {
						ui.Text(item.Label).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(labelColor))
						ui.Text(item.Description).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.TextMuted))
					})
			}
		})
	})
}
