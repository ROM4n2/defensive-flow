package controller

import (
	"strings"
	"testing"
)

func TestExtractArtifactsThresholdsAndUnclosed(t *testing.T) {
	mdShort := strings.Join([]string{
		"```md",
		"1", "2", "3", "4", "5", "6", "7",
		"```",
	}, "\n")
	if got := ExtractArtifacts("m1", mdShort); len(got) != 0 {
		t.Fatalf("expected 7-line md block ignored, got %+v", got)
	}

	mdEight := strings.Join([]string{
		"```markdown",
		"1", "2", "3", "4", "5", "6", "7", "8",
		"```",
	}, "\n")
	if got := ExtractArtifacts("m1", mdEight); len(got) != 1 || got[0].Kind != ArtifactKindMarkdown || got[0].LineCount != 8 {
		t.Fatalf("expected 8-line markdown artifact, got %+v", got)
	}

	codeEleven := "```go\n" + strings.Repeat("fmt.Println()\n", 11) + "```"
	if got := ExtractArtifacts("m1", codeEleven); len(got) != 0 {
		t.Fatalf("expected 11-line code block ignored, got %+v", got)
	}

	codeTwelve := "~~~go\n" + strings.Repeat("fmt.Println()\n", 12) + "~~~"
	if got := ExtractArtifacts("m1", codeTwelve); len(got) != 1 || got[0].Kind != ArtifactKindCode || got[0].Language != "go" {
		t.Fatalf("expected 12-line tilde code artifact, got %+v", got)
	}

	mermaidOne := "```mermaid\nflowchart LR; A-->B\n```"
	gotM := ExtractArtifacts("m2", mermaidOne)
	if len(gotM) != 1 || gotM[0].Kind != ArtifactKindMermaid || gotM[0].MermaidType != "flowchart" || gotM[0].MermaidEdges != 1 || gotM[0].MermaidNodes != 2 {
		t.Fatalf("unexpected mermaid artifact: %+v", gotM)
	}

	unclosed := "```mermaid\nflowchart TD\nA-->B\n"
	if got := ExtractArtifacts("m3", unclosed); len(got) != 0 {
		t.Fatalf("unclosed streaming fence must not be emitted, got %+v", got)
	}
	if ShouldPreviewCodeBlock("mermaid", "flowchart TD\nA-->B", true) {
		t.Fatal("ShouldPreviewCodeBlock must return false when open=true")
	}
}

func TestAnalyzeMermaidStats(t *testing.T) {
	src := strings.Join([]string{
		"%% 注释",
		"flowchart TD",
		"  A[开始] --> B{校验}",
		"  B -->|通过| C(完成)",
		"  B -.-> D[失败]",
	}, "\n")
	typ, nodes, edges := AnalyzeMermaid(src)
	if typ != "flowchart" || nodes != 4 || edges != 3 {
		t.Fatalf("AnalyzeMermaid = (%q, %d, %d), want (flowchart, 4, 3)", typ, nodes, edges)
	}
}
