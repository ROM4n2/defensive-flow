package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderAcceptanceDrawer() {
	deliv := sh.state.Delivery

	ui.Dialog(deliv.AcceptanceOpen, func(panel ui.Element) {
		panel.Style(
			s.Width(820),
			s.MaxWidth(1040),
			s.MaxHeight(720),
			s.Padding(14),
			s.Gap(10),
			s.Radius(10),
			s.Background(s.Palette.Surface),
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
					ui.Text(header).Style(s.FontSize(15), s.FontWeight(s.Bold))
					if view != nil && view.Summary != "" {
						bg := s.Palette.Background
						if view.AllRequiredPassed {
							bg = jadeBgSoft
						} else if view.HasEvidence {
							bg = amberBgSoft
						}
						ui.Badge(view.Summary).Style(s.Background(bg))
					}
				})
				ui.Button("×").
					Label("关闭验收证据").
					Disabled(busy != "").
					OnClick(func() { deliv.AcceptanceOpen.Set(false) }).
					Style(s.Padding(2, 8))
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
				}).Style(s.Padding(3, 10), s.FontSize(11))

				vl := "独立检出核验"
				if busy == "verify" {
					vl = "核验中…"
				}
				ui.Button(vl).Disabled(busy != "" || view == nil || !view.HasSpec).OnClick(func() {
					if sh.actions.OnVerifyAcceptance != nil {
						sh.actions.OnVerifyAcceptance(sid, tid)
					}
				}).Style(s.Padding(3, 10), s.FontSize(11), s.Background(jadeBgSoft), s.TextColor(jadeColor))
			})

			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					if errMsg != "" {
						ui.Text(errMsg).Style(s.FontSize(12), s.Padding(6, 8), s.Radius(6), s.Background(dangerSoft), s.TextColor(s.Palette.Danger))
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
