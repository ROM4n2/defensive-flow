package views

import (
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

	var taRef *ui.TextAreaElement
	currentMenu := func() *controller.CompletionMenu {
		return controller.ResolveCompletionWithFiles(
			mode,
			draftSig.Peek(),
			sh.currentTributariesPeek(sessionID),
			sh.state.ChatFlow.MentionFiles.Peek(),
			sh.state.Controls.Snapshot.Peek().Commands...,
		)
	}
	setDraftCaretEnd := func(nextDraft string) {
		if taRef != nil {
			oldLen := len([]rune(draftSig.Peek()))
			// ReplaceText 同步更新 editor 文档与绑定信号，避免 SetTextSelection 被旧长度钳制在 "/" 后。
			taRef.ReplaceText(0, oldLen, nextDraft)
			draftSig.Set(nextDraft)
			end := len([]rune(nextDraft))
			taRef.SetTextSelection(end, end)
			return
		}
		draftSig.Set(nextDraft)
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
			setDraftCaretEnd(nextDraft)
			sh.state.CompletionDismissed.Set(true)
			return
		}
		if item.FilePath != "" {
			setDraftCaretEnd(controller.ApplyFileMentionCompletion(draftSig.Peek(), item.FilePath))
			return
		}
		setDraftCaretEnd(controller.ApplyMentionCompletion(draftSig.Peek(), item.TributaryID))
	}

	isLaneSending := func() bool {
		if isMain {
			return sh.state.MainSending.Peek()[sessionID]
		}
		return sh.state.TribSending.Peek()[laneKey]
	}

	resolveOverride := func() string {
		if !isMain {
			return ""
		}
		sessionProfile := ""
		if sv := sh.state.ActiveSession.Peek(); sv != nil {
			sessionProfile = sv.Session.ProfileID
		}
		if sel := sh.state.SelectedProfile.Peek(); sel != "" && sel != sessionProfile {
			return sel
		}
		return ""
	}

	doSend := func() {
		trimmed, hasSnippets := sh.composeLaneDraftWithSnippets(laneKey, strings.TrimSpace(draftSig.Peek()))
		atts := sh.state.Media.AttachmentsForLanePeek(laneKey)
		if trimmed == "" && len(atts) == 0 {
			return
		}
		if isLaneSending() {
			if sh.actions.OnEnqueuePrompt != nil {
				sh.actions.OnEnqueuePrompt(laneKey, trimmed, resolveOverride(), atts)
				draftSig.Set("")
				sh.state.Media.ClearAttachmentsForLane(laneKey)
			}
			return
		}
		if len(atts) == 0 && !hasSnippets {
			switch trimmed {
			case "/branch":
				draftSig.Set("")
				openBranchDrawer()
				return
			case "/verify":
				draftSig.Set("")
				sh.triggerVerify(activeLane)
				return
			case "/clear":
				draftSig.Set("")
				return
			}
			if sh.state.SideChat != nil {
				if handled, next := sh.state.SideChat.HandleSlashCommand(sessionID, trimmed, sh.actions.SideChatActions); handled {
					draftSig.Set(next)
					return
				}
			}
			if strings.HasPrefix(trimmed, "/term ") && sh.actions.OnStartInteractiveCommand != nil {
				cmdStr := strings.TrimSpace(strings.TrimPrefix(trimmed, "/term "))
				if cmdStr != "" {
					draftSig.Set("")
					dir, _ := sh.preferredTerminalTarget()
					sh.actions.OnStartInteractiveCommand(dir, cmdStr)
					return
				}
			}
		}
		draftSig.Set("")
		sh.state.Delivery.ClearQuotes(laneKey)
		if isMain {
			if sh.actions.OnSendMain != nil {
				sh.actions.OnSendMain(trimmed, resolveOverride())
			}
			return
		}
		if sh.actions.OnSendTrib != nil {
			sh.actions.OnSendTrib(activeLane, trimmed)
		}
	}

	ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(6, 20, 14, 20)).Children(func() {
		ui.Column().OnKey(func(k ui.KeyEvent) bool {
			// 祖先级 Tab 兜底：避免真实窗口下 textarea 未接住 Tab 时直接移走焦点。
			if k.Key != ui.KeyTab || k.Mods != 0 {
				return false
			}
			if taRef != nil && taRef.Composing() {
				return false
			}
			if sh.state.CompletionDismissed.Peek() {
				return false
			}
			if menu := currentMenu(); menu != nil && len(menu.Items) > 0 {
				applyCompletion(menu.Items[sh.state.CompletionIdx.Peek()%len(menu.Items)])
				return true
			}
			return false
		}).Style(styleComposerDock, s.Width(s.Fill), s.MaxWidth(820), s.Padding(12, 14), s.Gap(8)).Children(func() {
			if isMain {
				sh.renderBranchDrawerSlot(sessionID)
			}
			sh.renderComposerQueue(laneKey)
			sh.renderQuoteChips(sessionID, activeLane)
			sh.renderComposerAttachments(laneKey)
			sh.renderComposerSnippets(laneKey)
			sh.renderComposerCompletion(sessionID, mode, draftSig, applyCompletion)

			// 输入框（严格检查 ta.Composing() 保护中文 IME 组合态）；支持粘贴截图/文件与展开大输入区。
			ui.DynamicOn(sh.state.ChatFlow.ComposerExpanded.Get, func(expanded bool) {
				minLines, maxLines := 2, 6
				if expanded {
					minLines, maxLines = 6, 14
				}
				ta := ui.TextArea(draftSig)
				taRef = ta
				ta.Lines(minLines, maxLines).
					Placeholder(placeholder).
					OnPaste(func(text string) bool {
						if sh.actions.OnPasteClipboard != nil {
							return sh.actions.OnPasteClipboard(laneKey, text)
						}
						return false
					}).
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
							if menu := currentMenu(); menu != nil && len(menu.Items) > 0 {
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
						if k.Mods == 0 && (k.Key == ui.KeyUp || k.Key == ui.KeyDown) && sh.actions.OnStepInputHistory != nil {
							selStart, selEnd := ta.TextSelection()
							if next, ok := sh.actions.OnStepInputHistory(laneKey, k.Key == ui.KeyUp, draftSig.Peek(), selStart, selEnd); ok {
								draftSig.Set(next)
								end := len([]rune(next))
								ta.SetTextSelection(end, end)
								return true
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

			doSteer := func() {
				trimmed, _ := sh.composeLaneDraftWithSnippets(laneKey, strings.TrimSpace(draftSig.Peek()))
				atts := sh.state.Media.AttachmentsForLanePeek(laneKey)
				if (trimmed == "" && len(atts) == 0) || sh.actions.OnSteerPrompt == nil {
					return
				}
				sh.actions.OnSteerPrompt(laneKey, trimmed, resolveOverride(), atts)
				draftSig.Set("")
				sh.state.Media.ClearAttachmentsForLane(laneKey)
			}
			renderProfile := func() { sh.renderComposerProfile(sessionID, isMain) }
			renderActions := func() { sh.renderComposerActionButtons(sessionID, activeLane, laneKey, isMain, draftSig, doSend, doSteer) }

			ui.DynamicOn(func() bool {
				return sh.state.Controls.Snapshot.Get().Connected || sh.state.Controls.Loading.Get()
			}, func(expanded bool) {
				if !expanded {
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(renderProfile)
						renderActions()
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
						renderActions()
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
