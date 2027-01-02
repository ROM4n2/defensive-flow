package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// RenderSideChatTab 渲染右侧独立 BTW 只读旁聊面板（隔离草稿/流式/引用/无嵌套旁聊）。
func RenderSideChatTab(sessionID string, st *SideChatState, actions SideChatActions) {
	if st == nil {
		return
	}
	doSend := func() {
		if sessionID == "" || actions.OnSendSide == nil || st.SideSending.Peek()[sessionID] {
			return
		}
		trimmed := strings.TrimSpace(st.DraftSide.Peek())
		quotes := st.SideQuotes.Peek()[sessionID]
		if trimmed == "" && len(quotes) == 0 {
			return
		}
		st.DraftSide.Set("")
		st.ClearQuotes(sessionID)
		actions.OnSendSide(sessionID, trimmed, quotes, st.SideProfile.Peek())
	}

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// 顶部标题与只读隔离提示。
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(4), stylePanelHeader).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Badge("只读旁聊").Style(
						s.Background(Semantic.AccentSoft),
						s.TextColor(Semantic.Accent),
						s.BorderWidth(1),
						s.BorderColor(Semantic.AccentBorder),
					)
					ui.Text("独立上下文").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Dynamic(func() {
					sending := st.SideSending.Get()[sessionID]
					hasMsgs := len(st.SideMessages.Get()[sessionID]) > 0
					hasQuotes := len(st.SideQuotes.Get()[sessionID]) > 0
					ui.Button("清空").
						Label("清空旁聊").
						Disabled(sessionID == "" || sending || (!hasMsgs && !hasQuotes)).
						OnClick(func() {
							if actions.OnResetSide != nil {
								actions.OnResetSide(sessionID)
							} else {
								st.ResetSession(sessionID)
							}
						}).
						Style(s.Padding(2, 8), s.FontSize(11), s.Radius(6), styleRowHover, s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				})
			})
			ui.Text("不写入主会话、不可改文件或派支流；入口支持 /btw、消息「旁聊」与 Ctrl+Alt+S。").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})

		// 消息时间线与流式输出区。
		ui.ScrollView().TrackScroll(st.SideScroll).Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(10)).Children(func() {
				ui.Dynamic(func() {
					msgs := st.SideMessages.Get()[sessionID]
					opt := st.SideOptimistic.Get()[sessionID]
					stream, hasStream := st.SideStream.Get()[sessionID]
					if len(msgs) == 0 && opt == "" && (!hasStream || stream.Done) {
						ui.Column().Style(s.Width(s.Fill), s.Padding(20, 12), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Text("随时在旁聊中追问").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							ui.Text("首轮自动只读注入主会话最近 10 条摘要，不打断主河道。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						})
						return
					}
					for _, m := range msgs {
						renderSideChatMessage(sessionID, st, m, actions)
					}
				})

				ui.Dynamic(func() {
					opt := st.SideOptimistic.Get()[sessionID]
					if opt == "" {
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Align(s.End)).Children(func() {
						ui.Box().Style(
							s.MaxWidth(320), s.Padding(8, 11), s.Radius(10),
							s.Background(Semantic.UserBubbleBg), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder),
						).Children(func() {
							ui.Text(opt).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
						})
					})
				})

				ui.DynamicOn(func() string {
					ls, ok := st.SideStream.Get()[sessionID]
					if !ok || ls.Done {
						return ""
					}
					if ls.MessageID == "" {
						return "pending"
					}
					return ls.MessageID
				}, func(msgID string) {
					if msgID == "" {
						return
					}
					getStream := func() controller.LaneStreamState { return st.SideStream.Get()[sessionID] }
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(4)).Children(func() {
						ui.Badge("旁聊回复中…").Style(
							s.Background(Semantic.AccentSoft),
							s.TextColor(Semantic.Accent),
							s.BorderWidth(1),
							s.BorderColor(Semantic.AccentBorder),
						)
						ui.Box().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(10), s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder)).Children(func() {
							markdown.Stream(
								func() string { return getStream().Text },
								func() bool { return false },
								&st.SideMDOptions,
							)
						})
					})
				})

				ui.Dynamic(func() {
					if errMsg := st.SideError.Get()[sessionID]; errMsg != "" {
						ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Background(Semantic.DangerSoft), s.BorderWidth(1), s.BorderColor(Semantic.DangerBorder)).Children(func() {
							ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
						})
					}
				})
			})
		})

		// 独立引用胶囊区（点击/悬停展开 Popover 预览）与独立输入框（不共享 DraftMain/CompletionIdx）。
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(6), s.Background(Semantic.HeaderBg), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			renderSideChatQuoteStrip(sessionID, st)
			ta := ui.TextArea(st.DraftSide)
			ta.Lines(2, 5).
				Placeholder("在只读旁聊中追问（Enter 发送，Shift+Enter 换行）…").
				OnTextKey(func(k ui.TextKey) bool {
					if ta.Composing() {
						return false
					}
					if k.Key == ui.KeyEnter && k.Mods&ui.Shift == 0 {
						doSend()
						return true
					}
					return false
				}).
				Label("旁聊输入框").
				AutoFocus().
				Style(s.Width(s.Fill))

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Text("只读 · 禁写/禁支流").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				ui.Dynamic(func() {
					if st.SideSending.Get()[sessionID] {
						ui.Button("中止").
							Label("中止旁聊").
							OnClick(func() {
								if actions.OnCancelSide != nil {
									actions.OnCancelSide(sessionID)
								}
							}).
							Style(styleSoftDangerBtn, s.Padding(4, 12), s.FontSize(11))
						return
					}
					ui.Button("发送").
						Label("发送旁聊").
						Disabled(sessionID == "").
						OnClick(doSend).
						Style(stylePrimaryBtn, s.Padding(4, 12), s.FontSize(11))
				})
			})
		})
	})
}

