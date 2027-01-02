package views

import (
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) composeLaneDraftWithSnippets(laneKey, draft string) (string, bool) {
	snippets := sh.state.Media.SnippetsForLanePeek(laneKey)
	if len(snippets) == 0 {
		return draft, false
	}
	composed := controller.ComposePromptWithSnippets(draft, snippets)
	sh.state.Media.ClearSnippetsForLane(laneKey)
	return composed, true
}

func (sh *WorkbenchShell) renderComposerSnippets(laneKey string) {
	ui.Dynamic(func() {
		snippets := sh.state.Media.SnippetsForLane(laneKey)
		if len(snippets) == 0 {
			return
		}
		expandedID := sh.state.Media.ExpandedSnippetID.Get()
		var expanded *controller.PastedSnippet
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
				for _, item := range snippets {
					sn := item
					isOpen := expandedID == sn.ID
					if isOpen {
						cp := sn
						expanded = &cp
					}
					bg := Semantic.SubtleBg
					border := s.Palette.Border
					if isOpen {
						bg = Semantic.AccentSoft
						border = Semantic.AccentBorder
					}
					ui.Row().Style(
						s.Padding(3, 6),
						s.Gap(6),
						s.Align(s.Center),
						s.Radius(7),
						s.Background(bg),
						s.BorderWidth(1),
						s.BorderColor(border),
					).Children(func() {
						ui.ButtonBase().
							Label("预览片段:"+sn.ID).
							Tooltip(sn.Preview).
							OnClick(func() {
								if isOpen {
									sh.state.Media.ExpandedSnippetID.Set("")
									return
								}
								sh.state.Media.ExpandedSnippetID.Set(sn.ID)
							}).
							Style(s.Align(s.Center), s.Gap(4), s.Cursor(s.CursorPointer)).
							Children(func() {
								ui.Icon(iconFile).Style(s.Width(11), s.Height(11), s.TextColor(Semantic.Accent), s.NoShrink(true))
								ui.Text(sn.Label).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.MaxLines(1))
							})
						if sh.actions.OnExpandSnippetToDraft != nil {
							ui.ButtonBase().
								Label("展开片段:"+sn.ID).
								Tooltip("展回输入框编辑").
								OnClick(func() { sh.actions.OnExpandSnippetToDraft(laneKey, sn.ID) }).
								Style(styleRowHover, s.Padding(1, 3), s.Radius(4), s.Cursor(s.CursorPointer)).
								Children(func() {
									ui.Text("展开").Style(s.FontSize(10), s.TextColor(Semantic.Accent))
								})
						}
						if sh.actions.OnRemoveSnippet != nil {
							ui.ButtonBase().
								Label("移除片段:"+sn.ID).
								Tooltip("移除此粘贴片段").
								OnClick(func() { sh.actions.OnRemoveSnippet(laneKey, sn.ID) }).
								Style(styleRowHover, s.Padding(1, 2), s.Radius(4), s.Cursor(s.CursorPointer), s.NoShrink(true)).
								Children(func() {
									ui.Icon(iconClose).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted))
								})
						}
					})
				}
			})
			if expanded != nil {
				ui.Box().Style(
					s.Width(s.Fill),
					s.Padding(6, 8),
					s.Radius(6),
					s.Background(Semantic.CardBg),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
				).Children(func() {
					ui.Text(expanded.Text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(8))
				})
			}
		})
	})
}
