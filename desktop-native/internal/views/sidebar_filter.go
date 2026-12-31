package views

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderSidebarFilterBar() {
	cf := sh.state.ChatFlow
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(2, 8),
			s.Gap(6),
			s.Align(s.Center),
			s.Radius(6),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Icon(iconSearch).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.TextInput(cf.SidebarQuery).
				Placeholder("筛选项目或对话…").
				Label("侧栏搜索框").
				Style(s.Grow(1))
			ui.Dynamic(func() {
				if cf.SidebarQuery.Get() == "" {
					return
				}
				iconButton(iconClose, "清空筛选", func() {
					cf.SidebarQuery.Set("")
				}, s.Padding(2), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
			ui.Segmented(cf.SidebarFilter, "全部", "运行中", "待处理").Label("会话状态筛选")
		})
	})
}
