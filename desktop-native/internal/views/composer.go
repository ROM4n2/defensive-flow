package views

import (
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderComposer(sessionID, activeLane string) {
	isMain := activeLane == "main"
	mode := "main"
	draftSig := sh.state.DraftMain
	placeholder := "输入消息，或输入 / 呼出指令、@ 引用支流…"
	inputLabel := "协调者输入框"
	laneKey := sessionID + ":" + activeLane
	if !isMain {
		mode = "tributary"
		draftSig = sh.state.DraftTrib
		placeholder = "直接向当前支流 Worker 追问或纠偏…"
		inputLabel = "支流输入框"
	}

	openBranchDrawer := func() {
		if !isMain {
			sh.selectLane("main")
		}
		sh.state.ShowBranchDrawer.Set(true)
	}

	applyCompletion := func(item controller.CompletionItem) {
		sh.state.CompletionDismissed.Set(false)
		sh.state.CompletionIdx.Set(0)
		if item.Command != "" {
			nextDraft, isBuiltin := controller.ApplySlashCompletion(draftSig.Peek(), item)
			if isBuiltin {
				switch item.ID {
				case "branch":
					draftSig.Set("")
					openBranchDrawer()
				case "verify":
					draftSig.Set("")
					sh.triggerVerify(activeLane)
				case "clear":
					draftSig.Set("")
				}
				return
			}
			draftSig.Set(nextDraft)
			sh.state.CompletionDismissed.Set(true)
			return
		}
		if item.FilePath != "" {
			draftSig.Set(controller.ApplyFileMentionCompletion(draftSig.Peek(), item.FilePath))
			return
		}
		draftSig.Set(controller.ApplyMentionCompletion(draftSig.Peek(), item.TributaryID))
	}

	doSend := func() {
		trimmed := strings.TrimSpace(draftSig.Peek())
		if trimmed == "" {
			return
		}
		if isMain && sh.state.MainSending.Peek()[sessionID] {
			return
		}
		if !isMain && sh.state.TribSending.Peek()[laneKey] {
			return
		}
		if trimmed == "/branch" {
			draftSig.Set("")
			openBranchDrawer()
			return
		}
		if trimmed == "/verify" {
			draftSig.Set("")
			sh.triggerVerify(activeLane)
			return
		}
		if trimmed == "/clear" {
			draftSig.Set("")
			return
		}
		draftSig.Set("")
		sh.state.Delivery.ClearQuotes(laneKey)
		if isMain {
			override := ""
			sessionProfile := ""
			if sv := sh.state.ActiveSession.Peek(); sv != nil {
				sessionProfile = sv.Session.ProfileID
			}
			if sel := sh.state.SelectedProfile.Peek(); sel != "" && sel != sessionProfile {
				override = sel
			}
			if sh.actions.OnSendMain != nil {
				sh.actions.OnSendMain(trimmed, override)
			}
			return
		}
		if sh.actions.OnSendTrib != nil {
			sh.actions.OnSendTrib(activeLane, trimmed)
		}
	}

	ui.Box().Style(s.Width(s.Fill), s.Padding(8, 16, 12, 16)).Children(func() {
		ui.Column().Style(
			styleComposerDock,
			s.Width(s.Fill),
			s.Padding(10, 12),
			s.Gap(8),
		).Children(func() {
			if isMain {
				sh.renderBranchDrawerSlot(sessionID)
			}
			sh.renderQuoteChips(sessionID, activeLane)
			sh.renderComposerCompletion(sessionID, mode, draftSig, applyCompletion)

			// 输入框（严格检查 ta.Composing() 保护中文 IME 组合态）；支持展开大输入区（Ctrl+Enter 发送）。
			ui.DynamicOn(sh.state.UX.ComposerExpanded.Get, func(expanded bool) {
				minLines, maxLines := 2, 6
				if expanded {
					minLines, maxLines = 6, 14
				}
				ta := ui.TextArea(draftSig)
				ta.Lines(minLines, maxLines).
					Placeholder(placeholder).
					OnChange(func() {
						sh.state.CompletionDismissed.Set(false)
						sh.state.CompletionIdx.Set(0)
						if q, ok := controller.ExtractMentionQuery(draftSig.Peek()); ok && sh.actions.OnMentionFileSearch != nil {
							sh.actions.OnMentionFileSearch(q)
						}
					}).
					OnTextKey(func(k ui.TextKey) bool {
						if ta.Composing() {
							return false
						}
						if !sh.state.CompletionDismissed.Peek() {
							if menu := controller.ResolveCompletionWithFiles(mode, draftSig.Peek(), sh.currentTributariesPeek(sessionID), sh.state.UX.MentionFiles.Peek(), sh.state.Controls.Snapshot.Peek().Commands...); menu != nil && len(menu.Items) > 0 {
								n := len(menu.Items)
								switch k.Key {
								case ui.KeyDown:
									sh.state.CompletionIdx.Set((sh.state.CompletionIdx.Peek() + 1) % n)
									return true
								case ui.KeyUp:
									sh.state.CompletionIdx.Set((sh.state.CompletionIdx.Peek() - 1 + n) % n)
									return true
								case ui.KeyEscape:
									sh.state.CompletionDismissed.Set(true)
									return true
								case ui.KeyTab:
									applyCompletion(menu.Items[sh.state.CompletionIdx.Peek()%n])
									return true
								case ui.KeyEnter:
									if k.Mods&ui.Shift == 0 && !expanded {
										applyCompletion(menu.Items[sh.state.CompletionIdx.Peek()%n])
										return true
									}
								}
							}
						}
						if expanded {
							if k.Key == ui.KeyEnter && k.Mods&ui.Cmd != 0 {
								doSend()
								return true
							}
							return false
						}
						if k.Key == ui.KeyEnter && k.Mods&ui.Shift == 0 {
							doSend()
							return true
						}
						return false
					}).
					Label(inputLabel).
					Style(s.Width(s.Fill))
			})

			// 底部工具行：未连接原生控制时保持单行紧凑；连接/加载中拆为「配置行 + 用量/操作行」防裁切。
			renderProfile := func() {
				if !isMain {
					return
				}
				ui.Dynamic(func() {
					coordIDs, _ := splitAgentRoleIDs(sh.state.Agents.Get())
					sessionProfile := ""
					if sv := sh.state.ActiveSession.Get(); sv != nil && sv.Session.ID == sessionID {
						sessionProfile = sv.Session.ProfileID
					}
					coordOpts := slices.Clone(coordIDs)
					if sessionProfile != "" && !slices.Contains(coordOpts, sessionProfile) {
						coordOpts = append(coordOpts, sessionProfile)
					}
					if len(coordOpts) == 0 {
						return
					}
					sending := sh.state.MainSending.Get()[sessionID]
					ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						ui.Text("协调者").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
						ui.Select(sh.state.SelectedProfile, coordOpts).Disabled(sending).Label("协调者模型")
					})
				})
			}
			renderActionButtons := func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Dynamic(func() {
						expanded := sh.state.UX.ComposerExpanded.Get()
						svg := iconMaximize
						tip := "展开大输入框（Ctrl+Enter 发送）"
						if expanded {
							svg = iconRestore
							tip = "收起输入框（Enter 发送）"
						}
						iconButton(svg, "切换大输入框", func() {
							sh.state.UX.ComposerExpanded.Set(!sh.state.UX.ComposerExpanded.Peek())
						}, s.TextColor(s.Palette.TextMuted)).Tooltip(tip)
					})
					sh.renderComposerVoiceControl()
					if isMain {
						ui.ButtonBase().
							Label("开启新支流").
							OnClick(func() {
								sh.state.ShowBranchDrawer.Set(!sh.state.ShowBranchDrawer.Peek())
							}).
							Style(
								styleRowHover, s.Padding(4, 10), s.Gap(5), s.Align(s.Center), s.NoShrink(true),
								s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
							).
							Children(func() {
								ui.Icon(iconGitBranch).Style(s.Width(12), s.Height(12), s.TextColor(Semantic.Accent), s.NoShrink(true))
								ui.Text("开启新支流").Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.MaxLines(1), s.NoShrink(true))
							})
					}
					ui.Dynamic(func() {
						sending := sh.state.MainSending.Get()[sessionID]
						if !isMain {
							sending = sh.state.TribSending.Get()[laneKey]
						}
						if sending {
							ui.ButtonBase().
								Label("中止").
								OnClick(func() {
									if isMain && sh.actions.OnCancelMain != nil {
										sh.actions.OnCancelMain()
									} else if !isMain && sh.actions.OnCancelTrib != nil {
										sh.actions.OnCancelTrib(activeLane)
									}
								}).
								Style(styleSoftDangerBtn, s.Padding(5, 12), s.Gap(6), s.Align(s.Center), s.NoShrink(true)).
								Children(func() {
									ui.Icon(iconStop).Style(s.Width(12), s.Height(12), s.NoShrink(true))
									ui.Text("中止").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.MaxLines(1), s.NoShrink(true))
								})
							return
						}
						ui.ButtonBase().
							Label("发送").
							Disabled(func() bool { return strings.TrimSpace(draftSig.Get()) == "" }).
							OnClick(doSend).
							Style(stylePrimaryBtn, s.Padding(5, 14), s.Gap(6), s.Align(s.Center), s.NoShrink(true)).
							Children(func() {
								ui.Text("发送").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.MaxLines(1), s.NoShrink(true))
								ui.Icon(iconSend).Style(s.Width(12), s.Height(12), s.NoShrink(true))
							})
					})
				})
			}

			ui.DynamicOn(func() bool {
				return sh.state.Controls.Snapshot.Get().Connected || sh.state.Controls.Loading.Get()
			}, func(expanded bool) {
				if !expanded {
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(renderProfile)
						renderActionButtons()
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(6)).Children(func() {
						renderProfile()
						sh.renderComposerControls(sessionID, activeLane)
					})
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(6)).Children(func() {
							sh.renderComposerContextFooter(activeLane)
						})
						renderActionButtons()
					})
				})
			})
		})
	})

	if isMain {
		profileWatchInit := false
		ui.Watch(sh.state.SelectedProfile.Get, func(next, prev string) {
			if !profileWatchInit {
				profileWatchInit = true
				return
			}
			if next == "" || next == prev {
				return
			}
			if sh.actions.OnSelectProfile != nil {
				sh.actions.OnSelectProfile(next)
			}
		})
	}
}

func (sh *WorkbenchShell) currentTributariesPeek(sessionID string) []app.TributarySummary {
	if sv := sh.state.ActiveSession.Peek(); sv != nil && sv.Session.ID == sessionID {
		return sv.Tributaries
	}
	return nil
}

func (sh *WorkbenchShell) triggerVerify(activeLane string) {
	if activeLane != "main" {
		if sh.actions.OnVerifyTrib != nil {
			sh.actions.OnVerifyTrib(activeLane)
		}
		return
	}
	if sh.actions.OnRunVerify != nil {
		sh.actions.OnRunVerify()
	}
}
