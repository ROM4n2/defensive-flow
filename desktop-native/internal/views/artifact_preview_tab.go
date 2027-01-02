package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// RenderArtifactPreviewTab 渲染右侧轻量化产物预览面板（代码/HTML/SVG 只读源码、纯净 Markdown 渲染与 Mermaid 降级摘要）。
func RenderArtifactPreviewTab(st *ArtifactPreviewState, onCopy func(text, label string), onQuoteToSide func(q controller.EvidenceQuote)) {
	if st == nil {
		return
	}
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			items := st.Items.Get()
			if len(items) == 0 {
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(20), s.Gap(8)).Children(func() {
					ui.Icon(iconFile).Style(s.Width(20), s.Height(20), s.TextColor(s.Palette.TextMuted))
					ui.Text("暂无预览产物").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					ui.Text("在聊天回复的代码块标题栏点击「预览」即可在此查看。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				return
			}

			active, ok := st.ActiveArtifact()
			if !ok {
				return
			}

			// 顶部多产物切换条。
			if len(items) > 1 {
				ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Gap(6), s.Wrap(true), stylePanelHeader).Children(func() {
					for _, item := range items {
						selected := item.ID == active.ID
						attrs := []s.Attr{s.Padding(3, 8), s.FontSize(11), s.Radius(6), s.Cursor(s.CursorPointer)}
						if selected {
							attrs = append(attrs,
								s.Background(Semantic.AccentSoft),
								s.TextColor(Semantic.Accent),
								s.BorderWidth(1),
								s.BorderColor(Semantic.AccentBorder),
							)
						} else {
							attrs = append(attrs,
								s.Background(Semantic.SubtleBg),
								s.TextColor(s.Palette.TextMuted),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
								styleRowHover,
							)
						}
						targetID := item.ID
						ui.Button(item.Title).
							Label("切换产物:" + targetID).
							OnClick(func() { st.ActiveID.Set(targetID) }).
							Style(attrs...)
					}
				})
			}

			// 产物元信息与动作栏。
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(8, 10), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6), s.Wrap(true),
				stylePanelHeader,
			).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(active.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1))
					ui.Badge(fmt.Sprintf("%d 行", active.LineCount)).Style(
						s.Background(Semantic.SubtleBg),
						s.TextColor(s.Palette.TextMuted),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					)
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					if onCopy != nil {
						ui.Button("复制").
							Label("复制产物源码").
							OnClick(func() { onCopy(active.Content, "已复制产物源码") }).
							Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6), styleRowHover, s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					}
					if onQuoteToSide != nil {
						ui.Button("引用到旁聊").
							Label("引用产物到旁聊").
							OnClick(func() { onQuoteToSide(QuoteFromArtifact(active)) }).
							Style(styleSoftAccentBtn, s.Padding(3, 8), s.FontSize(11))
					}
				})
			})

			switch active.Kind {
			case controller.ArtifactKindMarkdown:
				ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(12)).Children(func() {
					markdown.View(active.Content, &st.PreviewMDOptions)
				})
			case controller.ArtifactKindMermaid:
				renderMermaidArtifactPreview(st, active)
			default:
				renderCodeArtifactPreview(st, active)
			}
		})
	})
}

func renderMermaidArtifactPreview(st *ArtifactPreviewState, item controller.PreviewArtifact) {
	mode := ui.NewSignal(0) // 0=图形, 1=源码
	zoom := ui.NewSignal[float32](1.0)
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(6), s.Background(Semantic.SubtleBg), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Badge("图类型 · " + item.MermaidType).Style(
						s.Background(Semantic.AccentSoft),
						s.TextColor(Semantic.Accent),
						s.BorderWidth(1),
						s.BorderColor(Semantic.AccentBorder),
					)
					ui.Badge(fmt.Sprintf("节点(约) %d", item.MermaidNodes)).Style(
						s.Background(Semantic.CardBg),
						s.TextColor(s.Palette.Text),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					)
					ui.Badge(fmt.Sprintf("边(约) %d", item.MermaidEdges)).Style(
						s.Background(Semantic.CardBg),
						s.TextColor(s.Palette.Text),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					)
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Segmented(mode, "图形", "源码").Label("Mermaid 预览模式")
					ui.Dynamic(func() {
						if mode.Get() != 0 {
							return
						}
						cur := zoom.Get()
						ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
							ui.Button("-").Label("缩小 Mermaid 图").OnClick(func() {
								zoom.Set(max(float32(0.5), zoom.Peek()-0.25))
							}).Style(s.Padding(2, 6), s.FontSize(11), s.Radius(5))
							ui.Button(fmt.Sprintf("%d%%", int(cur*100+0.5))).Label("重置 Mermaid 缩放").OnClick(func() {
								zoom.Set(1.0)
							}).Style(s.Padding(2, 6), s.FontSize(11), s.Radius(5))
							ui.Button("+").Label("放大 Mermaid 图").OnClick(func() {
								zoom.Set(min(float32(2.0), zoom.Peek()+0.25))
							}).Style(s.Padding(2, 6), s.FontSize(11), s.Radius(5))
						})
					})
				})
			})
		})
		ui.Dynamic(func() {
			if mode.Get() == 1 {
				editor.View(st.EditorFor(item)).Style(s.Grow(1), s.Width(s.Fill))
				return
			}
			scale := zoom.Get()
			if ok, errMsg := RenderMermaidSVGCard(item.Content, scale); !ok {
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Background(Semantic.WarningSoft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(Semantic.WarningBorder)).Children(func() {
						ui.Text("Mermaid 渲染失败，已回退只读源码："+errMsg).Style(s.FontSize(11), s.TextColor(Semantic.WarningText))
					})
					editor.View(st.EditorFor(item)).Style(s.Grow(1), s.Width(s.Fill))
				})
			}
		})
	})
}

func renderCodeArtifactPreview(st *ArtifactPreviewState, item controller.PreviewArtifact) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		lang := strings.ToLower(strings.TrimSpace(item.Language))
		if lang == "html" || lang == "htm" || lang == "svg" {
			ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Background(Semantic.WarningSoft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(Semantic.WarningBorder)).Children(func() {
				ui.Text("安全策略：仅展示只读源码，不执行 HTML/SVG/JS。").Style(s.FontSize(11), s.TextColor(Semantic.WarningText))
			})
		}
		editor.View(st.EditorFor(item)).Style(s.Grow(1), s.Width(s.Fill))
	})
}
