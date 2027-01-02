package views

import (
	"fmt"
	"strings"
	"sync"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const maxParsedMermaidSVGCache = 48

type parsedMermaidSVG struct {
	svg *ui.SVG
	w   float32
	h   float32
	err string
}

var parsedMermaidCache = struct {
	mu      sync.Mutex
	entries map[string]parsedMermaidSVG
	order   []string
}{
	entries: make(map[string]parsedMermaidSVG, maxParsedMermaidSVGCache),
}

func isCurrentThemeDark() bool {
	if ctx := ui.Current(); ctx != nil {
		return ctx.Theme().Dark
	}
	return false
}

func parseMermaidSVG(source string, dark bool) parsedMermaidSVG {
	trimmed := strings.TrimSpace(source)
	prefix := "0\x00"
	if dark {
		prefix = "1\x00"
	}
	key := prefix + trimmed

	parsedMermaidCache.mu.Lock()
	if hit, ok := parsedMermaidCache.entries[key]; ok {
		parsedMermaidCache.mu.Unlock()
		return hit
	}
	parsedMermaidCache.mu.Unlock()

	var res parsedMermaidSVG
	raw, err := controller.RenderMermaidSVG(trimmed, dark)
	if err != nil {
		res.err = err.Error()
	} else if svg, perr := ui.ParseSVG([]byte(raw)); perr != nil {
		res.err = perr.Error()
	} else if unsup := svg.Unsupported(); len(unsup) > 0 {
		res.err = fmt.Sprintf("SVG 含未支持元素：%s", strings.Join(unsup, ", "))
	} else {
		w, h := svg.Size()
		if w <= 0 || h <= 0 {
			res.err = "SVG 尺寸无效"
		} else {
			res = parsedMermaidSVG{svg: svg, w: w, h: h}
		}
	}

	parsedMermaidCache.mu.Lock()
	if _, exists := parsedMermaidCache.entries[key]; !exists {
		if len(parsedMermaidCache.order) >= maxParsedMermaidSVGCache {
			evict := parsedMermaidCache.order[0]
			parsedMermaidCache.order = parsedMermaidCache.order[1:]
			delete(parsedMermaidCache.entries, evict)
		}
		parsedMermaidCache.order = append(parsedMermaidCache.order, key)
	}
	parsedMermaidCache.entries[key] = res
	parsedMermaidCache.mu.Unlock()
	return res
}

// RenderMermaidSVGCard 在带横向/纵向滚动的原生卡片内渲染 Mermaid 矢量图；
// 若渲染失败或产出未支持元素，返回 (false, errMsg) 供调用方回退至源码展示。
func RenderMermaidSVGCard(source string, scale float32) (ok bool, errMsg string) {
	if scale <= 0 {
		scale = 1.0
	}
	parsed := parseMermaidSVG(source, isCurrentThemeDark())
	if parsed.svg == nil {
		return false, parsed.err
	}
	dispW := parsed.w * scale
	dispH := parsed.h * scale
	ui.ScrollView().Style(
		s.Width(s.Fill),
		s.Padding(10),
		s.Radius(8),
		s.Background(s.Palette.Surface),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	).ScrollbarAxes(true, true).Children(func() {
		ui.Image(parsed.svg).
			Label("Mermaid 矢量图").
			Style(s.Width(dispW), s.Height(dispH))
	})
	return true, ""
}

// RenderInlineMermaidBlock 渲染 Markdown 消息/文档中的 mermaid 围栏块：
// 流式未闭合时保持源码展示；闭合后默认呈现原生矢量图，支持一键切换「图形 / 源码」、复制与在右侧放大预览。
func RenderInlineMermaidBlock(b *markdown.CodeBlockView, onPreview func(controller.PreviewArtifact)) {
	showSource := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		// CodeBlock 钩子仅执行一次：必须在 ui.Dynamic 内读取 b.Code()/b.Open() 才能跟随流式更新。
		ui.Dynamic(func() {
			code := b.Code()
			open := b.Open()
			if open {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text("Mermaid 图表生成中…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					markdown.DefaultCodeBlock(b)
				})
				return
			}

			srcMode := showSource.Get()
			canPreview := onPreview != nil && controller.ShouldPreviewCodeBlock(b.Info, code, open)

			ui.Row().Style(
				s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6), s.Wrap(true),
			).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Badge("Mermaid").Style(
						s.Background(Semantic.AccentSoft),
						s.TextColor(Semantic.Accent),
						s.BorderWidth(1),
						s.BorderColor(Semantic.AccentBorder),
					)
					toggleLabel := "源码"
					if srcMode {
						toggleLabel = "图形"
					}
					ui.Button(toggleLabel).
						Label("切换 Mermaid 视图").
						OnClick(func() { showSource.Set(!showSource.Peek()) }).
						Style(s.Padding(2, 8), s.FontSize(11), s.Radius(5), s.Cursor(s.CursorPointer), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					b.CopyButton()
					if canPreview {
						ui.Button("预览").
							Label("预览代码块").
							OnClick(func() {
								if art, ok := controller.BuildPreviewArtifact("chat", b.Info, b.Code(), b.SourceLine(), b.Open()); ok {
									onPreview(art)
								}
							}).
							Style(s.Padding(2, 8), s.FontSize(11), s.Radius(5), s.Cursor(s.CursorPointer), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					}
				})
			})

			if srcMode {
				markdown.DefaultCodeBlock(b)
				return
			}
			if ok, errMsg := RenderMermaidSVGCard(code, 1.0); !ok {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					msg := "Mermaid 图形渲染失败，已回退只读源码。"
					if errMsg != "" {
						msg = "Mermaid 图形渲染失败（已回退源码）：" + errMsg
					}
					ui.Text(msg).Style(s.FontSize(11), s.TextColor(Semantic.WarningText))
					markdown.DefaultCodeBlock(b)
				})
			}
		})
	})
}
