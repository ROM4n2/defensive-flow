package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderAppOverlays() {
	sh.renderSettingsModal()
	sh.renderCommandPalette()

	// 状态提示浮层：严格不在 ui.Dynamic 构建期内写入信号。
	ui.Dynamic(func() {
		notice := sh.state.StatusNotice.Get()
		if notice == "" {
			return
		}
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(6, 12),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(8),
			s.Background(Semantic.AccentSoft),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(Semantic.AccentBorder),
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1)).Children(func() {
				ui.Icon(iconCheck).Style(s.Width(14), s.Height(14), s.TextColor(Semantic.Accent))
				ui.Text(notice).Style(s.FontSize(12), s.TextColor(Semantic.Accent), s.Grow(1))
			})
			iconButton(iconClose, "关闭状态提示", func() {
				sh.state.StatusNotice.Set("")
			})
		})
	})
}
