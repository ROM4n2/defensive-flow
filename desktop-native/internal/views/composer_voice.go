package views

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func formatVoiceElapsed(sec int) string {
	if sec < 0 {
		sec = 0
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}

func (sh *WorkbenchShell) renderComposerVoiceControl() {
	ctrl := sh.state.Controls
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyV, func() {
		if ctrl.VoicePhase.Peek() == "recording" || ctrl.VoiceAvailable.Peek() {
			if sh.actions.OnToggleVoice != nil {
				sh.actions.OnToggleVoice()
			}
		}
	})

	ui.Dynamic(func() {
		avail := ctrl.VoiceAvailable.Get()
		phase := ctrl.VoicePhase.Get()
		if !avail && phase == "idle" {
			return
		}
		errMsg := ctrl.VoiceError.Get()
		provLabel := ctrl.VoiceProviderLabel.Get()

		switch phase {
		case "recording":
			lvl := ctrl.VoiceLevel.Get()
			elapsed := ctrl.VoiceElapsedSec.Get()
			ui.Row().Style(
				s.Gap(6), s.Align(s.Center), s.Padding(3, 8), s.Radius(6), s.NoShrink(true),
				s.Background(Semantic.DangerSoft), s.BorderWidth(1), s.BorderColor(Semantic.DangerBorder),
			).Children(func() {
				// 5 格实时 RMS 音量条。
				ui.Row().Style(s.Gap(2), s.Align(s.Center), s.Height(14), s.NoShrink(true)).Children(func() {
					thresholds := [5]float32{0.08, 0.22, 0.38, 0.56, 0.74}
					heights := [5]float32{4, 7, 10, 12, 14}
					for i, th := range thresholds {
						h := float32(3)
						color := s.Palette.Border
						if lvl >= th {
							h = heights[i]
							color = Semantic.Danger
						}
						ui.Box().Style(s.Width(2), s.Height(h), s.Radius(1), s.Background(color), s.NoShrink(true))
					}
				})
				ui.Text(formatVoiceElapsed(elapsed)).Style(
					s.Font("monospace"), s.FontSize(11), s.TextColor(Semantic.Danger), s.MaxLines(1), s.NoShrink(true),
				)
				ui.ButtonBase().
					Label("停止录音并转写").
					Tooltip("停止录音并转写 (Ctrl+Shift+V)").
					OnClick(func() {
						if sh.actions.OnToggleVoice != nil {
							sh.actions.OnToggleVoice()
						}
					}).
					Style(styleSoftDangerBtn, s.Padding(2, 6), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).
					Children(func() {
						ui.Icon(iconStop).Style(s.Width(10), s.Height(10), s.NoShrink(true))
						ui.Text("完成").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.MaxLines(1), s.NoShrink(true))
					})
				iconButton(iconClose, "取消录音", func() {
					if sh.actions.OnCancelVoice != nil {
						sh.actions.OnCancelVoice()
					}
				}, s.Padding(2), s.TextColor(s.Palette.TextMuted))
			})
		case "transcribing":
			ui.Row().Style(
				s.Gap(4), s.Align(s.Center), s.Padding(4, 8), s.Radius(6), s.NoShrink(true),
				s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Text("转写中…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
			})
		default:
			tip := "语音听写 (Ctrl+Shift+V)"
			if provLabel != "" {
				tip = fmt.Sprintf("语音听写 · %s (Ctrl+Shift+V)", provLabel)
			}
			attrs := []s.Attr{
				styleRowHover, s.Padding(5, 7), s.Radius(6), s.Align(s.Center), s.NoShrink(true),
				s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.TextColor(s.Palette.TextMuted), s.Cursor(s.CursorPointer),
			}
			if errMsg != "" {
				tip = errMsg
				attrs = []s.Attr{
					s.Padding(5, 7), s.Radius(6), s.Align(s.Center), s.NoShrink(true),
					s.Background(Semantic.DangerSoft), s.BorderWidth(1), s.BorderColor(Semantic.DangerBorder),
					s.TextColor(Semantic.Danger), s.Cursor(s.CursorPointer),
				}
			}
			ui.ButtonBase().
				Label("语音听写").
				Tooltip(tip).
				OnClick(func() {
					if sh.actions.OnToggleVoice != nil {
						sh.actions.OnToggleVoice()
					}
				}).
				Style(attrs...).
				Children(func() {
					ui.Icon(iconMic).Style(s.Width(13), s.Height(13), s.NoShrink(true))
				})
		}
	})
}
