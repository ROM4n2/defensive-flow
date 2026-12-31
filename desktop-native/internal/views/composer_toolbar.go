package views

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderComposerProfile(sessionID string, isMain bool) {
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

func (sh *WorkbenchShell) renderComposerActionButtons(sessionID, activeLane, laneKey string, isMain bool, draftSig *ui.Signal[string], doSend, doSteer func()) {
	hasContent := func() bool {
		return strings.TrimSpace(draftSig.Get()) != "" || len(sh.state.Media.AttachmentsForLane(laneKey)) > 0
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Dynamic(func() {
			expanded := sh.state.ChatFlow.ComposerExpanded.Get()
			svg := iconMaximize
			tip := "展开大输入框（Ctrl+Enter 发送）"
			if expanded {
				svg = iconRestore
				tip = "收起输入框（Enter 发送）"
			}
			iconButton(svg, "切换大输入框", func() {
				sh.state.ChatFlow.ComposerExpanded.Set(!sh.state.ChatFlow.ComposerExpanded.Peek())
			}, s.TextColor(s.Palette.TextMuted)).Tooltip(tip)
		})
		if sh.actions.OnPickAttachments != nil {
			iconButton(iconPaperclip, "添加附件", func() {
				sh.actions.OnPickAttachments(laneKey)
			}, s.TextColor(s.Palette.TextMuted)).Tooltip("添加图片或文件附件（也支持直接粘贴截图或拖入窗口）")
		}
		sh.renderComposerStashButton(laneKey, draftSig)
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
				sh.renderComposerSteerButton(hasContent, doSteer)
				ui.ButtonBase().
					Label("入队").
					Tooltip("本轮完成后自动发送").
					Disabled(func() bool { return !hasContent() }).
					OnClick(doSend).
					Style(styleSoftAccentBtn, s.Padding(5, 10), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).
					Children(func() {
						ui.Text("入队").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.MaxLines(1), s.NoShrink(true))
					})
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
				Disabled(func() bool { return !hasContent() }).
				OnClick(doSend).
				Style(stylePrimaryBtn, s.Padding(5, 14), s.Gap(6), s.Align(s.Center), s.NoShrink(true)).
				Children(func() {
					ui.Text("发送").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.MaxLines(1), s.NoShrink(true))
					ui.Icon(iconSend).Style(s.Width(12), s.Height(12), s.NoShrink(true))
				})
		})
	})
}
