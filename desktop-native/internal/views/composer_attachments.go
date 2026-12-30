package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderComposerAttachments(laneKey string) {
	ui.Dynamic(func() {
		atts := sh.state.WaveA.AttachmentsForLane(laneKey)
		if len(atts) == 0 {
			return
		}
		snap := sh.state.Controls.Snapshot.Get()
		hasImage := false
		for _, a := range atts {
			if a.Kind == workflow.AttachmentKindImage {
				hasImage = true
				break
			}
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
				for _, att := range atts {
					a := att
					ui.Row().Style(
						s.Padding(3, 6),
						s.Gap(6),
						s.Align(s.Center),
						s.Radius(7),
						s.Background(Semantic.SubtleBg),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					).Children(func() {
						if a.Kind == workflow.AttachmentKindImage {
							if src := sh.state.WaveA.imageThumb(a); src != nil {
								ui.Image(func() ui.ImageSource { return src }).Style(s.Width(20), s.Height(20), s.Radius(4), s.NoShrink(true))
							} else {
								ui.Icon(iconFile).Style(s.Width(12), s.Height(12), s.TextColor(Semantic.Accent), s.NoShrink(true))
							}
						} else {
							ui.Icon(iconFile).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						}
						ui.Text(a.Name).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.MaxLines(1))
						if a.SizeBytes > 0 {
							ui.Text(formatAttachmentSize(a.SizeBytes)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						}
						if sh.actions.OnRemoveAttachment != nil {
							ui.ButtonBase().
								Label("移除附件:"+a.ID).
								Tooltip("移除附件").
								OnClick(func() { sh.actions.OnRemoveAttachment(laneKey, a.ID) }).
								Style(styleRowHover, s.Padding(1, 2), s.Radius(4), s.Cursor(s.CursorPointer), s.NoShrink(true)).
								Children(func() {
									ui.Icon(iconClose).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted))
								})
						}
					})
				}
			})
			if hasImage && snap.Connected && !snap.ImageInputSupported {
				ui.Text("当前 Agent 未声明图像直传：有路径的图片按文件引用发送，剪贴板截图将提示降级。").Style(
					s.FontSize(11), s.TextColor(Semantic.WarningText), s.MaxLines(2),
				)
			}
		})
	})
}

func renderMessageAttachmentChips(atts []workflow.AttachmentSummary) {
	if len(atts) == 0 {
		return
	}
	ui.Row().Style(s.Wrap(true), s.Gap(4), s.Align(s.Center)).Children(func() {
		for _, a := range atts {
			kindLabel := "文件"
			if a.Kind == workflow.AttachmentKindImage {
				kindLabel = "图片"
			}
			label := kindLabel + " · " + a.Name
			ui.Badge(label).Style(
				s.Background(Semantic.CardBg),
				s.TextColor(s.Palette.TextMuted),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
			)
		}
	})
}

func formatAttachmentSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
