package views

import (
	"fmt"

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
		panel.Style(s.Width(580), s.MaxWidth(700), s.MaxHeight(520), s.Padding(12), s.Gap(8), s.Radius(10), s.Background(s.Palette.Surface))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("命令面板").Style(s.FontSize(13), s.FontWeight(s.Semibold))
			ui.Button("ESC").Label("关闭命令面板").OnClick(func() {
				admin.PaletteOpen.Set(false)
			}).Style(s.Padding(2, 6), s.FontSize(10))
		})

		ui.TextInput(admin.PaletteQuery).
			Placeholder("搜索命令、设置或切换项目…").
			Label("命令搜索框").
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
			Style(s.Width(s.Fill))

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
							ui.Text(lastCat).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Padding(4, 6, 1, 6))
						}
						bg := s.Palette.Background
						if i == selIdx {
							bg = jadeBgSoft
						}
						lbl := it.Title
						if it.Kind == controller.PaletteItemProject && it.Repo != "" {
							lbl = fmt.Sprintf("%s  ·  %s", it.Title, it.Repo)
						} else if it.Shortcut != "" {
							lbl = fmt.Sprintf("%s  [%s]", it.Title, it.Shortcut)
						}
						ui.Button(lbl).
							Label("命令项:"+it.ID).
							OnClick(func() { sh.dispatchPaletteItem(it) }).
							Style(s.Width(s.Fill), s.Padding(6, 10), s.FontSize(12), s.Background(bg))
					}
				})
			})
		})
	})
}
