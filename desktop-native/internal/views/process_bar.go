package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func formatDurationSec(ms int64) string {
	if ms <= 0 {
		return ""
	}
	if ms >= 10000 {
		return fmt.Sprintf("%.0fs", float64(ms)/1000.0)
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000.0)
}

func toolLabel(t app.SessionToolEvent) string {
	for _, v := range []string{t.Title, t.Path, t.Summary, t.Kind} {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return "tool"
}

func toolDetail(t app.SessionToolEvent) string {
	if strings.TrimSpace(t.Detail) != "" {
		return t.Detail
	}
	var parts []string
	if t.Path != "" {
		parts = append(parts, "路径: "+t.Path)
	}
	if t.Summary != "" {
		parts = append(parts, t.Summary)
	}
	if t.Status != "" {
		parts = append(parts, "状态: "+t.Status)
	}
	if len(parts) == 0 {
		return "（无详细输出）"
	}
	return strings.Join(parts, "\n")
}

// renderExecutionProcessBar 按 messageID 独立持有展开与工具选中状态，绝不被流式 delta 冲开。
func (sh *WorkbenchShell) renderExecutionProcessBar(
	messageID string,
	thinkingFn func() string,
	thinkingMs int64,
	toolsFn func() []app.SessionToolEvent,
	live bool,
	hasBodyFn func() bool,
) {
	ui.Dynamic(func() {
		thinking := thinkingFn()
		tools := toolsFn()
		hasBody := hasBodyFn()
		hasThinking := strings.TrimSpace(thinking) != ""
		visible := tools
		if len(visible) > 24 {
			visible = visible[len(visible)-24:]
		}
		hasTools := len(visible) > 0
		if !hasThinking && !hasTools {
			return
		}

		open := sh.state.ProcessBarOpen.Get()[messageID]
		selIdx, hasSel := sh.state.ProcessBarToolIdx.Get()[messageID]
		if !hasSel {
			selIdx = -1
		}

		dur := formatDurationSec(thinkingMs)
		var parts []string
		if hasThinking {
			switch {
			case dur != "":
				parts = append(parts, "思考 "+dur)
			case live && !hasBody:
				parts = append(parts, "思考中…")
			default:
				parts = append(parts, "含思考")
			}
		}
		if hasTools {
			parts = append(parts, fmt.Sprintf("%d 次工具", len(tools)))
		}
		ticker := ""
		if live && !open {
			if hasTools {
				ticker = toolLabel(visible[len(visible)-1])
			} else if hasThinking && !hasBody {
				ticker = "正在分析上下文…"
			}
		}

		ui.Column().Style(
			s.Width(s.Fill),
			s.Radius(8),
			s.Background(Semantic.SubtleBg),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			chevron := iconChevronRight
			if open {
				chevron = iconChevronDown
			}
			ui.Row().
				Label("执行过程:"+messageID).
				OnClick(func() { sh.state.ToggleProcessBar(messageID) }).
				Style(
					styleRowHover,
					s.Width(s.Fill),
					s.Padding(6, 10),
					s.Gap(6),
					s.Align(s.Center),
					s.Cursor(s.CursorPointer),
				).Children(func() {
				ui.Icon(chevron).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
				ui.Text("执行过程").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				ui.Text(strings.Join(parts, " · ")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				if ticker != "" {
					ui.Text(ticker).Style(s.FontSize(11), s.MaxLines(1), s.TextColor(Semantic.Accent), s.Grow(1))
				}
			})

			if !open {
				return
			}
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(8, 10, 10, 10),
				s.Gap(6),
				s.BorderWidth(1, 0, 0, 0),
				s.BorderColor(s.Palette.Border),
			).Children(func() {
				if hasThinking {
					lbl := "思考过程"
					if dur != "" {
						lbl += "（" + dur + "）"
					}
					ui.Text(lbl).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
					ui.Text(thinking).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
				}
				if hasTools {
					lbl := "工具调用（点击查看详情）"
					if len(tools) > 24 {
						lbl = fmt.Sprintf("工具调用（仅展示最近 24/%d 条）", len(tools))
					}
					ui.Text(lbl).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
					ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
						for idx, tool := range visible {
							i := idx
							tItem := tool
							isErr := tItem.Kind == "permission_denied" || tItem.Status == "failed" || tItem.Status == "error"
							pillStyle := s.Of(
								s.Padding(2, 8),
								s.FontSize(11),
								s.Radius(6),
								s.Background(Semantic.CardBg),
								s.TextColor(s.Palette.Text),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
							)
							if isErr {
								pillStyle = s.Of(
									s.Padding(2, 8),
									s.FontSize(11),
									s.Radius(6),
									s.Background(Semantic.DangerSoft),
									s.TextColor(Semantic.Danger),
									s.BorderWidth(1),
									s.BorderColor(Semantic.DangerBorder),
								)
							} else if selIdx == i {
								pillStyle = s.Of(
									s.Padding(2, 8),
									s.FontSize(11),
									s.Radius(6),
									s.Background(Semantic.AccentSoft),
									s.TextColor(Semantic.Accent),
									s.BorderWidth(1),
									s.BorderColor(Semantic.AccentBorder),
								)
							}
							ui.Button(toolLabel(tItem)).
								OnClick(func() { sh.state.SelectProcessTool(messageID, i) }).
								Style(pillStyle)
						}
					})
					if selIdx >= 0 && selIdx < len(visible) {
						ui.Text(toolDetail(visible[selIdx])).Style(
							s.FontSize(11),
							s.Padding(8, 10),
							s.Radius(6),
							s.Background(Semantic.CardBg),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
							s.TextColor(s.Palette.Text),
						)
					}
				}
			})
		})
	})
}
