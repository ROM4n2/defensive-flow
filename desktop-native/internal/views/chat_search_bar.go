package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderChatSearchBar(messages []app.SessionMessage) {
	wb := sh.state.WaveB
	if wb == nil || !wb.ChatSearchOpen.Get() {
		return
	}
	query := wb.ChatSearchQuery.Get()
	matches := controller.ChatSearchMatches(messages, query)
	total := len(matches)
	curIdx := wb.ChatSearchMatchIdx.Get()
	if curIdx >= total {
		curIdx = 0
	}
	countText := ""
	if strings.TrimSpace(query) != "" {
		if total == 0 {
			countText = "无匹配"
		} else {
			countText = fmt.Sprintf("%d / %d", curIdx+1, total)
		}
	}
	onlyMatches := wb.ChatSearchOnlyMatches.Get()

	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 16),
		s.Gap(6),
		s.Align(s.Center),
		s.Background(Semantic.SubtleBg),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Icon(iconSearch).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.TextInput(wb.ChatSearchQuery).
			Placeholder("搜索当前对话正文、思考过程或工具标题…").
			OnChange(func() { wb.ChatSearchMatchIdx.Set(0) }).
			OnSubmit(func() {
				if total > 0 {
					wb.ChatSearchMatchIdx.Set(controller.NextSearchIndex(wb.ChatSearchMatchIdx.Peek(), total, 1))
				}
			}).
			Label("搜索对话").
			Style(s.Grow(1))
		if countText != "" {
			ui.Text(countText).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		ui.Button("↑").
			Label("上一个匹配").
			Disabled(total == 0).
			OnClick(func() {
				wb.ChatSearchMatchIdx.Set(controller.NextSearchIndex(wb.ChatSearchMatchIdx.Peek(), total, -1))
			}).
			Style(s.Padding(2, 7), s.FontSize(11), s.Radius(5))
		ui.Button("↓").
			Label("下一个匹配").
			Disabled(total == 0).
			OnClick(func() {
				wb.ChatSearchMatchIdx.Set(controller.NextSearchIndex(wb.ChatSearchMatchIdx.Peek(), total, 1))
			}).
			Style(s.Padding(2, 7), s.FontSize(11), s.Radius(5))

		filterStyle := s.Of(s.Padding(2, 8), s.FontSize(11), s.Radius(5), s.Background(Semantic.CardBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		if onlyMatches {
			filterStyle = s.Of(s.Padding(2, 8), s.FontSize(11), s.Radius(5), s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder))
		}
		ui.Button("仅看匹配").
			Label("仅看匹配消息").
			OnClick(func() { wb.ChatSearchOnlyMatches.Set(!wb.ChatSearchOnlyMatches.Peek()) }).
			Style(filterStyle)
		iconButton(iconClose, "关闭对话搜索", func() {
			wb.ChatSearchOpen.Set(false)
		}, s.TextColor(s.Palette.TextMuted))
	})
}
