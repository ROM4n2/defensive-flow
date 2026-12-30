package views

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func configOptionOrder(opt workflow.SessionConfigOption) int {
	switch {
	case opt.Category == "model" || opt.ID == "model":
		return 0
	case opt.Category == "thought_level" || opt.ID == "thought_level":
		return 1
	case opt.Category == "mode" || opt.ID == "mode":
		return 2
	case opt.ID == "speed" || strings.EqualFold(opt.Name, "speed"):
		return 3
	case opt.ID == "collaboration_mode" || strings.EqualFold(opt.Name, "collaboration mode"):
		return 4
	default:
		return 5
	}
}

func configOptionLabel(opt workflow.SessionConfigOption) string {
	switch {
	case opt.Category == "model" || opt.ID == "model":
		return "模型"
	case opt.Category == "thought_level" || opt.ID == "thought_level":
		return "思考"
	case opt.Category == "mode" || opt.ID == "mode":
		return "模式"
	case opt.ID == "speed" || strings.EqualFold(opt.Name, "speed"):
		return "速度"
	case opt.ID == "collaboration_mode" || strings.EqualFold(opt.Name, "collaboration mode"):
		return "协作"
	case opt.Name != "":
		return opt.Name
	default:
		return opt.ID
	}
}

func (sh *WorkbenchShell) renderComposerControls(sessionID, activeLane string) {
	laneKey := sessionID + ":" + activeLane
	isMain := activeLane == "main"

	ui.Dynamic(func() {
		snap := sh.state.Controls.Snapshot.Get()
		busy := sh.state.Controls.Busy.Get()
		sending := sh.state.MainSending.Get()[sessionID]
		if !isMain {
			sending = sh.state.TribSending.Get()[laneKey]
		}
		if !snap.Connected {
			return
		}

		// 排序并仅渲染 Agent 实际声明的 select 配置项。
		opts := slices.Clone(snap.ConfigOptions)
		slices.SortStableFunc(opts, func(a, b workflow.SessionConfigOption) int {
			return cmp.Compare(configOptionOrder(a), configOptionOrder(b))
		})
		hasModeOpt := false
		for _, opt := range opts {
			if len(opt.Options) == 0 {
				continue
			}
			if opt.ID == "mode" || opt.Category == "mode" {
				hasModeOpt = true
			}
			cfg := opt
			values := make([]string, 0, len(cfg.Options))
			labels := make(map[string]string, len(cfg.Options))
			seen := make(map[string]bool, len(cfg.Options))
			for _, ch := range cfg.Options {
				if ch.Value == "" || seen[ch.Value] {
					continue
				}
				seen[ch.Value] = true
				values = append(values, ch.Value)
				if ch.Name != "" {
					labels[ch.Value] = ch.Name
				} else {
					labels[ch.Value] = ch.Value
				}
			}
			if len(values) == 0 {
				continue
			}
			if cfg.Category == "model" || cfg.ID == "model" {
				sh.renderModelPickerTrigger(cfg, sending || busy)
				continue
			}
			curVal := cfg.CurrentValue
			optSig := ui.NewSignal(curVal)
			ui.Watch(optSig.Get, func(next, _ string) {
				if next == "" || next == curVal {
					return
				}
				if sh.actions.OnSetConfigOption != nil {
					sh.actions.OnSetConfigOption(cfg.ID, next)
				}
			})
			labelText := configOptionLabel(cfg)
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(labelText).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
				ui.SelectNamed(optSig, values, func(v string) string {
					if l := labels[v]; l != "" {
						return l
					}
					return v
				}).Disabled(sending || busy).Label("原生配置:" + cfg.ID)
			})
		}

		// 若无 mode configOption 但存在 legacy modes，补一个模式下拉。
		if !hasModeOpt && len(snap.AvailableModes) > 0 {
			values := make([]string, 0, len(snap.AvailableModes))
			labels := make(map[string]string, len(snap.AvailableModes))
			seen := make(map[string]bool, len(snap.AvailableModes))
			for _, m := range snap.AvailableModes {
				if m.Value == "" || seen[m.Value] {
					continue
				}
				seen[m.Value] = true
				values = append(values, m.Value)
				if m.Name != "" {
					labels[m.Value] = m.Name
				} else {
					labels[m.Value] = m.Value
				}
			}
			if len(values) > 0 {
				curMode := snap.CurrentMode
				modeSig := ui.NewSignal(curMode)
				ui.Watch(modeSig.Get, func(next, _ string) {
					if next == "" || next == curMode {
						return
					}
					if sh.actions.OnSetMode != nil {
						sh.actions.OnSetMode(next)
					}
				})
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text("模式").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
					ui.SelectNamed(modeSig, values, func(v string) string {
						if l := labels[v]; l != "" {
							return l
						}
						return v
					}).Disabled(sending || busy).Label("原生模式")
				})
			}
		}
	})
}

func (sh *WorkbenchShell) renderComposerContextFooter(activeLane string) {
	ui.Dynamic(func() {
		snap := sh.state.Controls.Snapshot.Get()
		loading := sh.state.Controls.Loading.Get()
		if loading && !snap.Connected {
			ui.Text("连接中…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
			return
		}
		if !snap.Connected {
			return
		}
		sh.renderContextUsageAnchor(snap, activeLane)
	})
}