func renderSideChatMessage(sessionID string, st *SideChatState, m app.SideChatMessage, actions SideChatActions) {
	isUser := m.Sender == "user"
	align := s.Start
	bg := Semantic.CardBg
	border := s.Palette.Border
	if isUser {
		align = s.End
		bg = Semantic.UserBubbleBg
		border = Semantic.AccentBorder
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(align), s.Gap(4)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			lbl := m.ProfileID
			if isUser {
				lbl = "你"
			} else if lbl == "" {
				lbl = "旁聊"
			}
			ui.Badge(lbl).Style(s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			if len(m.UnexpectedDirtyFiles) > 0 {
				ui.Badge(fmt.Sprintf("只读告警：工作树改动 %d", len(m.UnexpectedDirtyFiles))).Style(
					s.Background(Semantic.WarningSoft),
					s.TextColor(Semantic.WarningText),
					s.BorderWidth(1),
					s.BorderColor(Semantic.WarningBorder),
				)
			}
			if !isUser && m.Content != "" && actions.OnCopySideText != nil {
				ui.Button("复制").
					Label("复制旁聊回复:"+m.ID).
					OnClick(func() { actions.OnCopySideText(m.Content, "已复制旁聊回复") }).
					Style(s.Padding(2, 6), s.FontSize(10), s.Radius(5), styleRowHover)
			}
			if !isUser && m.Status == "completed" && strings.TrimSpace(m.Content) != "" && actions.OnBringBack != nil {
				ui.Dynamic(func() {
					if st.SideSending.Get()[sessionID] {
						return
					}
					ui.Button("回填主输入框").
						Label("回填主输入框:"+m.ID).
						Tooltip("以引用块追加至主输入框，不覆盖现有草稿、不自动发送").
						OnClick(func() { actions.OnBringBack(m) }).
						Style(styleSoftAccentBtn, s.Padding(2, 8), s.FontSize(10))
				})
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(9, 12), s.Gap(6), s.Radius(10), s.Background(bg), s.BorderWidth(1), s.BorderColor(border)).Children(func() {
			if isUser {
				ui.Text(m.Content).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
				return
			}
			if m.Content != "" {
				markdown.View(m.Content, &st.SideMDOptions)
			} else if m.Error != "" {
				ui.Text(m.Error).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
			}
		})
	})
}

func renderSideChatQuoteStrip(sessionID string, st *SideChatState) {
	ui.Dynamic(func() {
		quotes := st.SideQuotes.Get()[sessionID]
		if len(quotes) == 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
			for _, q := range quotes {
				key := sessionID + ":" + q.ID
				openSig := st.QuotePopoverSignal(key)
				label := q.Label
				if label == "" {
					label = q.Path
				}
				if label == "" {
					label = "引用片段"
				}
				ui.Row().Style(
					s.Gap(4), s.Align(s.Center), s.Padding(2, 6), s.Radius(6),
					s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				).Children(func() {
					anchor := ui.ButtonBase().
						Label("预览旁聊引用:"+q.ID).
						OnClick(func() { openSig.Set(!openSig.Peek()) }).
						Style(s.Cursor(s.CursorPointer)).
						Children(func() {
							ui.Text(label).Style(s.FontSize(10), s.TextColor(s.Palette.Text), s.MaxLines(1))
						})
					ui.Popover(anchor, openSig, func(panel ui.Element) {
						panel.Style(styleModalPanel, s.Padding(10), s.MaxWidth(320))
						ui.Column().Style(s.Gap(6)).Children(func() {
							ui.Text(label).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							if q.Path != "" {
								ui.Text(q.Path).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
							}
							snippet := q.Snippet
							if snippet == "" {
								snippet = "（无正文片段）"
							}
							ui.Text(snippet).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.Text))
						})
					}, ui.Placement{Side: ui.SideTop})
					ui.ButtonBase().
						Label("移除旁聊引用:"+q.ID).
						OnClick(func() { st.RemoveQuote(sessionID, q.ID) }).
						Style(s.Cursor(s.CursorPointer)).
						Children(func() {
							ui.Icon(iconClose).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted))
						})
				})
			}
		})
	})
}
