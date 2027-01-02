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
			headerTitleBarStyle(6, 12, 12, alwaysTrue, alwaysTrue),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(8),
			s.Background(Semantic.DangerSoft),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(Semantic.DangerBorder),
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1), s.Wrap(true)).Children(func() {
				ui.Icon(iconAlert).Style(s.Width(14), s.Height(14), s.TextColor(Semantic.Danger))
				msg := errVal.Message
				if errVal.Code != "" {
					msg = "[" + errVal.Code + "] " + msg
				}
				ui.Text(msg).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(Semantic.Danger))
				if errVal.Retryable {
					ui.Badge("可重试").Style(
						s.Background(Semantic.WarningSoft),
						s.TextColor(Semantic.WarningText),
						s.BorderWidth(1),
						s.BorderColor(Semantic.WarningBorder),
					)
				}
				if errVal.Detail != "" {
					ui.Text(errVal.Detail).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
				}
			})
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				if sh.actions.OnCopyText != nil {
					copyText := errVal.Message
					if errVal.Code != "" {
						copyText = "[" + errVal.Code + "] " + copyText
					}
					if errVal.Detail != "" {
						copyText += "\n" + errVal.Detail
					}
					iconButton(iconCopy, "复制错误详情", func() {
						sh.actions.OnCopyText(RedactSensitiveText(copyText), "已复制错误详情")
					}, s.TextColor(s.Palette.TextMuted)).Tooltip("复制脱敏错误详情")
				}
				iconButton(iconClose, "关闭提示", func() {
					sh.state.LastError.Set(nil)
				})
			})
		})
	})
}
