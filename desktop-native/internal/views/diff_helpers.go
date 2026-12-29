package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/editor"
)

func truncateRunes(text string, limit int) string {
	r := []rune(strings.TrimSpace(text))
	if limit <= 0 || len(r) <= limit {
		return string(r)
	}
	if limit == 1 {
		return "…"
	}
	return string(r[:limit-1]) + "…"
}

// formatDiffCommitLabel 将提交 SHA 格式化为可读的短哈希 + 分支/支流 + 提交标题。
func formatDiffCommitLabel(sha string, nodeMap map[string]app.GitGraphNode, tribMap map[string]string) string {
	sha = strings.TrimSpace(sha)
	short := truncateRunes(sha, 7)
	if len([]rune(sha)) > 7 {
		short = string([]rune(sha)[:7])
	}
	node, hasNode := nodeMap[sha]
	if hasNode && strings.TrimSpace(node.ShortSHA) != "" {
		short = strings.TrimSpace(node.ShortSHA)
	}
	tribTitle := strings.TrimSpace(tribMap[sha])
	prefix := short
	if tribTitle != "" {
		prefix = "[支流] " + short
	}
	if hasNode {
		if len(node.Refs) > 0 && strings.TrimSpace(node.Refs[0]) != "" {
			prefix += " (" + truncateRunes(node.Refs[0], 14) + ")"
		}
		if subj := strings.TrimSpace(node.Subject); subj != "" {
			return prefix + " · " + truncateRunes(subj, 34)
		}
	}
	if tribTitle != "" {
		return prefix + " · " + truncateRunes(tribTitle, 30)
	}
	return prefix
}

func splitPatchByFile(patch string) map[string]editor.FilePatch {
	out := make(map[string]editor.FilePatch)
	if strings.TrimSpace(patch) == "" {
		return out
	}
	parsed, err := editor.ParsePatch(patch)
	if err != nil {
		return out
	}
	for _, fp := range parsed {
		key := strings.TrimSpace(fp.NewName)
		if key == "" {
			key = strings.TrimSpace(fp.OldName)
		}
		if key != "" {
			out[key] = fp
		}
	}
	return out
}

// filterPatchByExactFile 使用 editor.ParsePatch 精确路径匹配，严防 foo.ts 误混入 foo.tsx。
func filterPatchByExactFile(patch, filePath string) string {
	target := strings.TrimSpace(filePath)
	if strings.TrimSpace(patch) == "" || target == "" {
		return patch
	}
	parsed, err := editor.ParsePatch(patch)
	if err != nil {
		return ""
	}
	for _, fp := range parsed {
		if fp.NewName == target || fp.OldName == target {
			return fp.Format()
		}
	}
	return ""
}

func diffStatusBadge(status string, untracked bool) string {
	if untracked || status == "?" {
		return "?"
	}
	s := strings.ToUpper(strings.TrimSpace(status))
	switch {
	case strings.HasPrefix(s, "A"):
		return "A"
	case strings.HasPrefix(s, "D"):
		return "D"
	case strings.HasPrefix(s, "R"):
		return "R"
	default:
		return "M"
	}
}

func diffStatusBadgeStyle(status string, untracked bool) s.Attr {
	switch diffStatusBadge(status, untracked) {
	case "A":
		return s.Of(s.Background(Semantic.SuccessSoft), s.TextColor(Semantic.Success))
	case "D":
		return s.Of(s.Background(Semantic.DangerSoft), s.TextColor(Semantic.Danger))
	case "R":
		return s.Of(s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent))
	case "?":
		return s.Of(s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	default:
		return s.Of(s.Background(Semantic.WarningSoft), s.TextColor(Semantic.WarningText))
	}
}

func patchEstimatedHeight(fp editor.FilePatch) float32 {
	lines := 0
	for _, h := range fp.Hunks {
		lines += len(h.Lines) + 1
	}
	h := float32(lines)*20 + 42
	if h < 140 {
		h = 140
	}
	if h > 420 {
		h = 420
	}
	return h
}

func buildDiffQuote(filePath, candidateSHA string, fp editor.FilePatch, sel editor.DiffLineRange, hasSel bool) controller.EvidenceQuote {
	side := "new"
	if hasSel && sel.Side == editor.DiffOld {
		side = "old"
	}
	var snippetLines []string
	startLine, endLine := 0, 0
	// MyGo editor.DiffState.SetPatch 构造 0-based 合成缓冲：SelectedLines/OnGutterButton 返回 0-based 合成行号。
	oldBuf, newBuf := 0, 0
	for _, h := range fp.Hunks {
		oldLn := h.OldStart
		newLn := h.NewStart
		for _, ln := range h.Lines {
			if ln == "" || strings.HasPrefix(ln, "\\") {
				continue
			}
			prefix := ln[0]
			if hasSel {
				match := false
				matchedFileLn := 0
				if sel.Side == editor.DiffOld && (prefix == ' ' || prefix == '-') {
					match = oldBuf >= sel.Start && oldBuf <= sel.End
					matchedFileLn = oldLn
				} else if sel.Side != editor.DiffOld && (prefix == ' ' || prefix == '+') {
					match = newBuf >= sel.Start && newBuf <= sel.End
					matchedFileLn = newLn
				}
				if match {
					snippetLines = append(snippetLines, ln)
					if startLine == 0 || matchedFileLn < startLine {
						startLine = matchedFileLn
					}
					if matchedFileLn > endLine {
						endLine = matchedFileLn
					}
				}
			} else {
				snippetLines = append(snippetLines, ln)
			}
			switch prefix {
			case '-':
				oldLn++
				oldBuf++
			case '+':
				newLn++
				newBuf++
			default:
				oldLn++
				newLn++
				oldBuf++
				newBuf++
			}
		}
	}
	if !hasSel && len(fp.Hunks) > 0 {
		startLine = fp.Hunks[0].NewStart
		if startLine <= 0 {
			startLine = fp.Hunks[0].OldStart
		}
		if len(snippetLines) > controller.MaxQuoteLines {
			endLine = startLine + controller.MaxQuoteLines - 1
		} else if len(snippetLines) > 0 {
			endLine = startLine + len(snippetLines) - 1
		}
	}
	return controller.EvidenceQuote{
		ID:           fmt.Sprintf("diff:%s:%s:%s:%d-%d", filePath, side, controller.ShortQuoteSHA(candidateSHA), startLine, endLine),
		Source:       controller.QuoteSourceDiff,
		Path:         filePath,
		Side:         side,
		StartLine:    startLine,
		EndLine:      endLine,
		CandidateSHA: candidateSHA,
		Snippet:      strings.Join(snippetLines, "\n"),
	}
}
