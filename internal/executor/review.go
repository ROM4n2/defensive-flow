package executor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type rawReviewPayload struct {
	Verdict string                 `json:"verdict"`
	Summary string                 `json:"summary"`
	Issues  []workflow.ReviewIssue `json:"issues,omitempty"`
}

// ParseReviewOutput 严格解析 Reviewer 返回的结构化 JSON 评审结论。
// 支持裸 JSON 或 ```json 代码块；缺失字段、未知键或脏文本均返回错误（由上层归类为协议故障）。
func ParseReviewOutput(text string, attempt int, candidate, reviewerProfile string) (workflow.ReviewReport, error) {
	jsonStr := extractJSONObject(text)
	if jsonStr == "" {
		return workflow.ReviewReport{}, fmt.Errorf("executor: review output contains no JSON object")
	}
	dec := json.NewDecoder(bytes.NewBufferString(jsonStr))
	dec.DisallowUnknownFields()
	var payload rawReviewPayload
	if err := dec.Decode(&payload); err != nil {
		return workflow.ReviewReport{}, fmt.Errorf("executor: invalid review JSON: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return workflow.ReviewReport{}, fmt.Errorf("executor: trailing content in review JSON")
	}
	rep := workflow.ReviewReport{
		Attempt:         attempt,
		Candidate:       candidate,
		ReviewerProfile: reviewerProfile,
		Verdict:         strings.TrimSpace(payload.Verdict),
		Summary:         strings.TrimSpace(payload.Summary),
		Issues:          payload.Issues,
	}
	if err := workflow.ValidateReviewReport(rep); err != nil {
		return workflow.ReviewReport{}, fmt.Errorf("executor: invalid review report: %w", err)
	}
	return rep, nil
}

func extractJSONObject(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") {
		return trimmed
	}
	// 优先从 fenced code block 提取 JSON。
	for _, fence := range []string{"```json", "```JSON", "```"} {
		idx := strings.Index(trimmed, fence)
		if idx < 0 {
			continue
		}
		rest := trimmed[idx+len(fence):]
		end := strings.Index(rest, "```")
		if end < 0 {
			continue
		}
		candidate := strings.TrimSpace(rest[:end])
		if strings.HasPrefix(candidate, "{") && strings.HasSuffix(candidate, "}") {
			return candidate
		}
	}
	// 回退：提取最后一个包含 "verdict" 的平衡 JSON 对象。
	start := strings.LastIndex(trimmed, "{")
	for start >= 0 {
		sub := trimmed[start:]
		if obj := balancedObject(sub); obj != "" && strings.Contains(obj, `"verdict"`) {
			return obj
		}
		start = strings.LastIndex(trimmed[:start], "{")
	}
	return ""
}

func balancedObject(s string) string {
	depth := 0
	inStr := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[:i+1]
			}
		}
	}
	return ""
}
