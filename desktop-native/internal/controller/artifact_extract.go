package controller

import (
	"fmt"
	"strings"
)

const (
	// ArtifactKindMermaid 标识 Mermaid 图表源码产物。
	ArtifactKindMermaid = "mermaid"
	// ArtifactKindMarkdown 标识较长的 Markdown 文档块产物。
	ArtifactKindMarkdown = "markdown"
	// ArtifactKindCode 标识长代码块或 HTML/SVG 源码产物。
	ArtifactKindCode = "code"

	// MinMarkdownArtifactLines 是 Markdown 代码块进入预览面板的最小行数。
	MinMarkdownArtifactLines = 8
	// MinCodeArtifactLines 是通用代码块进入预览面板的最小行数。
	MinCodeArtifactLines = 12
)

// PreviewArtifact 描述从消息或代码块中提取的可预览轻量产物。
type PreviewArtifact struct {
	ID           string
	MessageID    string
	Kind         string
	Language     string
	Title        string
	Content      string
	LineCount    int
	StartLine    int
	Open         bool
	MermaidType  string
	MermaidNodes int
	MermaidEdges int
}

// ArtifactLineCount 统计源码文本的逻辑行数（统一 CRLF 并忽略末尾多余换行）。
func ArtifactLineCount(code string) int {
	norm := strings.ReplaceAll(code, "\r\n", "\n")
	norm = strings.TrimSuffix(norm, "\n")
	if norm == "" {
		return 0
	}
	return strings.Count(norm, "\n") + 1
}

// NormalizeArtifactLang 规整围栏语言标识（仅取 info string 首词并小写）。
func NormalizeArtifactLang(info string) string {
	fields := strings.Fields(strings.TrimSpace(info))
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}

// ClassifyArtifactKind 按阈值规则判断代码块是否可进入右侧轻量化预览面板。
func ClassifyArtifactKind(info, code string) (kind string, lineCount int, ok bool) {
	lang := NormalizeArtifactLang(info)
	lineCount = ArtifactLineCount(code)
	switch lang {
	case "mermaid":
		return ArtifactKindMermaid, lineCount, true
	case "markdown", "md":
		if lineCount >= MinMarkdownArtifactLines {
			return ArtifactKindMarkdown, lineCount, true
		}
		return "", lineCount, false
	default:
		if lineCount >= MinCodeArtifactLines {
			return ArtifactKindCode, lineCount, true
		}
		return "", lineCount, false
	}
}

// ShouldPreviewCodeBlock 返回代码块是否满足预览门槛（流式未闭合块始终返回 false）。
func ShouldPreviewCodeBlock(info, code string, open bool) bool {
	if open {
		return false
	}
	_, _, ok := ClassifyArtifactKind(info, code)
	return ok
}

// BuildPreviewArtifact 基于语言、内容与闭合状态构造 PreviewArtifact。
func BuildPreviewArtifact(messageID, info, code string, startLine int, open bool) (PreviewArtifact, bool) {
	if open {
		return PreviewArtifact{}, false
	}
	kind, lineCount, ok := ClassifyArtifactKind(info, code)
	if !ok {
		return PreviewArtifact{}, false
	}
	lang := NormalizeArtifactLang(info)
	normCode := strings.TrimSuffix(strings.ReplaceAll(code, "\r\n", "\n"), "\n")
	idPrefix := strings.TrimSpace(messageID)
	if idPrefix == "" {
		idPrefix = "block"
	}
	a := PreviewArtifact{
		ID:        fmt.Sprintf("%s:%s:%d", idPrefix, kind, startLine),
		MessageID: messageID,
		Kind:      kind,
		Language:  lang,
		Content:   normCode,
		LineCount: lineCount,
		StartLine: startLine,
		Open:      false,
	}
	switch kind {
	case ArtifactKindMermaid:
		a.MermaidType, a.MermaidNodes, a.MermaidEdges = AnalyzeMermaid(normCode)
		a.Title = "Mermaid · " + a.MermaidType
	case ArtifactKindMarkdown:
		a.Title = "Markdown 片段"
	default:
		if lang != "" {
			a.Title = strings.ToUpper(lang) + " 代码"
		} else {
			a.Title = "代码块"
		}
	}
	return a, true
}

