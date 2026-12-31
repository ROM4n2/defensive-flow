package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

const (
	defaultDupCheckLimit   = 8
	maxDupCheckLimit       = 20
	defaultDupCheckTimeout = 10 * time.Second
)

// CheckSystemicIssueDuplicatesRequest 描述对 L2 体系改进建议执行只读 gh issue 查重的请求。
type CheckSystemicIssueDuplicatesRequest struct {
	Title      string `json:"title,omitempty"`
	Suggestion string `json:"suggestion,omitempty"`
	Repo       string `json:"repo,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

// SystemicIssueHit 描述查重返回的单个开放 Issue 摘要。
type SystemicIssueHit struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	State  string `json:"state"`
}

// CheckSystemicIssueDuplicatesResult 返回只读查重结果（gh 不可用或未登录时优雅降级）。
type CheckSystemicIssueDuplicatesResult struct {
	Available bool               `json:"available"`
	Repo      string             `json:"repo,omitempty"`
	Query     string             `json:"query"`
	Hits      []SystemicIssueHit `json:"hits"`
	Note      string             `json:"note,omitempty"`
}

// ExtractIssueSearchKeywords 从 L2 卡片标题与建议正文提取脱敏、精炼的检索关键词（最多 6 词、80 字符）。
func ExtractIssueSearchKeywords(title, suggestion string) string {
	combined := redactHostPaths(sanitizeExportText(strings.TrimSpace(title + " " + suggestion)))
	if combined == "" {
		return ""
	}
	var cleaned strings.Builder
	for _, r := range combined {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			cleaned.WriteRune(r)
		} else {
			cleaned.WriteByte(' ')
		}
	}
	stop := map[string]bool{
		"the": true, "and": true, "for": true, "with": true, "that": true, "this": true, "from": true,
		"into": true, "when": true, "should": true, "need": true, "todo": true, "l2": true,
		"on": true, "in": true, "to": true, "of": true, "is": true, "at": true, "by": true,
		"systemic": true, "fails": true, "token": true, "bug": true, "triggers": true,
		"建议": true, "问题": true, "修复": true, "优化": true, "需要": true, "可以": true,
	}
	seen := make(map[string]bool)
	var terms []string
	totalRunes := 0
	for _, tok := range strings.Fields(cleaned.String()) {
		low := strings.ToLower(tok)
		if utf8.RuneCountInString(tok) < 2 || stop[low] || seen[low] {
			continue
		}
		tokRunes := utf8.RuneCountInString(tok)
		if totalRunes > 0 && totalRunes+1+tokRunes > 80 {
			break
		}
		seen[low] = true
		terms = append(terms, tok)
		totalRunes += tokRunes
		if len(terms) > 1 {
			totalRunes++
		}
		if len(terms) >= 6 {
			break
		}
	}
	return strings.Join(terms, " ")
}

// CheckSystemicIssueDuplicates 调用只读 `gh issue list` 对开放 Issue 执行查重，绝不自动写入或发帖。
func (s *Service) CheckSystemicIssueDuplicates(ctx context.Context, req CheckSystemicIssueDuplicatesRequest) (CheckSystemicIssueDuplicatesResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	query := ExtractIssueSearchKeywords(req.Title, req.Suggestion)
	limit := req.Limit
	if limit <= 0 {
		limit = defaultDupCheckLimit
	} else if limit > maxDupCheckLimit {
		limit = maxDupCheckLimit
	}
	repo := strings.TrimSpace(req.Repo)
	out := CheckSystemicIssueDuplicatesResult{
		Repo:  repo,
		Query: query,
		Hits:  []SystemicIssueHit{},
	}
	if query == "" {
		out.Note = "未提取到有效查重关键词，请手工补充关键词后再查重。"
		return out, nil
	}
	lookFn := s.dfsLookPath
	if lookFn == nil {
		lookFn = proc.CachedLookPath
	}
	ghPath, err := lookFn("gh")
	if err != nil || strings.TrimSpace(ghPath) == "" {
		out.Available = false
		out.Note = "未检测到 gh CLI；请先安装并执行 `gh auth login`，或复制草稿手工去重。"
		return out, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, defaultDupCheckTimeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	_, runErr := s.proc.Run(callCtx, proc.Spec{
		Path: ghPath,
		Args: []string{
			"issue", "list",
			"--state", "open",
			"--limit", fmt.Sprintf("%d", limit),
			"--search", query,
			"--json", "number,title,url,state",
		},
		Dir:            repo,
		Stdout:         &stdout,
		Stderr:         &stderr,
		IdleTimeout:    defaultDupCheckTimeout,
		CeilingTimeout: defaultDupCheckTimeout,
	})
	if runErr != nil {
		msg := redactHostPaths(sanitizeExportText(strings.TrimSpace(stderr.String())))
		if msg == "" {
			msg = redactHostPaths(sanitizeExportText(runErr.Error()))
		}
		out.Available = false
		out.Note = "gh 查重不可用（只读）：" + clipTitleRunes(msg, 120)
		return out, nil
	}
	var hits []SystemicIssueHit
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &hits); err != nil {
		out.Available = false
		out.Note = "解析 gh 返回结果失败：" + clipTitleRunes(err.Error(), 80)
		return out, nil
	}
	out.Available = true
	if hits != nil {
		out.Hits = hits
	}
	return out, nil
}
