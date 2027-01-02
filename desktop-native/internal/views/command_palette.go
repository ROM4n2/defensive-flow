package views

import (
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) registerPaletteShortcuts() {
	toggle := func() {
		admin := sh.state.Admin
		next := !admin.PaletteOpen.Peek()
		if next {
			admin.PaletteQuery.Set("")
			admin.PaletteSelectedIdx.Set(0)
			if sh.actions.OnOpenPalette != nil {
				sh.actions.OnOpenPalette()
			}
		}
		admin.PaletteOpen.Set(next)
	}
	ui.Shortcut(ui.Cmd, ui.KeyK, toggle)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyP, toggle)
}

func (sh *WorkbenchShell) filteredPaletteItemsPeek() []controller.PaletteItem {
	admin := sh.state.Admin
	cmds := admin.Extensions.Peek().Commands
	projs := sh.state.Projects.Peek()
	hasProj := sh.state.SelectedRepo.Peek() != "" || sh.state.ActiveSession.Peek() != nil
	hasSess := sh.state.ActiveSession.Peek() != nil
	all := controller.BuildPaletteItems(cmds, projs)
	return controller.FilterPaletteItems(all, admin.PaletteQuery.Peek(), hasProj, hasSess)
}

func (sh *WorkbenchShell) dispatchPaletteItem(item controller.PaletteItem) {
	sh.state.Admin.PaletteOpen.Set(false)
	sh.state.Admin.PaletteQuery.Set("")
	sh.state.Admin.PaletteSelectedIdx.Set(0)
	if item.Kind == controller.PaletteItemProject {
		if sh.actions.OnSelectProject != nil {
			sh.actions.OnSelectProject(item.Repo)
		}
		return
	}
	if sh.actions.OnRunPaletteCommand != nil {
		sh.actions.OnRunPaletteCommand(item.ID)
	}
}

func (sh *WorkbenchShell) renderCommandPalette() {
	admin := sh.state.Admin
	sh.registerPaletteShortcuts()

	var queryInit bool
	ui.Watch(admin.PaletteQuery.Get, func(_, _ string) {
		if !queryInit {
			queryInit = true
			return
		}
		admin.PaletteSelectedIdx.Set(0)
	})

	ui.Dialog(admin.PaletteOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(600), s.MaxWidth(720), s.MaxHeight(520), s.Padding(14), s.Gap(10))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconCommand).Style(s.Width(14), s.Height(14), s.TextColor(Semantic.Accent))
				ui.Text("命令面板").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text("ESC").Style(styleKeycap)
				iconButton(iconClose, "关闭命令面板", func() {
					admin.PaletteOpen.Set(false)
				})
			})
		})

		ui.Row().Style(
			s.Width(s.Fill), s.Padding(4, 10), s.Gap(8), s.Align(s.Center),
			s.Radius(8), s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Icon(iconSearch).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(admin.PaletteQuery).
				Placeholder("搜索命令、设置或切换项目…").
				Label("命令搜索框").
				AutoFocus().
				OnKey(func(k ui.KeyEvent) bool {
					items := sh.filteredPaletteItemsPeek()
					switch k.Key {
					case ui.KeyEscape:
						admin.PaletteOpen.Set(false)
						return true
					case ui.KeyDown:
						if len(items) > 0 {
							admin.PaletteSelectedIdx.Set((admin.PaletteSelectedIdx.Peek() + 1) % len(items))
						}
						return true
					case ui.KeyUp:
						if len(items) > 0 {
							admin.PaletteSelectedIdx.Set((admin.PaletteSelectedIdx.Peek() - 1 + len(items)) % len(items))
						}
						return true
					case ui.KeyEnter:
						if len(items) > 0 {
							idx := admin.PaletteSelectedIdx.Peek()
							if idx < 0 || idx >= len(items) {
								idx = 0
							}
							sh.dispatchPaletteItem(items[idx])
						}
						return true
					default:
						return false
					}
				}).
				Style(s.Grow(1))
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				cmds := admin.Extensions.Get().Commands
				projs := sh.state.Projects.Get()
				hasProj := sh.state.SelectedRepo.Get() != "" || sh.state.ActiveSession.Get() != nil
				hasSess := sh.state.ActiveSession.Get() != nil
				query := admin.PaletteQuery.Get()
				selIdx := admin.PaletteSelectedIdx.Get()

				items := controller.FilterPaletteItems(controller.BuildPaletteItems(cmds, projs), query, hasProj, hasSess)
				if len(items) == 0 {
					ui.Text("未找到匹配的命令或项目").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(12))
					return
				}
				if selIdx < 0 || selIdx >= len(items) {
					selIdx = 0
				}

				ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					lastCat := ""
					for i, item := range items {
						it := item
						if it.Category != lastCat {
							lastCat = it.Category
							ui.Text(lastCat).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Padding(6, 6, 2, 6))
						}
						rowStyle := s.Of(styleRowHover, s.Width(s.Fill), s.Padding(7, 10), s.BorderWidth(1), s.BorderColor(s.Palette.Surface), s.Cursor(s.CursorPointer))
						if i == selIdx {
							rowStyle = s.Of(s.Width(s.Fill), s.Padding(7, 10), s.Radius(6), s.Background(Semantic.AccentSoft), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder), s.Cursor(s.CursorPointer))
						}
						ui.ButtonBase().
							Label("命令项:" + it.ID).
							OnClick(func() { sh.dispatchPaletteItem(it) }).
							Style(rowStyle).
							Children(func() {
								ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
									ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1)).Children(func() {
										if it.Kind == controller.PaletteItemProject {
											ui.Icon(iconFolder).Style(s.Width(13), s.Height(13), s.TextColor(Semantic.Accent))
										} else {
											ui.Icon(iconCommand).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
										}
										ui.Text(it.Title).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
									})
									if it.Kind == controller.PaletteItemProject && it.Repo != "" {
										ui.Text(it.Repo).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
									} else if it.Shortcut != "" {
										ui.Text(it.Shortcut).Style(styleKeycap)
									}
								})
							})
					}
				})
			})
		})
	})
}
