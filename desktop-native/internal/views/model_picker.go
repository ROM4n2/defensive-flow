package views

import (
	"slices"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func dedupeModelChoices(choices []workflow.ConfigOptionChoice) []workflow.ConfigOptionChoice {
	seen := make(map[string]bool, len(choices))
	out := make([]workflow.ConfigOptionChoice, 0, len(choices))
	for _, c := range choices {
		if c.Value == "" || seen[c.Value] {
			continue
		}
		seen[c.Value] = true
		if c.Name == "" {
			c.Name = c.Value
		}
		out = append(out, c)
	}
	return out
}

func (sh *WorkbenchShell) renderModelPickerTrigger(cfg workflow.SessionConfigOption, disabled bool) {
	ctrl := sh.state.Controls
	choices := dedupeModelChoices(cfg.Options)
	curName := cfg.CurrentValue
	for _, c := range choices {
		if c.Value == cfg.CurrentValue {
			curName = c.Name
			break
		}
	}
	if curName == "" {
		curName = "选择模型"
	}
	ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(configOptionLabel(cfg)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
		ui.ButtonBase().
			Label("原生配置:" + cfg.ID).
			Disabled(disabled).
			OnClick(func() {
				ctrl.ModelPickerConfigID.Set(cfg.ID)
				ctrl.ModelPickerQuery.Set("")
				ctrl.ModelPickerOpen.Set(true)
			}).
			Style(
				styleRowHover, s.Padding(4, 9), s.Gap(6), s.Align(s.Center), s.Radius(6), s.NoShrink(true),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Cursor(s.CursorPointer),
			).
			Children(func() {
				ui.Text(curName).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.MaxLines(1), s.NoShrink(true))
				ui.Icon(iconChevronDown).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
	})
}

func resolveModelPickerTarget(snap workflow.SessionControlsSnapshot, cfgID string) *workflow.SessionConfigOption {
	for i := range snap.ConfigOptions {
		if snap.ConfigOptions[i].ID == cfgID || (cfgID == "" && (snap.ConfigOptions[i].Category == "model" || snap.ConfigOptions[i].ID == "model")) {
			return &snap.ConfigOptions[i]
		}
	}
	return nil
}

func orderedModelGroups(choices []workflow.ConfigOptionChoice, query string, favs []string) (favItems []workflow.ConfigOptionChoice, restOrder []string, grouped map[string][]workflow.ConfigOptionChoice, flat []workflow.ConfigOptionChoice) {
	matched := controller.FilterModelChoices(choices, query)
	grouped = make(map[string][]workflow.ConfigOptionChoice)
	for _, c := range matched {
		if slices.Contains(favs, c.Value) {
			favItems = append(favItems, c)
			continue
		}
		if _, seen := grouped[c.Group]; !seen {
			restOrder = append(restOrder, c.Group)
		}
		grouped[c.Group] = append(grouped[c.Group], c)
	}
	flat = make([]workflow.ConfigOptionChoice, 0, len(matched))
	flat = append(flat, favItems...)
	for _, g := range restOrder {
		flat = append(flat, grouped[g]...)
	}
	return favItems, restOrder, grouped, flat
}

func (sh *WorkbenchShell) renderModelPickerDialog() {
	ctrl := sh.state.Controls
	selectedIdx := ui.NewSignal(0)
	var queryInit bool
	ui.Watch(ctrl.ModelPickerQuery.Get, func(_, _ string) {
		if !queryInit {
			queryInit = true
			return
		}
		selectedIdx.Set(0)
	})
	var openInit bool
	ui.Watch(ctrl.ModelPickerOpen.Get, func(open, _ bool) {
		if !openInit {
			openInit = true
			return
		}
		if open {
			selectedIdx.Set(0)
		}
	})

	ui.Dialog(ctrl.ModelPickerOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(480), s.MaxWidth(560), s.MaxHeight(560), s.Padding(14), s.Gap(10))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("选择模型").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			iconButton(iconClose, "关闭模型选择器", func() {
				ctrl.ModelPickerOpen.Set(false)
			})
		})

		ui.TextInput(ctrl.ModelPickerQuery).
			Placeholder("搜索模型名称或 ID…").
			Label("搜索模型").
			AutoFocus().
			OnKey(func(k ui.KeyEvent) bool {
				snap := ctrl.Snapshot.Peek()
				target := resolveModelPickerTarget(snap, ctrl.ModelPickerConfigID.Peek())
				if k.Key == ui.KeyEscape {
					ctrl.ModelPickerOpen.Set(false)
					return true
				}
				if target == nil {
					return false
				}
				_, _, _, flat := orderedModelGroups(dedupeModelChoices(target.Options), ctrl.ModelPickerQuery.Peek(), ctrl.FavoriteModels.Peek())
				switch k.Key {
				case ui.KeyDown:
					if len(flat) > 0 {
						selectedIdx.Set((selectedIdx.Peek() + 1) % len(flat))
					}
					return true
				case ui.KeyUp:
					if len(flat) > 0 {
						selectedIdx.Set((selectedIdx.Peek() - 1 + len(flat)) % len(flat))
					}
					return true
				case ui.KeyEnter:
					if len(flat) > 0 {
						idx := selectedIdx.Peek()
						if idx < 0 || idx >= len(flat) {
							idx = 0
						}
						ctrl.ModelPickerOpen.Set(false)
						if sh.actions.OnSetConfigOption != nil {
							sh.actions.OnSetConfigOption(target.ID, flat[idx].Value)
						}
					}
					return true
				default:
					return false
				}
			}).
			Style(s.Width(s.Fill))

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				snap := ctrl.Snapshot.Get()
				cfgID := ctrl.ModelPickerConfigID.Get()
				query := ctrl.ModelPickerQuery.Get()
				favs := ctrl.FavoriteModels.Get()
				curSel := selectedIdx.Get()

				target := resolveModelPickerTarget(snap, cfgID)
				if target == nil {
					ui.Text("当前会话未声明可切换的模型列表。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}

				favItems, restOrder, grouped, flat := orderedModelGroups(dedupeModelChoices(target.Options), query, favs)
				if len(flat) == 0 {
					ui.Text("没有匹配的模型。").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8))
					return
				}
				if curSel < 0 || curSel >= len(flat) {
					curSel = 0
				}

				flatPos := 0
				renderGroup := func(header string, items []workflow.ConfigOptionChoice) {
					if len(items) == 0 {
						return
					}
					if header != "" {
						ui.Text(header).Style(
							s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted),
							s.Padding(6, 4, 2, 4),
						)
					}
					for _, c := range items {
						item := c
						isActive := item.Value == target.CurrentValue
						isFocused := flatPos == curSel
						flatPos++
						isFav := slices.Contains(favs, item.Value)
						rowBg := s.Color{}
						if isActive {
							rowBg = Semantic.AccentSoft
						} else if isFocused {
							rowBg = s.Palette.SurfaceHover
						}
						rowAttrs := []s.Attr{
							s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6),
							s.Padding(3, 6), s.Radius(6), s.Background(rowBg), styleRowHover,
						}
						if isFocused {
							rowAttrs = append(rowAttrs, s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder))
						}
						ui.Row().Style(rowAttrs...).Children(func() {
							ui.ButtonBase().
								Label(item.Name).
								OnClick(func() {
									ctrl.ModelPickerOpen.Set(false)
									if sh.actions.OnSetConfigOption != nil {
										sh.actions.OnSetConfigOption(target.ID, item.Value)
									}
								}).
								Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Start), s.Gap(6), s.Padding(3, 2), s.Cursor(s.CursorPointer)).
								Children(func() {
									nameColor := s.Palette.Text
									if isActive {
										nameColor = Semantic.Accent
									}
									ui.Text(item.Name).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(nameColor), s.MaxLines(1))
									if item.Name != item.Value {
										ui.Text(item.Value).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
									}
								})
							star := "☆"
							starColor := s.Palette.TextMuted
							if isFav {
								star = "★"
								starColor = Semantic.WarningText
							}
							ui.ButtonBase().
								Label("收藏模型:" + item.Value).
								Tooltip("收藏/取消收藏").
								OnClick(func() {
									if sh.actions.OnToggleFavoriteModel != nil {
										sh.actions.OnToggleFavoriteModel(item.Value)
									}
								}).
								Style(s.Padding(3, 6), s.Radius(4), s.Cursor(s.CursorPointer), s.NoShrink(true)).
								Children(func() {
									ui.Text(star).Style(s.FontSize(13), s.TextColor(starColor))
								})
						})
					}
				}

				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					renderGroup("已收藏", favItems)
					for _, g := range restOrder {
						hdr := g
						if hdr == "" && len(favItems) > 0 {
							hdr = "全部模型"
						}
						renderGroup(hdr, grouped[g])
					}
				})
			})
		})
	})
}
