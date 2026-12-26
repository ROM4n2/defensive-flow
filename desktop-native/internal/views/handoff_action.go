package views

import (
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderTributaryHandoffButton(sessionID, tribID, currentWorker string) {
	deliv := sh.state.Delivery
	busy := deliv.HandoffBusy.Get()
	ui.Button("交接").
		Label("支流交接:"+tribID).
		Disabled(busy).
		OnClick(func() {
			deliv.HandoffMenuSessionID.Set(sessionID)
			deliv.HandoffMenuTribID.Set(tribID)
			deliv.HandoffMenuWorker.Set(currentWorker)
			deliv.HandoffMenuOpen.Set(true)
			if sh.actions.OnListHandoffs != nil {
				sh.actions.OnListHandoffs(sessionID, tribID)
			}
		}).Style(s.Padding(3, 8), s.FontSize(11))
}

func (sh *WorkbenchShell) renderHandoffMenuDialog() {
	deliv := sh.state.Delivery
	ui.Dialog(deliv.HandoffMenuOpen, func(panel ui.Element) {
		panel.Style(s.Width(480), s.MaxWidth(560), s.Padding(14), s.Gap(10), s.Radius(10), s.Background(s.Palette.Surface))
		ui.Dynamic(func() {
			sid := deliv.HandoffMenuSessionID.Get()
			tid := deliv.HandoffMenuTribID.Get()
			curWorker := deliv.HandoffMenuWorker.Get()
			_, builderIDs := splitAgentRoleIDs(sh.state.Agents.Get())
			defaultTarget := ""
			for _, id := range builderIDs {
				if id != "" && id != curWorker {
					defaultTarget = id
					break
				}
			}

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Text("跨 Agent 交接信封").Style(s.FontSize(14), s.FontWeight(s.Bold))
				ui.Button("×").Label("关闭交接菜单").OnClick(func() {
					deliv.HandoffMenuOpen.Set(false)
				}).Style(s.Padding(2, 8))
			})

			ui.Button("导出并预览换执行器交接").OnClick(func() {
				deliv.HandoffMenuOpen.Set(false)
				if sh.actions.OnExportAndPreviewHandoff != nil {
					sh.actions.OnExportAndPreviewHandoff(sid, tid, defaultTarget)
				}
			}).Style(s.Width(s.Fill), s.Padding(6, 10), s.Background(jadeBgSoft), s.TextColor(jadeColor))

			ui.Button("导入离线信封 JSON 预览…").OnClick(func() {
				deliv.HandoffMenuOpen.Set(false)
				if sh.actions.OnImportOfflineHandoff != nil {
					sh.actions.OnImportOfflineHandoff(sid, tid)
				}
			}).Style(s.Width(s.Fill), s.Padding(6, 10))

			ui.Text("最近交接信封").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			if deliv.HandoffLoadingList.Get() {
				ui.Text("加载中…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				return
			}
			envs := deliv.HandoffEnvelopes.Get()
			if len(envs) == 0 {
				ui.Text("暂无交接记录").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				return
			}

			accByID := make(map[string]workflow.HandoffAcceptance)
			if ledger := deliv.HandoffLedger.Get(); ledger != nil {
				for _, acc := range ledger.Acceptances {
					accByID[acc.HandoffID] = acc
				}
			}

			shown := 0
			for i := len(envs) - 1; i >= 0 && shown < 6; i-- {
				env := envs[i]
				shown++
				acc, accepted := accByID[env.HandoffID]
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(6, 8), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6),
					s.Radius(6), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(2), s.Cursor(s.CursorPointer)).
						OnClick(func() {
							deliv.HandoffMenuOpen.Set(false)
							if sh.actions.OnPreviewHandoffByID != nil {
								sh.actions.OnPreviewHandoffByID(sid, tid, env.HandoffID)
							}
						}).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text(env.HandoffID).Style(s.FontSize(11), s.FontWeight(s.Semibold))
							ui.Badge(string(env.Kind))
							if accepted {
								if acc.Revoked {
									ui.Badge("已撤销").Style(s.Background(dangerSoft))
								} else {
									ui.Badge("已接纳").Style(s.Background(jadeBgSoft))
								}
							}
						})
						ui.Text(env.Goal).Style(s.FontSize(11), s.MaxLines(1), s.TextColor(s.Palette.TextMuted))
					})
					if accepted && !acc.Revoked && sh.actions.OnRevokeHandoff != nil {
						ui.Button("撤销").
							Label("撤销交接:"+env.HandoffID).
							Disabled(deliv.HandoffBusy.Get()).
							OnClick(func() {
								sh.actions.OnRevokeHandoff(sid, tid, env.HandoffID)
							}).Style(s.Padding(2, 6), s.FontSize(10))
					}
				})
			}
		})
	})
}
