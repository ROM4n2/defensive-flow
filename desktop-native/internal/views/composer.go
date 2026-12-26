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

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(8, 12, 10, 12),
		s.Gap(6),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		if isMain {
			sh.renderBranchDrawerSlot(sessionID)
		}
		sh.renderQuoteChips(sessionID, activeLane)

		// / 与 @ 补全弹层（窄作用域 Dynamic）。
		ui.Dynamic(func() {
			if sh.state.CompletionDismissed.Get() {
				return
			}
			var tribs []app.TributarySummary
			if sv := sh.state.ActiveSession.Get(); sv != nil && sv.Session.ID == sessionID {
				tribs = sv.Tributaries
			}
			menu := controller.ResolveCompletion(mode, draftSig.Get(), tribs)
			if menu == nil || len(menu.Items) == 0 {
				return
			}
			activeIdx := sh.state.CompletionIdx.Get() % len(menu.Items)
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(4),
				s.Gap(2),
				s.Radius(6),
				s.Background(s.Palette.Background),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
			).Children(func() {
				for idx, it := range menu.Items {
					item := it
					bg := s.Palette.Background
					if idx == activeIdx {
						bg = jadeBgSoft
					}
					ui.Row().
						Label("补全:"+item.Label).
						OnClick(func() { applyCompletion(item) }).
						Style(
							s.Width(s.Fill),
							s.Padding(4, 8),
							s.Gap(8),
							s.Radius(4),
							s.Background(bg),
							s.Cursor(s.CursorPointer),
						).Children(func() {
						ui.Text(item.Label).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(jadeColor))
						ui.Text(item.Description).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.TextMuted))
					})
				}
			})
		})

		// 输入框（严格检查 ta.Composing() 保护中文 IME 组合态）。
		ta := ui.TextArea(draftSig)
		ta.Lines(2, 6).
			Placeholder(placeholder).
			OnChange(func() {
				sh.state.CompletionDismissed.Set(false)
				sh.state.CompletionIdx.Set(0)
			}).
			OnTextKey(func(k ui.TextKey) bool {
				if ta.Composing() {
					return false
				}
				if !sh.state.CompletionDismissed.Peek() {
					if menu := controller.ResolveCompletion(mode, draftSig.Peek(), sh.currentTributariesPeek(sessionID)); menu != nil && len(menu.Items) > 0 {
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
							if k.Mods&ui.Shift == 0 {
								applyCompletion(menu.Items[sh.state.CompletionIdx.Peek()%n])
								return true
							}
						}
					}
				}
				if k.Key == ui.KeyEnter && k.Mods&ui.Shift == 0 {
					doSend()
					return true
				}
				return false
			}).
			Label(inputLabel).
			Style(s.Width(s.Fill))

		// 底部工具行：协调者选择（窄作用域 Dynamic）、开启新支流、发送/中止。
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				if isMain {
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
						ui.Text("协调者").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						ui.Select(sh.state.SelectedProfile, coordOpts).Disabled(sending).Label("协调者模型")
					})
					ui.Button("开启新支流").OnClick(func() {
						sh.state.ShowBranchDrawer.Set(!sh.state.ShowBranchDrawer.Peek())
					}).Style(s.Padding(3, 10), s.FontSize(11))
				}
			})

			ui.Dynamic(func() {
				sending := sh.state.MainSending.Get()[sessionID]
				if !isMain {
					sending = sh.state.TribSending.Get()[laneKey]
				}
				if sending {
					ui.Button("中止").OnClick(func() {
						if isMain {
							if sh.actions.OnCancelMain != nil {
								sh.actions.OnCancelMain()
							}
						} else if sh.actions.OnCancelTrib != nil {
							sh.actions.OnCancelTrib(activeLane)
						}
					}).Style(s.Padding(4, 12), s.Background(dangerSoft), s.TextColor(s.Palette.Danger))
					return
				}
				ui.Button("发送").
					Disabled(func() bool { return strings.TrimSpace(draftSig.Get()) == "" }).
					OnClick(doSend).
					Style(s.Padding(4, 14), s.Background(jadeBgSoft), s.TextColor(jadeColor))
			})
		})
	})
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
