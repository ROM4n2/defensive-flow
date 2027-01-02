package views

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderSessionRenameDialog() {
	nav := sh.state.Nav
	if nav == nil {
		return
	}
	save := func() {
		sid := nav.RenameSessionID.Peek()
		title := strings.TrimSpace(nav.RenameTitle.Peek())
		if sid == "" || title == "" {
			return
		}
		nav.RenameDialogOpen.Set(false)
		if sh.actions.OnRenameSession != nil {
			sh.actions.OnRenameSession(sid, title)
		}
	}
	ui.Dialog(nav.RenameDialogOpen, func(panel ui.Element) {
		panel.Style(s.Width(380), s.Padding(16), s.Gap(12), s.Radius(12), s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), shadowModal).Children(func() {
			ui.Text("重命名对话").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.TextInput(nav.RenameTitle).
				Placeholder("输入新的对话标题…").
				OnSubmit(save).
				Label("对话标题").
				OnKey(func(k ui.KeyEvent) bool {
					if k.Key == ui.KeyEscape {
						nav.RenameDialogOpen.Set(false)
						return true
					}
					return false
				}).
				AutoFocus().
				Style(s.Width(s.Fill))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").
					OnClick(func() { nav.RenameDialogOpen.Set(false) }).
					Style(s.Padding(5, 12), s.Radius(6))
				ui.Button("保存").
					Label("保存对话标题").
					Disabled(func() bool { return strings.TrimSpace(nav.RenameTitle.Get()) == "" }).
					OnClick(save).
					Style(stylePrimaryBtn, s.Padding(5, 14), s.Radius(6))
			})
		})
	})
}
