package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type shortcutEntry struct {
	Category string
	Label    string
	KeyText  string
}

func workbenchShortcutsList() []shortcutEntry {
	return []shortcutEntry{
		{Category: "导航与会话", Label: "打开命令面板", KeyText: ui.ShortcutText(ui.Cmd, ui.KeyK)},
		{Category: "导航与会话", Label: "新建协调者对话", KeyText: ui.ShortcutText(ui.Cmd, ui.KeyN)},
		{Category: "导航与会话", Label: "按最近使用循环切换对话", KeyText: ui.ShortcutText(ui.Ctrl, ui.KeyTab)},
		{Category: "导航与会话", Label: "反向切换对话", KeyText: ui.ShortcutText(ui.Ctrl|ui.Shift, ui.KeyTab)},
		{Category: "导航与会话", Label: "后退 / 前进导航", KeyText: ui.ShortcutText(ui.Alt, ui.KeyLeft) + " / " + ui.ShortcutText(ui.Alt, ui.KeyRight)},
		{Category: "导航与会话", Label: "重命名当前对话", KeyText: ui.ShortcutText(0, ui.KeyF2)},
		{Category: "对话与编辑", Label: "搜索当前对话", KeyText: ui.ShortcutText(ui.Cmd, ui.KeyF)},
		{Category: "对话与编辑", Label: "复制最新助手回复", KeyText: ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyC)},
		{Category: "对话与编辑", Label: "快速允许 / 取消权限审批", KeyText: ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyY) + " / " + ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyN)},
		{Category: "对话与编辑", Label: "跨会话全文搜索", KeyText: ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyF)},
		{Category: "对话与编辑", Label: "打开模型选择器", KeyText: ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyM)},
		{Category: "对话与编辑", Label: "输入框历史（首行/末行）", KeyText: "↑ / ↓"},
		{Category: "对话与编辑", Label: "暂存当前草稿 / 打开暂存箱", KeyText: ui.ShortcutText(ui.Alt, ui.KeyS)},
		{Category: "对话与编辑", Label: "中止流式回复 / 关闭搜索条", KeyText: ui.ShortcutText(0, ui.KeyEscape)},
		{Category: "布局与面板", Label: "切换左侧项目栏", KeyText: ui.ShortcutText(ui.Cmd, ui.KeyB)},
		{Category: "布局与面板", Label: "切换右侧检查器", KeyText: ui.ShortcutText(ui.Cmd, ui.KeyBackslash)},
		{Category: "布局与面板", Label: "切换只读旁聊（AltGr 键盘可用 /btw）", KeyText: ui.ShortcutText(ui.Cmd|ui.Alt, ui.KeyS)},
		{Category: "布局与面板", Label: "切换底部内置终端", KeyText: ui.ShortcutText(ui.Cmd, ui.KeyBackquote)},
		{Category: "布局与面板", Label: "放大 / 缩小 / 重置字号", KeyText: ui.ShortcutText(ui.Cmd, ui.KeyEqual) + " / " + ui.ShortcutText(ui.Cmd, ui.KeyMinus) + " / " + ui.ShortcutText(ui.Cmd, ui.Key0)},
		{Category: "布局与面板", Label: "打开快捷键速查表", KeyText: ui.ShortcutText(ui.Cmd, ui.KeySlash)},
	}
}

func (sh *WorkbenchShell) renderShortcutsModal() {
	nav := sh.state.Nav
	if nav == nil {
		return
	}
	ui.Dialog(nav.ShortcutsOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(500), s.MaxWidth(580), s.MaxHeight(560), s.Padding(16), s.Gap(10))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconKeyboard).Style(s.Width(15), s.Height(15), s.TextColor(Semantic.Accent))
				ui.Text("快捷键速查表").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
			iconButton(iconClose, "关闭快捷键速查表", func() {
				nav.ShortcutsOpen.Set(false)
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				lastCat := ""
				for _, item := range workbenchShortcutsList() {
					if item.Category != lastCat {
						lastCat = item.Category
						ui.Text(lastCat).Style(
							s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted),
							s.Padding(8, 2, 2, 2),
						)
					}
					ui.Row().Style(
						s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center),
						s.Padding(5, 8), s.Radius(6), s.Background(Semantic.SubtleBg),
					).Children(func() {
						ui.Text(item.Label).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
						ui.Text(item.KeyText).Style(styleKeycap)
					})
				}
			})
		})
	})
}