// ExtractArtifacts 使用纯行扫描状态机提取 Markdown 文本中所有已闭合的可预览产物。
func ExtractArtifacts(messageID, markdownText string) []PreviewArtifact {
	norm := strings.ReplaceAll(markdownText, "\r\n", "\n")
	lines := strings.Split(norm, "\n")

	var (
		out       []PreviewArtifact
		inFence   bool
		fenceChar byte
		fenceLen  int
		fenceInfo string
		startLine int
		buf       []string
	)

	for i, line := range lines {
		lineNo := i + 1
		if !inFence {
			ch, n, info, matched := parseFenceOpen(line)
			if matched {
				inFence = true
				fenceChar = ch
				fenceLen = n
				fenceInfo = info
				startLine = lineNo
				buf = buf[:0]
			}
			continue
		}
		if parseFenceClose(line, fenceChar, fenceLen) {
			content := strings.Join(buf, "\n")
			if art, ok := BuildPreviewArtifact(messageID, fenceInfo, content, startLine, false); ok {
				out = append(out, art)
			}
			inFence = false
			fenceChar = 0
			fenceLen = 0
			fenceInfo = ""
			buf = buf[:0]
			continue
		}
		buf = append(buf, line)
	}
	return out
}

func leadingIndent(line string) (indent int, rest string) {
	for indent < len(line) && line[indent] == ' ' && indent < 3 {
		indent++
	}
	return indent, line[indent:]
}

func parseFenceOpen(line string) (ch byte, count int, info string, ok bool) {
	_, rest := leadingIndent(line)
	if len(rest) < 3 {
		return 0, 0, "", false
	}
	c := rest[0]
	if c != '`' && c != '~' {
		return 0, 0, "", false
	}
	n := 0
	for n < len(rest) && rest[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	after := rest[n:]
	// CommonMark：反引号围栏的 info string 不能包含反引号。
	if c == '`' && strings.ContainsRune(after, '`') {
		return 0, 0, "", false
	}
	return c, n, strings.TrimSpace(after), true
}

func parseFenceClose(line string, fenceChar byte, minLen int) bool {
	_, rest := leadingIndent(line)
	if len(rest) < minLen {
		return false
	}
	n := 0
	for n < len(rest) && rest[n] == fenceChar {
		n++
	}
	if n < minLen {
		return false
	}
	return strings.TrimSpace(rest[n:]) == ""
}

var mermaidArrows = []string{"-.->", "==>", "-->>", "->>", "-->", "---", "<--", "->"}

// AnalyzeMermaid 对 Mermaid 源码做轻量行级结构统计（图类型、估算节点数与边数，不依赖正则或渲染器）。
func AnalyzeMermaid(code string) (diagramType string, nodeCount int, edgeCount int) {
	diagramType = "diagram"
	nodes := make(map[string]bool)
	firstHeader := true
	for _, raw := range strings.Split(strings.ReplaceAll(code, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if firstHeader {
			firstHeader = false
			fields := strings.Fields(line)
			if len(fields) > 0 {
				diagramType = strings.TrimSuffix(fields[0], ";")
			}
			// 支持单行写法：graph LR; A-->B
			if !strings.Contains(line, ";") {
				continue
			}
		}
		for _, stmt := range strings.Split(line, ";") {
			s := strings.TrimSpace(stmt)
			if s == "" || strings.HasPrefix(s, "subgraph") || s == "end" || strings.HasPrefix(s, "classDef") || strings.HasPrefix(s, "style ") {
				continue
			}
			arrow := findFirstArrow(s)
			if arrow == "" {
				continue
			}
			edgeCount++
			left, right, _ := strings.Cut(s, arrow)
			if id := extractMermaidNodeID(left); id != "" {
				nodes[id] = true
			}
			if id := extractMermaidNodeID(right); id != "" {
				nodes[id] = true
			}
		}
	}
	return diagramType, len(nodes), edgeCount
}

func findFirstArrow(s string) string {
	for _, arrow := range mermaidArrows {
		if strings.Contains(s, arrow) {
			return arrow
		}
	}
	return ""
}

func extractMermaidNodeID(part string) string {
	s := strings.TrimSpace(part)
	if s == "" {
		return ""
	}
	// 去除边标签前缀 |label| 与冒号后消息文本。
	if strings.HasPrefix(s, "|") {
		if end := strings.Index(s[1:], "|"); end >= 0 {
			s = strings.TrimSpace(s[end+2:])
		}
	}
	var b strings.Builder
	for i := range len(s) {
		ch := s[i]
		if ch == '[' || ch == '(' || ch == '{' || ch == ':' || ch == ' ' || ch == '\t' || ch == '>' {
			break
		}
		b.WriteByte(ch)
	}
	id := strings.TrimSpace(b.String())
	if id == "" || id == "graph" || id == "flowchart" {
		return ""
	}
	return id
}
