package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type queueDragItem struct {
	LaneKey string
	ItemID  string
}

func (sh *WorkbenchShell) renderComposerQueue(laneKey string) {
	ui.Dynamic(func() {
		q := sh.state.Media.QueueForLane(laneKey)
		if len(q.Items) == 0 {
			return
		}
		sid, lid, _ := strings.Cut(laneKey, ":")
		isBusy := false
		if lid == "main" || lid == "" {
			isBusy = sh.state.MainSending.Get()[sid]
		} else {
			isBusy = sh.state.TribSending.Get()[laneKey]
		}
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(6, 8),
			s.Gap(4),
			s.Radius(8),
			s.Background(Semantic.SubtleBg),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(fmt.Sprintf("待发送队列 (%d)", len(q.Items))).Style(
						s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.MaxLines(1),
					)
					if q.Paused {
						label := "已暂停"
						if q.PauseReason != "" {
							label = "已暂停 · " + q.PauseReason
						}
						ui.Badge(label).Style(
							s.Background(Semantic.WarningSoft),
							s.TextColor(Semantic.WarningText),
							s.BorderWidth(1),
							s.BorderColor(Semantic.WarningBorder),
						)
					}
				})
				if q.Paused && sh.actions.OnResumeQueue != nil {
					ui.ButtonBase().
						Label("继续发送队列").
						OnClick(func() { sh.actions.OnResumeQueue(laneKey) }).
						Style(styleSoftAccentBtn, s.Padding(2, 8), s.Radius(6), s.Cursor(s.CursorPointer)).
						Children(func() {
							ui.Text("继续发送").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.MaxLines(1))
						})
				}
			})
			for i, item := range q.Items {
				it := item
				preview := strings.ReplaceAll(strings.TrimSpace(it.Text), "\n", " ")
				if preview == "" && len(it.Attachments) > 0 {
					preview = fmt.Sprintf("（仅含 %d 个附件）", len(it.Attachments))
				}
				row := ui.Row()
				row.Drag(queueDragItem{LaneKey: laneKey, ItemID: it.ID}).
					OnDrop(func(src queueDragItem, _ ui.Point) {
						if src.LaneKey == laneKey && src.ItemID != it.ID && sh.actions.OnReorderQueued != nil {
							sh.actions.OnReorderQueued(laneKey, src.ItemID, it.ID)
						}
					}).
					Style(
						s.Width(s.Fill),
						s.Padding(4, 6),
						s.Gap(6),
						s.Align(s.Center),
						s.Radius(6),
						s.Background(Semantic.CardBg),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					).Children(func() {
					ui.Text(fmt.Sprintf("%d.", i+1)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					if it.Mode == controller.QueueModeSteer {
						ui.Badge("纠偏").Style(
							s.Background(Semantic.WarningSoft),
							s.TextColor(Semantic.WarningText),
							s.BorderWidth(1),
							s.BorderColor(Semantic.WarningBorder),
							s.NoShrink(true),
						)
					}
					ui.Text(preview).Style(s.Grow(1), s.FontSize(11), s.TextColor(s.Palette.Text), s.MaxLines(1))
					if len(it.Attachments) > 0 {
						ui.Badge(fmt.Sprintf("附件 %d", len(it.Attachments))).Style(
							s.Background(Semantic.SubtleBg),
							s.TextColor(s.Palette.TextMuted),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
						)
					}
					if i > 0 && sh.actions.OnMoveQueued != nil {
						iconButton(iconArrowUp, "上移队列:"+it.ID, func() {
							sh.actions.OnMoveQueued(laneKey, it.ID, -1)
						}, s.Padding(2), s.TextColor(s.Palette.TextMuted)).Tooltip("上移优先")
					}
					if i < len(q.Items)-1 && sh.actions.OnMoveQueued != nil {
						iconButton(iconArrowDown, "下移队列:"+it.ID, func() {
							sh.actions.OnMoveQueued(laneKey, it.ID, 1)
						}, s.Padding(2), s.TextColor(s.Palette.TextMuted)).Tooltip("下移")
					}
					if !isBusy && sh.actions.OnSendQueuedNow != nil {
						ui.ButtonBase().
							Label("立即发送队列:"+it.ID).
							Tooltip("当前泳道空闲，立即发送此条消息").
							OnClick(func() { sh.actions.OnSendQueuedNow(laneKey, it.ID) }).
							Style(styleSoftAccentBtn, s.Padding(2, 6), s.Radius(5), s.Cursor(s.CursorPointer), s.NoShrink(true)).
							Children(func() {
								ui.Text("立即发").Style(s.FontSize(11), s.MaxLines(1))
							})
					}
					if sh.actions.OnEditQueued != nil {
						ui.ButtonBase().
							Label("编辑队列:"+it.ID).
							Tooltip("回填到输入框重新编辑").
							OnClick(func() { sh.actions.OnEditQueued(laneKey, it.ID) }).
							Style(styleRowHover, s.Padding(2, 6), s.Radius(5), s.Cursor(s.CursorPointer), s.NoShrink(true)).
							Children(func() {
								ui.Text("编辑").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
							})
					}
					if sh.actions.OnRemoveQueued != nil {
						ui.ButtonBase().
							Label("删除队列:"+it.ID).
							Tooltip("移出待发送队列").
							OnClick(func() { sh.actions.OnRemoveQueued(laneKey, it.ID) }).
							Style(styleRowHover, s.Padding(2, 5), s.Radius(5), s.Cursor(s.CursorPointer), s.NoShrink(true)).
							Children(func() {
								ui.Icon(iconClose).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
							})
					}
				})
			}
		})
	})
}
