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
			s.Padding(5, 12),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Background(jadeBgSoft),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Text(notice).Style(s.FontSize(12), s.TextColor(jadeColor), s.Grow(1))
			ui.Button("×").Label("关闭状态提示").OnClick(func() {
				sh.state.StatusNotice.Set("")
			}).Style(s.Padding(1, 6), s.FontSize(11))
		})
	})
}
