package views

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderACPSessionsModal() {
	nav := sh.state.Nav
	if nav == nil {
		return
	}

	ui.Dialog(nav.ACPSessionsOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(640), s.MaxWidth(720), s.MaxHeight(540), s.Padding(14), s.Gap(10))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconGitBranch).Style(s.Width(14), s.Height(14), s.TextColor(Semantic.Accent))
				ui.Text("挂载已有 ACP 原生会话").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Button("刷新").Label("刷新 ACP 会话列表").OnClick(func() {
					if sh.actions.OnRefreshACPSessions != nil {
						sh.actions.OnRefreshACPSessions()
					}
				}).Style(s.Padding(3, 9), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				iconButton(iconClose, "关闭 ACP 会话挂载弹窗", func() {
					nav.ACPSessionsOpen.Set(false)
				})
			})
		})

		ui.Row().Style(
			s.Width(s.Fill), s.Padding(4, 10), s.Gap(8), s.Align(s.Center),
			s.Radius(8), s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.TextInput(nav.ACPSessionsManualID).
				Placeholder("或直接粘贴远端 ACP 会话 ID 按回车挂载…").
				OnSubmit(func() {
					id := strings.TrimSpace(nav.ACPSessionsManualID.Peek())
					if id != "" && sh.actions.OnAttachACPSession != nil {
						nav.ACPSessionsOpen.Set(false)
						sh.actions.OnAttachACPSession(id, "")
					}
				}).
				Label("手动输入 ACP 会话 ID").
				Style(s.Grow(1))
			ui.Button("挂载").Label("挂载手动 ACP 会话").OnClick(func() {
				id := strings.TrimSpace(nav.ACPSessionsManualID.Peek())
				if id != "" && sh.actions.OnAttachACPSession != nil {
					nav.ACPSessionsOpen.Set(false)
					sh.actions.OnAttachACPSession(id, "")
				}
			}).Style(styleSoftAccentBtn, s.Padding(4, 10), s.FontSize(11))
		})

		ui.Dynamic(func() {
			profID := nav.ACPSessionsProfileID.Get()
			busy := nav.ACPSessionsBusy.Get()
			supported := nav.ACPSessionsSupported.Get()
			note := nav.ACPSessionsNote.Get()
			errMsg := nav.ACPSessionsError.Get()
			list := nav.ACPSessionsList.Get()

			meta := ""
			if profID != "" {
				meta = "Agent: " + profID
			}
			if busy {
				meta = strings.TrimSpace(meta + " · 正在查询…")
			} else if supported && len(list) > 0 {
				meta = strings.TrimSpace(meta + fmt.Sprintf(" · 共 %d 条", len(list)))
			}
			if meta != "" {
				ui.Text(meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
			if note != "" {
				ui.Text(note).Style(s.FontSize(11), s.TextColor(Semantic.WarningText))
			}
			if errMsg != "" {
				ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
			}
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				busy := nav.ACPSessionsBusy.Get()
				supported := nav.ACPSessionsSupported.Get()
				list := nav.ACPSessionsList.Get()
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					if busy {
						ui.Text("正在连接 ACP Agent 获取会话列表…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(12, 4))
						return
					}
					if !supported {
						ui.Text("当前 Agent 不支持 session/list；仍可在上方手动粘贴已知会话 ID 进行挂载。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(12, 4))
						return
					}
					if len(list) == 0 {
						ui.Text("未发现当前仓库下的已有远端 ACP 会话。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(12, 4))
						return
					}
					for _, item := range list {
						sess := item
						title := sess.Title
						if title == "" {
							title = sess.SessionID
						}
						ui.ButtonBase().
							Label("挂载远端会话:" + sess.SessionID).
							OnClick(func() {
								nav.ACPSessionsOpen.Set(false)
								if sh.actions.OnAttachACPSession != nil {
									sh.actions.OnAttachACPSession(sess.SessionID, sess.Title)
								}
							}).
							Style(styleRowHover, s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer)).
							Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.Gap(3), s.Align(s.Start)).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
										ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1))
										if sess.UpdatedAt != "" {
											ui.Text(sess.UpdatedAt).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
										}
									})
									ui.Text(sess.SessionID).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
								})
							})
					}
				})
			})
		})
	})
}
