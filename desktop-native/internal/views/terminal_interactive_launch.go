package views

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderInteractiveLaunchBar() {
	term := sh.state.Terminal
	if term == nil {
		return
	}
	ui.Dynamic(func() {
		if !term.TermRunOpen.Get() {
			return
		}
		busy := term.TermRunBusy.Get()
		launch := func() {
			raw := strings.TrimSpace(term.TermRunCommand.Peek())
			if busy || raw == "" || sh.actions.OnStartInteractiveCommand == nil {
				return
			}
			dir, _ := sh.preferredTerminalTarget()
			term.TermRunCommand.Set("")
			term.TermRunOpen.Set(false)
			sh.actions.OnStartInteractiveCommand(dir, raw)
		}
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(6, 10),
			s.Gap(6),
			s.Align(s.Center),
			s.Background(Semantic.SubtleBg),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Text("受控命令").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.TextInput(term.TermRunCommand).
				Placeholder("输入可人工接管命令，例如：gh auth status 或 npm login").
				OnSubmit(launch).
				Label("受控交互命令").
				Style(s.Grow(1))
			ui.Button("运行").
				Label("启动受控交互命令").
				Disabled(func() bool { return busy || strings.TrimSpace(term.TermRunCommand.Get()) == "" }).
				OnClick(launch).
				Style(stylePrimaryBtn, s.Padding(3, 10), s.FontSize(11))
			ui.Button("取消").
				OnClick(func() { term.TermRunOpen.Set(false) }).
				Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
		})
	})
}
