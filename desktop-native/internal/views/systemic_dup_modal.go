package views

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderSystemicDupModal() {
	deliv := sh.state.Delivery
	if deliv == nil {
		return
	}
	ui.Dialog(deliv.SystemicDupOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(600), s.MaxWidth(700), s.MaxHeight(500), s.Padding(14), s.Gap(10))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconSearch).Style(s.Width(14), s.Height(14), s.TextColor(Semantic.Accent))
				ui.Text("L2 体系建议查重（只读 gh）").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			})
			iconButton(iconClose, "关闭查重弹窗", func() {
				deliv.SystemicDupOpen.Set(false)
			})
		})

		ui.Dynamic(func() {
			busy := deliv.SystemicDupBusy.Get()
			query := deliv.SystemicDupQuery.Get()
			avail := deliv.SystemicDupAvailable.Get()
			note := deliv.SystemicDupNote.Get()
			errMsg := deliv.SystemicDupError.Get()
			hits := deliv.SystemicDupHits.Get()

			if query != "" {
				ui.Text("脱敏关键词："+query).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
			if busy {
				ui.Text("正在执行只读 gh issue list 查重…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				return
			}
			if errMsg != "" {
				ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
			}
			if note != "" {
				ui.Text(note).Style(s.FontSize(11), s.TextColor(Semantic.WarningText))
			}
			if avail && len(hits) == 0 {
				ui.Text("未发现相似开放 Issue，可复制脱敏草稿后人工提交。").Style(s.FontSize(12), s.TextColor(Semantic.Success))
			}
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					for _, hit := range hits {
						h := hit
						ui.Row().Style(
							s.Width(s.Fill), s.Padding(8, 10), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween),
							s.Radius(8), s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
						).Children(func() {
							ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
								ui.Text(fmt.Sprintf("#%d · %s", h.Number, h.Title)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(2))
								if h.URL != "" {
									ui.Text(h.URL).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
								}
							})
							if h.URL != "" && sh.actions.OnCopyText != nil {
								ui.Button("复制链接").Label(fmt.Sprintf("复制 Issue 链接:%d", h.Number)).OnClick(func() {
									sh.actions.OnCopyText(h.URL, fmt.Sprintf("已复制 Issue #%d 链接", h.Number))
								}).Style(s.Padding(3, 8), s.FontSize(10), s.Radius(5))
							}
						})
					}
				})
			})
		})
	})
}
