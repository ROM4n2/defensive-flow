package views

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderComposerStashButton(laneKey string, draftSig *ui.Signal[string]) {
	media := sh.state.Media
	if media == nil || (sh.actions.OnStashDraft == nil && sh.actions.OnTakeStashedDraft == nil) {
		return
	}
	anchor := ui.ButtonBase().
		Label("暂存草稿").
		Tooltip("暂存当前草稿或恢复历史草稿 (" + ui.ShortcutText(ui.Alt, ui.KeyS) + ")").
		OnClick(func() {
			media.DraftStashOpen.Set(!media.DraftStashOpen.Peek())
		}).
		Style(
			styleRowHover, s.Padding(4, 8), s.Gap(4), s.Align(s.Center), s.NoShrink(true),
			s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
		).
		Children(func() {
			ui.Text(func() string {
				items := media.StashedForLane(laneKey)
				if len(items) > 0 {
					return fmt.Sprintf("暂存 (%d)", len(items))
				}
				return "暂存"
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
		})
	ui.Popover(anchor, media.DraftStashOpen, func(panel ui.Element) {
		panel.Style(s.Width(320), s.Padding(8), s.Gap(6))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("草稿暂存箱").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Button("暂存当前输入").Label("暂存当前输入").OnClick(func() {
				if sh.actions.OnStashDraft != nil {
					sh.actions.OnStashDraft(laneKey)
				}
			}).Style(styleSoftAccentBtn, s.Padding(2, 8), s.FontSize(10))
		})
		ui.Dynamic(func() {
			items := media.StashedForLane(laneKey)
			if len(items) == 0 {
				ui.Text("暂无暂存草稿；按 Alt+S 可随时收起当前草稿。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			for _, d := range items {
				item := d
				preview := strings.ReplaceAll(strings.TrimSpace(item.Text), "\n", " ")
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(6, 8), s.Gap(6), s.Align(s.Center),
					s.Radius(6), s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Text(preview).Style(s.Grow(1), s.FontSize(11), s.TextColor(s.Palette.Text), s.MaxLines(2))
					ui.Button("恢复").Label("恢复暂存:" + item.ID).OnClick(func() {
						media.DraftStashOpen.Set(false)
						if sh.actions.OnTakeStashedDraft != nil {
							sh.actions.OnTakeStashedDraft(laneKey, item.ID)
						}
					}).Style(styleSoftAccentBtn, s.Padding(2, 6), s.FontSize(10))
					iconButton(iconClose, "删除暂存:"+item.ID, func() {
						if sh.actions.OnDeleteStashedDraft != nil {
							sh.actions.OnDeleteStashedDraft(laneKey, item.ID)
						}
					}, s.Padding(2), s.TextColor(s.Palette.TextMuted))
				})
			}
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 6})
}

func (sh *WorkbenchShell) renderComposerSteerButton(hasContent func() bool, doSteer func()) {
	if sh.actions.OnSteerPrompt == nil || doSteer == nil {
		return
	}
	ui.ButtonBase().
		Label("优先纠偏").
		Tooltip("插入队头优先发出；仅在无活跃工具与待审批时安全中止当前轮次").
		Disabled(func() bool { return !hasContent() }).
		OnClick(doSteer).
		Style(styleSoftAccentBtn, s.Padding(5, 10), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).
		Children(func() {
			ui.Text("纠偏").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.MaxLines(1), s.NoShrink(true))
		})
}
