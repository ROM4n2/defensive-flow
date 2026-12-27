package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderTopBanners() {
	ui.Dynamic(func() {
		errVal := sh.state.LastError.Get()
		if errVal == nil {
			return
		}
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(6, 12),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(8),
			s.Background(dangerSoft),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1), s.Wrap(true)).Children(func() {
				msg := errVal.Message
				if errVal.Code != "" {
					msg = "[" + errVal.Code + "] " + msg
				}
				ui.Text(msg).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Danger))
				if errVal.Retryable {
					ui.Badge("可重试").Style(s.Background(amberBgSoft), s.TextColor(s.RGB(180, 83, 9)))
				}
				if errVal.Detail != "" {
					ui.Text(errVal.Detail).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
				}
			})
			ui.Button("关闭提示").OnClick(func() {
				sh.state.LastError.Set(nil)
			}).Style(s.Padding(2, 8), s.FontSize(11))
		})
	})
}
