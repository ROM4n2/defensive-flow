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
	cf := sh.state.ChatFlow
	if cf == nil || !cf.ChatSearchOpen.Get() {
		return
	}
	query := cf.ChatSearchQuery.Get()
	matches := controller.ChatSearchMatches(messages, query)
	total := len(matches)
	curIdx := cf.ChatSearchMatchIdx.Get()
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
	onlyMatches := cf.ChatSearchOnlyMatches.Get()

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
		ui.TextInput(cf.ChatSearchQuery).
			Placeholder("搜索当前对话正文、思考过程或工具标题…").
			OnChange(func() { cf.ChatSearchMatchIdx.Set(0) }).
			OnSubmit(func() {
				if total > 0 {
					cf.ChatSearchMatchIdx.Set(controller.NextSearchIndex(cf.ChatSearchMatchIdx.Peek(), total, 1))
				}
			}).
			Label("搜索对话").
			OnKey(func(k ui.KeyEvent) bool {
				if k.Key == ui.KeyEscape {
					cf.ChatSearchOpen.Set(false)
					cf.ChatSearchOnlyMatches.Set(false)
					return true
				}
				return false
			}).
			AutoFocus().
			Style(s.Grow(1))
		if countText != "" {
			ui.Text(countText).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		ui.Button("↑").
			Label("上一个匹配").
			Disabled(total == 0).
			OnClick(func() {
				cf.ChatSearchMatchIdx.Set(controller.NextSearchIndex(cf.ChatSearchMatchIdx.Peek(), total, -1))
			}).
			Style(s.Padding(2, 7), s.FontSize(11), s.Radius(5))
		ui.Button("↓").
			Label("下一个匹配").
			Disabled(total == 0).
			OnClick(func() {
				cf.ChatSearchMatchIdx.Set(controller.NextSearchIndex(cf.ChatSearchMatchIdx.Peek(), total, 1))
			}).
			Style(s.Padding(2, 7), s.FontSize(11), s.Radius(5))

		filterStyle := s.Of(s.Padding(2, 8), s.FontSize(11), s.Radius(5), s.Background(Semantic.CardBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		if onlyMatches {
			filterStyle = s.Of(s.Padding(2, 8), s.FontSize(11), s.Radius(5), s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder))
		}
		ui.Button("仅看匹配").
			Label("仅看匹配消息").
			OnClick(func() { cf.ChatSearchOnlyMatches.Set(!cf.ChatSearchOnlyMatches.Peek()) }).
			Style(filterStyle)
		iconButton(iconClose, "关闭对话搜索", func() {
			cf.ChatSearchOpen.Set(false)
		}, s.TextColor(s.Palette.TextMuted))
	})
}
