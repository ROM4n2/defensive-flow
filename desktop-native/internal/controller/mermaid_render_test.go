package controller

import (
	"strings"
	"testing"
)

func TestRenderMermaidSVGBasicAndTheme(t *testing.T) {
	samples := []struct {
		name string
		src  string
	}{
		{
			name: "flowchart_zh",
			src:  "flowchart TD\n  A[\"输入\"] --> B[\"原生 SVG\"]\n  B --> C[\"回退源码\"]",
		},
		{
			name: "sequence_zh",
			src:  "sequenceDiagram\n  participant U as 开发者\n  participant G as 工作台\n  U->>G: 打开预览\n  G-->>U: 返回矢量图",
		},
		{
			name: "state_zh",
			src:  "stateDiagram-v2\n  [*] --> 待处理\n  待处理 --> 完成",
		},
	}

	for _, tc := range samples {
		t.Run(tc.name, func(t *testing.T) {
			lightSVG, err := RenderMermaidSVG(tc.src, false)
			if err != nil {
				t.Fatalf("light render failed: %v", err)
			}
			if !strings.Contains(lightSVG, "<svg") || !strings.Contains(lightSVG, "</svg>") {
				t.Fatalf("unexpected svg output: %q", lightSVG[:min(len(lightSVG), 120)])
			}
			// 重复渲染应命中缓存并返回一致输出。
			cachedSVG, err := RenderMermaidSVG(tc.src, false)
			if err != nil || cachedSVG != lightSVG {
				t.Fatalf("expected deterministic cached SVG, err=%v", err)
			}
			darkSVG, err := RenderMermaidSVG(tc.src, true)
			if err != nil {
				t.Fatalf("dark render failed: %v", err)
			}
			if !strings.Contains(darkSVG, "<svg") {
				t.Fatalf("unexpected dark svg output")
			}
		})
	}
}

func TestRenderMermaidSVGGuards(t *testing.T) {
	if _, err := RenderMermaidSVG("   \n\t ", false); err == nil {
		t.Fatal("expected error for empty mermaid source")
	}
	oversized := "flowchart TD\n" + strings.Repeat("A-->B\n", (maxMermaidSourceBytes/6)+10)
	if _, err := RenderMermaidSVG(oversized, false); err == nil {
		t.Fatal("expected error for oversized mermaid source")
	}
	if _, err := RenderMermaidSVG("not_a_valid_diagram_type @@@ !!!", false); err == nil {
		t.Fatal("expected error for invalid mermaid syntax")
	}
}
