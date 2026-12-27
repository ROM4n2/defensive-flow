package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderAcceptanceDrawer() {
	deliv := sh.state.Delivery

	ui.Dialog(deliv.AcceptanceOpen, func(panel ui.Element) {
		panel.Style(
			styleModalPanel,
			s.Width(820),
			s.MaxWidth(1040),
			s.MaxHeight(720),
			s.Padding(16),
			s.Gap(10),
		)

		ui.Dynamic(func() {
			sid := deliv.AcceptanceSessionID.Get()
			tid := deliv.AcceptanceTribID.Get()
			title := deliv.AcceptanceTitle.Get()
			view := deliv.AcceptanceView.Get()
			loading := deliv.AcceptanceLoading.Get()
			busy := deliv.AcceptanceBusy.Get()
			errMsg := deliv.AcceptanceError.Get()
			logView := deliv.AcceptanceLog.Get()

			header := "验收证据"
			if title != "" {
				header = "验收证据 · " + title
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(header).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
					if view != nil && view.Summary != "" {
						bg, fg := Semantic.SubtleBg, s.Palette.TextMuted
						if view.AllRequiredPassed {
							bg, fg = Semantic.SuccessSoft, Semantic.Success
						} else if view.HasEvidence {
							bg, fg = Semantic.WarningSoft, Semantic.WarningText
						}
						ui.Badge(view.Summary).Style(s.Background(bg), s.TextColor(fg))
					}
				})
				iconButton(iconClose, "关闭验收证据", func() {
					deliv.AcceptanceOpen.Set(false)
				}).Disabled(busy != "")
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				rl := "刷新"
				if loading {
					rl = "刷新中…"
				}
				ui.Button(rl).Disabled(loading || busy != "").OnClick(func() {
					if sh.actions.OnRefreshAcceptance != nil {
						sh.actions.OnRefreshAcceptance(sid, tid, deliv.AcceptanceSpecVersion.Peek())
					}
				}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))

				vl := "独立检出核验"
				if busy == "verify" {
					vl = "核验中…"
				}
				ui.Button(vl).Disabled(busy != "" || view == nil || !view.HasSpec).OnClick(func() {
					if sh.actions.OnVerifyAcceptance != nil {
						sh.actions.OnVerifyAcceptance(sid, tid)
					}
				}).Style(styleSoftAccentBtn, s.Padding(4, 10), s.FontSize(11))
			})

			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					if errMsg != "" {
						ui.Text(errMsg).Style(
							s.FontSize(12), s.Padding(8, 10), s.Radius(6),
							s.Background(Semantic.DangerSoft), s.TextColor(Semantic.Danger),
							s.BorderWidth(1), s.BorderColor(Semantic.DangerBorder),
						)
					}
					if loading && view == nil {
						ui.Text("正在读取验收规约与证据…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					} else if view != nil {
						sh.renderAcceptanceSpecCard(sid, tid, *view)
					}
					if logView != nil {
						sh.renderAcceptanceLogPanelView(*logView)
					}
				})
			})
		})
	})

	// 核验或人工确认提交期间锁定 Dialog，防止 Escape 或外部点击意外关闭。
	ui.Watch(deliv.AcceptanceOpen.Get, func(on, _ bool) {
		if !on && deliv.AcceptanceBusy.Peek() != "" {
			deliv.AcceptanceOpen.Set(true)
		}
	})
}
