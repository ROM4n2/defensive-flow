package views

import (
	"fmt"
	"math"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const contextPopoverTrackWidth = 220.0

func hasSlashCommand(cmds []workflow.SlashCommand, target string) bool {
	want := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(target)), "/")
	for _, c := range cmds {
		if strings.TrimPrefix(strings.ToLower(strings.TrimSpace(c.Name)), "/") == want {
			return true
		}
	}
	return false
}

func (sh *WorkbenchShell) renderContextTelemetryPopover(anchor ui.Element, snap workflow.SessionControlsSnapshot, activeLane string) {
	popOpen := sh.state.Controls.ContextPopoverOpen
	ui.Popover(anchor, popOpen, func(panel ui.Element) {
		panel.Style(
			styleCardRaised,
			s.Width(280),
			s.Padding(12),
			s.Gap(10),
		)

		text, ratio, tier := contextUsageInfo(snap.Usage)
		proto := ""
		if snap.Telemetry != nil && snap.Telemetry.Protocol != "" {
			proto = strings.ToUpper(snap.Telemetry.Protocol)
		}

		// 顶部标题与协议/Profile 徽章。
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text("会话上下文与遥测").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			if proto != "" {
				ui.Badge(proto).Style(s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
			}
		})

		// 上下文窗口占用区（严格来源于最新 usage_update）。
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			barColor := Semantic.Success
			switch tier {
			case 1, 2:
				barColor = Semantic.Warning
			case 3:
				barColor = Semantic.Danger
			}
			ui.Text(text).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			if tier >= 0 {
				fillW := float32(math.Round(ratio * contextPopoverTrackWidth))
				ui.Row().Style(
					s.Width(s.Fill),
					s.Height(6),
					s.Radius(3),
					s.Background(Semantic.SubtleBg),
					s.Align(s.Center),
				).Children(func() {
					if fillW > 0 {
						ui.Row().Style(
							s.Width(fillW),
							s.Height(6),
							s.Radius(3),
							s.Background(barColor),
						)
					}
				})
				ui.Text("来自最新 usage_update，不累加单轮 Token").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			} else {
				ui.Text("当前 Agent 尚未推送窗口占用数据").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			}
		})

		// 本轮/累计遥测区（仅在有真实上报字段时展示）。
		if tel := snap.Telemetry; tel != nil && (tel.Turns > 0 || tel.LastDurationMs > 0 || tel.TotalTokens > 0 || tel.InputTokens > 0 || tel.OutputTokens > 0) {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(8, 10),
				s.Gap(4),
				s.Radius(6),
				s.Background(Semantic.SubtleBg),
			).Children(func() {
				ui.Text("协议层轮次遥测").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				if tel.Turns > 0 || tel.LastDurationMs > 0 {
					parts := make([]string, 0, 2)
					if tel.Turns > 0 {
						parts = append(parts, fmt.Sprintf("轮次 %d", tel.Turns))
					}
					if d := formatDurationShort(tel.LastDurationMs); d != "" {
						parts = append(parts, "最近耗时 "+d)
					}
					ui.Text(strings.Join(parts, " · ")).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
				}
				var tokParts []string
				if tel.InputTokens > 0 {
					tokParts = append(tokParts, "输入 "+humanTokens(tel.InputTokens))
				}
				if tel.OutputTokens > 0 {
					tokParts = append(tokParts, "输出 "+humanTokens(tel.OutputTokens))
				}
				if tel.CachedReadTokens > 0 {
					tokParts = append(tokParts, "缓存 "+humanTokens(tel.CachedReadTokens))
				}
				if tel.ThoughtTokens > 0 {
					tokParts = append(tokParts, "思考 "+humanTokens(tel.ThoughtTokens))
				}
				if tel.TotalTokens > 0 {
					tokParts = append(tokParts, "总计 "+humanTokens(tel.TotalTokens))
				}
				if len(tokParts) > 0 {
					ui.Text(strings.Join(tokParts, " · ")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
		}

		// 快捷动作区：仅当 Agent 声明 /compact 时显示压缩按钮；主河道支持新建干净对话（>=75% 高亮）。
		canCompact := hasSlashCommand(snap.Commands, "compact") && sh.actions.OnTriggerCompact != nil
		canFresh := activeLane == "main" && sh.actions.OnStartFreshSession != nil
		if canCompact || canFresh {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
				if canCompact {
					st := s.Of(s.Padding(4, 10), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.Text), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					if tier >= 2 {
						st = s.Of(styleSoftAccentBtn, s.Padding(4, 10), s.FontSize(11))
					}
					ui.Button("压缩上下文 (/compact)").Label("压缩上下文 (/compact)").OnClick(func() {
						popOpen.Set(false)
						sh.actions.OnTriggerCompact()
					}).Style(st)
				}
				if canFresh {
					st := s.Of(s.Padding(4, 10), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.Text), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					if tier >= 2 {
						st = s.Of(stylePrimaryBtn, s.Padding(4, 10), s.FontSize(11))
					}
					ui.Button("新建干净对话").Label("新建干净对话").OnClick(func() {
						popOpen.Set(false)
						sh.actions.OnStartFreshSession()
					}).Style(st)
				}
			})
		}
	}, ui.Placement{Side: ui.SideTop, Offset: 6})
}
