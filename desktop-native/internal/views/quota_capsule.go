package views

import (
	"fmt"
	"math"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const quotaCapsuleBarWidth = 34.0

type quotaCapsuleEntry struct {
	label string
	pct   float64
	stale bool
}

func quotaBarColor(remainingPct float64) s.Color {
	switch {
	case remainingPct < 20:
		return Semantic.Danger
	case remainingPct < 50:
		return Semantic.Warning
	default:
		return Semantic.Success
	}
}

func pickPrimaryQuotaWindow(p workflow.ProviderQuotaSnapshot) (workflow.QuotaWindow, bool) {
	var best workflow.QuotaWindow
	found := false
	for _, w := range p.Windows {
		if !w.Available || w.Disabled {
			continue
		}
		if !found || w.RemainingPct < best.RemainingPct {
			best = w
			found = true
		}
	}
	return best, found
}

func summarizeQuotaCapsule(ov workflow.QuotaOverview) ([]quotaCapsuleEntry, bool) {
	var entries []quotaCapsuleEntry
	anyStale := false
	for _, p := range ov.Providers {
		if p.Status != workflow.QuotaStatusOK && p.Status != workflow.QuotaStatusStale {
			continue
		}
		w, ok := pickPrimaryQuotaWindow(p)
		if !ok {
			continue
		}
		name := p.DisplayName
		if name == "" {
			name = p.Provider
		}
		if p.Provider == workflow.QuotaProviderAntigravity {
			name = "Agy"
		}
		if p.Status == workflow.QuotaStatusStale {
			anyStale = true
		}
		entries = append(entries, quotaCapsuleEntry{
			label: name,
			pct:   workflow.ClampRemainingPct(w.RemainingPct),
			stale: p.Status == workflow.QuotaStatusStale,
		})
		if len(entries) >= 2 {
			break
		}
	}
	return entries, anyStale
}

// renderQuotaCapsule 在侧栏底部渲染 L0 本地订阅额度紧凑胶囊并挂载 L1 明细 Popover。
func (sh *WorkbenchShell) renderQuotaCapsule(qs *QuotaState, actions QuotaActions) {
	renderQuotaCapsule(qs, actions)
}

func renderQuotaCapsule(qs *QuotaState, actions QuotaActions) {
	if qs == nil {
		return
	}
	ui.Dynamic(func() {
		if qs.Hidden.Get() {
			return
		}
		ov := qs.Overview.Get()
		loading := qs.Loading.Get()
		entries, anyStale := summarizeQuotaCapsule(ov)

		bg := Semantic.SubtleBg
		borderW := float32(0)
		border := s.Color{}
		if anyStale {
			bg = Semantic.WarningSoft
			borderW = 1
			border = Semantic.WarningBorder
		}

		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 8, 6, 8)).Children(func() {
			anchor := ui.ButtonBase().
				Label("本地订阅额度").
				Tooltip("点击查看本地只读订阅额度明细与刷新").
				OnClick(func() {
					qs.PopoverOpen.Set(!qs.PopoverOpen.Peek())
				}).
				Style(
					s.Width(s.Fill),
					s.Padding(5, 8),
					s.Gap(6),
					s.Radius(8),
					s.Background(bg),
					s.BorderWidth(borderW),
					s.BorderColor(border),
					s.Justify(s.SpaceBetween),
					s.Align(s.Center),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
				).
				Children(func() {
					if len(entries) == 0 {
						label := "订阅额度"
						if loading {
							label = "额度读取中…"
						}
						ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						ui.Text("查看详情").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						return
					}
					first := entries[0]
					parts := make([]string, 0, len(entries))
					for _, e := range entries {
						txt := fmt.Sprintf("%s %.0f%%", e.label, math.Round(e.pct))
						if e.stale {
							txt += " 旧"
						}
						parts = append(parts, txt)
					}
					summaryColor := s.Palette.Text
					if anyStale {
						summaryColor = Semantic.WarningText
					}
					ui.Text(strings.Join(parts, " · ")).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(summaryColor), s.MaxLines(1), s.Grow(1))

					fillW := float32(math.Round((first.pct / 100.0) * quotaCapsuleBarWidth))
					if fillW < 0 {
						fillW = 0
					}
					if fillW > quotaCapsuleBarWidth {
						fillW = quotaCapsuleBarWidth
					}
					ui.Row().Style(
						s.Width(quotaCapsuleBarWidth),
						s.Height(4),
						s.Radius(2),
						s.Background(Semantic.SubtleBg),
						s.Align(s.Center),
						s.NoShrink(true),
					).Children(func() {
						if fillW > 0 {
							ui.Row().Style(
								s.Width(fillW),
								s.Height(4),
								s.Radius(2),
								s.Background(quotaBarColor(first.pct)),
								s.NoShrink(true),
							)
						}
					})
				})

			renderQuotaPopover(anchor, qs, actions)
		})
	})
}
