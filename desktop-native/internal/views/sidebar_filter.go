package views

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) sidebarHasActiveOrAttention() bool {
	for _, busy := range sh.state.MainSending.Get() {
		if busy {
			return true
		}
	}
	for _, busy := range sh.state.TribSending.Get() {
		if busy {
			return true
		}
	}
	for _, perms := range sh.state.Controls.PendingPermsBySession.Get() {
		if len(perms) > 0 {
			return true
		}
	}
	return len(sh.state.ChatFlow.BackgroundAttention.Get()) > 0
}

func (sh *WorkbenchShell) renderSidebarFilterBar() {
	cf := sh.state.ChatFlow
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(2, 8),
			s.Gap(4),
			s.Align(s.Center),
			s.Radius(8),
			s.Background(Semantic.SubtleBg),
		).Children(func() {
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
			iconButton(iconSearch, "跨会话全文搜索", func() {
				if sh.state.Nav != nil {
					sh.state.Nav.SessionSearchOpen.Set(true)
					if sh.actions.OnOpenSessionSearch != nil {
						sh.actions.OnOpenSessionSearch()
					}
				}
			}, s.Padding(2), s.TextColor(s.Palette.TextMuted)).Tooltip("跨会话全文搜索 (" + ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyF) + ")")
		})
		// 三段状态筛选器仅在有筛选条件或存在运行中/待处理会话时按需显现，保持常态侧栏安静。
		ui.Dynamic(func() {
			show := cf.SidebarFilter.Get() != 0 ||
				strings.TrimSpace(cf.SidebarQuery.Get()) != "" ||
				sh.sidebarHasActiveOrAttention()
			if !show {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
				ui.Segmented(cf.SidebarFilter, "全部", "运行中", "待处理").Label("会话状态筛选")
			})
		})
	})
}
