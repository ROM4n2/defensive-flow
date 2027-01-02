package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestRenderMermaidSVGCardAndInvalidFallback(t *testing.T) {
	validSrc := "flowchart TD\n  A[\"起点\"] --> B[\"原生 SVG\"]"
	var ok bool
	var errMsg string
	tt := ui.NewTester(func() {
		ok, errMsg = RenderMermaidSVGCard(validSrc, 1.0)
	}, 640, 480)
	defer tt.Close()
	tt.Frame()
	if !ok || errMsg != "" {
		t.Fatalf("expected Mermaid SVG card success, ok=%v err=%q", ok, errMsg)
	}

	tt.SetDark(true)
	tt.Frame()
	if !ok || errMsg != "" {
		t.Fatalf("expected dark theme Mermaid SVG card success, ok=%v err=%q", ok, errMsg)
	}

	artSt := NewArtifactPreviewState()
	badArt, built := controller.BuildPreviewArtifact("m-bad", "mermaid", "not_a_diagram @@@", 1, false)
	if !built {
		t.Fatal("expected artifact built for invalid mermaid")
	}
	artSt.OpenArtifact(badArt)
	ttBad := ui.NewTester(func() {
		RenderArtifactPreviewTab(artSt, nil, nil)
	}, 480, 640)
	defer ttBad.Close()
	ttBad.Frame()
	if !ttBad.HasText("Mermaid 渲染失败，已回退只读源码") {
		t.Fatalf("expected fallback banner for invalid mermaid, got %v", ttBad.Texts())
	}
}

func TestInlineMermaidBlockStreamingAndPreview(t *testing.T) {
	src := ui.NewSignal("```mermaid\nflowchart TD\n  A[\"甲\"] --> B[\"乙\"]\n")
	var previewed *controller.PreviewArtifact
	opts := markdown.Options{
		Code: map[string]func(b *markdown.CodeBlockView){
			"mermaid": func(b *markdown.CodeBlockView) {
				RenderInlineMermaidBlock(b, func(art controller.PreviewArtifact) {
					cp := art
					previewed = &cp
				})
			},
		},
	}
	tt := ui.NewTester(func() {
		markdown.Stream(src.Get, func() bool { return false }, &opts)
	}, 720, 480)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("Mermaid 图表生成中…") {
		t.Fatalf("expected streaming hint while fence open, got %v", tt.Texts())
	}

	src.Set("```mermaid\nflowchart TD\n  A[\"甲\"] --> B[\"乙\"]\n```\n")
	tt.Advance(2 * time.Second)
	tt.Frame()
	if !tt.HasText("Mermaid") || !tt.HasText("源码") {
		t.Fatalf("expected rendered mermaid toolbar after closing fence, got %v", tt.Texts())
	}
	if err := tt.Click("预览代码块"); err != nil {
		t.Fatalf("click preview button failed: %v", err)
	}
	if previewed == nil || previewed.Kind != controller.ArtifactKindMermaid || !strings.Contains(previewed.Content, "甲") {
		t.Fatalf("unexpected previewed mermaid artifact: %+v", previewed)
	}
}
