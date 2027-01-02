package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderSessionSearchModal() {
	nav := sh.state.Nav
	if nav == nil {
		return
	}

	dispatchJump := func(hit app.SessionSearchHit) {
		nav.SessionSearchOpen.Set(false)
		if sh.actions.OnJumpSearchHit != nil {
			sh.actions.OnJumpSearchHit(hit)
		}
	}

	var searchInit bool
	triggerSearch := func() {
		if !nav.SessionSearchOpen.Peek() || sh.actions.OnSearchSessions == nil {
			return
		}
		nav.SessionSearchSelected.Set(0)
		sh.actions.OnSearchSessions(nav.SessionSearchQuery.Peek(), nav.SessionSearchRepoOnly.Peek())
	}
	ui.Watch(func() string {
		if nav.SessionSearchRepoOnly.Get() {
			return "1|" + nav.SessionSearchQuery.Get()
		}
		return "0|" + nav.SessionSearchQuery.Get()
	}, func(_, _ string) {
		if !searchInit {
			searchInit = true
			return
		}
		triggerSearch()
	})

	ui.Dialog(nav.SessionSearchOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(680), s.MaxWidth(780), s.MaxHeight(560), s.Padding(14), s.Gap(10))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconSearch).Style(s.Width(14), s.Height(14), s.TextColor(Semantic.Accent))
				ui.Text("跨会话全文搜索").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyF)).Style(styleKeycap)
				iconButton(iconClose, "关闭跨会话搜索", func() {
					nav.SessionSearchOpen.Set(false)
				})
			})
		})

		ui.Row().Style(
			s.Width(s.Fill), s.Padding(4, 10), s.Gap(8), s.Align(s.Center),
			s.Radius(8), s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Icon(iconSearch).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(nav.SessionSearchQuery).
				Placeholder("搜索全部对话与支流正文、摘要、错误或工具记录…").
				Label("跨会话搜索框").
				AutoFocus().
				OnKey(func(k ui.KeyEvent) bool {
					curHits := nav.SessionSearchHits.Peek()
					switch k.Key {
					case ui.KeyEscape:
						nav.SessionSearchOpen.Set(false)
						return true
					case ui.KeyDown:
						if len(curHits) > 0 {
							nav.SessionSearchSelected.Set((nav.SessionSearchSelected.Peek() + 1) % len(curHits))
						}
						return true
					case ui.KeyUp:
						if len(curHits) > 0 {
							nav.SessionSearchSelected.Set((nav.SessionSearchSelected.Peek() - 1 + len(curHits)) % len(curHits))
						}
						return true
					case ui.KeyEnter:
						if len(curHits) > 0 {
							idx := nav.SessionSearchSelected.Peek()
							if idx < 0 || idx >= len(curHits) {
								idx = 0
							}
							dispatchJump(curHits[idx])
						}
						return true
					default:
						return false
					}
				}).
				Style(s.Grow(1))
		})

		ui.Dynamic(func() {
			repoOnly := nav.SessionSearchRepoOnly.Get()
			busy := nav.SessionSearchBusy.Get()
			hits := nav.SessionSearchHits.Get()
			errMsg := nav.SessionSearchError.Get()
			scanned := nav.SessionSearchScanned.Get()
			q := strings.TrimSpace(nav.SessionSearchQuery.Get())

			allStyle := s.Of(s.Padding(3, 9), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			curStyle := allStyle
			activeScope := s.Of(s.Padding(3, 9), s.FontSize(11), s.Radius(6), s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder))
			if repoOnly {
				curStyle = activeScope
			} else {
				allStyle = activeScope
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Button("全部项目").Label("搜索全部项目").OnClick(func() {
						nav.SessionSearchRepoOnly.Set(false)
					}).Style(allStyle)
					ui.Button("仅当前项目").Label("仅搜索当前项目").OnClick(func() {
						nav.SessionSearchRepoOnly.Set(true)
					}).Style(curStyle)
				})
				meta := ""
				if busy {
					meta = "正在检索…"
				} else if len(hits) > 0 {
					meta = fmt.Sprintf("命中 %d 条 · 扫描 %d 个会话", len(hits), scanned)
				} else if q != "" {
					meta = fmt.Sprintf("无匹配结果 · 扫描 %d 个会话", scanned)
				}
				if meta != "" {
					ui.Text(meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
			if errMsg != "" {
				ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
			}
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				busy := nav.SessionSearchBusy.Get()
				hits := nav.SessionSearchHits.Get()
				selIdx := nav.SessionSearchSelected.Get()
				q := strings.TrimSpace(nav.SessionSearchQuery.Get())
				if selIdx < 0 || selIdx >= len(hits) {
					selIdx = 0
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					if q == "" {
						ui.Text("输入关键词检索历史对话与支流（摘要自动脱敏宿主机路径与常见密钥）。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(12, 4))
						return
					}
					if len(hits) == 0 && !busy {
						ui.Text("未找到匹配的对话记录").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(12, 4))
						return
					}
					for i, h := range hits {
						hit := h
						rowStyle := s.Of(styleRowHover, s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer))
						if i == selIdx {
							rowStyle = s.Of(s.Width(s.Fill), s.Padding(8, 10), s.Radius(8), s.Background(Semantic.AccentSoft), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder), s.Cursor(s.CursorPointer))
						}
						laneBadge := "主河道"
						if hit.LaneID != "" && hit.LaneID != "main" {
							laneBadge = "支流: " + hit.LaneTitle
						}
						ui.ButtonBase().
							Label("搜索命中:" + hit.SessionID + ":" + hit.MessageID).
							OnClick(func() { dispatchJump(hit) }).
							Style(rowStyle).
							Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Start)).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
										ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1)).Children(func() {
											if hit.RepoName != "" {
												ui.Badge(hit.RepoName).Style(s.Background(Semantic.CardBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
											}
											ui.Text(hit.SessionTitle).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1))
											ui.Badge(laneBadge).Style(s.Background(Semantic.CardBg), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
										})
										ui.Text(fmt.Sprintf("%d 处", hit.MatchCount)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
									})
									if hit.Snippet != "" {
										ui.Text(hit.Snippet).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
									}
								})
							})
					}
				})
			})
		})
	})
}
