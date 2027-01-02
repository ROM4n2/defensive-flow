package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

func isHexSHA40(s string) bool {
	if len(s) != 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

const (
	maxPRCheckItems     = 20
	defaultPRStatusWait = 10 * time.Second
)

// PRCheckItem 描述单条 PR CI 检查摘要。
type PRCheckItem struct {
	Name       string `json:"name"`
	Status     string `json:"status,omitempty"`
	Conclusion string `json:"conclusion,omitempty"`
	URL        string `json:"url,omitempty"`
}

// RepoPRStatus 描述当前分支关联 PR 的只读状态与 CI 汇总（零外写）。
type RepoPRStatus struct {
	Available      bool          `json:"available"`
	HasPR          bool          `json:"has_pr"`
	IsDraft        bool          `json:"is_draft,omitempty"`
	Number         int           `json:"number,omitempty"`
	Title          string        `json:"title,omitempty"`
	URL            string        `json:"url,omitempty"`
	State          string        `json:"state,omitempty"`
	HeadBranch     string        `json:"head_branch,omitempty"`
	BaseBranch     string        `json:"base_branch,omitempty"`
	ReviewDecision string        `json:"review_decision,omitempty"`
	Mergeable      string        `json:"mergeable,omitempty"`
	Note           string        `json:"note,omitempty"`
	PassCount      int           `json:"pass_count"`
	FailCount      int           `json:"fail_count"`
	PendingCount   int           `json:"pending_count"`
	Checks         []PRCheckItem `json:"checks,omitempty"`
}

type ghPRViewJSON struct {
	Number            int                  `json:"number"`
	Title             string               `json:"title"`
	URL               string               `json:"url"`
	State             string               `json:"state"`
	IsDraft           bool                 `json:"isDraft"`
	HeadRefName       string               `json:"headRefName"`
	BaseRefName       string               `json:"baseRefName"`
	Mergeable         string               `json:"mergeable"`
	ReviewDecision    string               `json:"reviewDecision"`
	StatusCheckRollup []ghStatusCheckEntry `json:"statusCheckRollup"`
}

type ghStatusCheckEntry struct {
	Name       string `json:"name"`
	Context    string `json:"context"`
	Status     string `json:"status"`
	State      string `json:"state"`
	Conclusion string `json:"conclusion"`
	DetailsURL string `json:"detailsUrl"`
	TargetURL  string `json:"targetUrl"`
}

func classifyGHCheck(e ghStatusCheckEntry) string {
	val := strings.ToUpper(strings.TrimSpace(e.Conclusion))
	if val == "" {
		val = strings.ToUpper(strings.TrimSpace(e.State))
	}
	if val == "" {
		val = strings.ToUpper(strings.TrimSpace(e.Status))
	}
	switch val {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		return "pass"
	case "FAILURE", "ERROR", "CANCELLED", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE", "STALE":
		return "fail"
	default:
		return "pending"
	}
}

// InspectRepoPRStatus 调用只读 `gh pr view` 获取当前分支的 PR 与 CI 汇总（不可用/无 PR 优雅降级）。
func (s *Service) InspectRepoPRStatus(ctx context.Context, repo string) (RepoPRStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	r := strings.TrimSpace(repo)
	if r == "" {
		return RepoPRStatus{Note: "未选择项目仓库"}, nil
	}
	lookFn := s.dfsLookPath
	if lookFn == nil {
		lookFn = proc.CachedLookPath
	}
	ghPath, err := lookFn("gh")
	if err != nil || strings.TrimSpace(ghPath) == "" {
		return RepoPRStatus{Available: false, Note: "未检测到 gh CLI；请安装并执行 `gh auth login`。"}, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, defaultPRStatusWait)
	defer cancel()

	var stdout, stderr bytes.Buffer
	_, runErr := s.proc.Run(callCtx, proc.Spec{
		Path: ghPath,
		Args: []string{
			"pr", "view", "--json",
			"number,title,url,state,isDraft,headRefName,baseRefName,mergeable,reviewDecision,statusCheckRollup",
		},
		Dir:            r,
		Stdout:         &stdout,
		Stderr:         &stderr,
		IdleTimeout:    defaultPRStatusWait,
		CeilingTimeout: defaultPRStatusWait,
	})
	if runErr != nil {
		rawMsg := strings.TrimSpace(stderr.String())
		if rawMsg == "" {
			rawMsg = runErr.Error()
		}
		lower := strings.ToLower(rawMsg)
		if strings.Contains(lower, "no pull requests found") || strings.Contains(lower, "no open pull requests") {
			return RepoPRStatus{Available: true, HasPR: false, Note: "当前分支暂无关联 PR。"}, nil
		}
		msg := redactHostPaths(sanitizeExportText(rawMsg))
		return RepoPRStatus{Available: false, HasPR: false, Note: "gh 状态不可用（只读）：" + clipTitleRunes(msg, 120)}, nil
	}

	var parsed ghPRViewJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &parsed); err != nil {
		return RepoPRStatus{Available: false, Note: "解析 gh PR 输出失败：" + clipTitleRunes(err.Error(), 80)}, nil
	}
	out := RepoPRStatus{
		Available:      true,
		HasPR:          parsed.Number > 0,
		IsDraft:        parsed.IsDraft,
		Number:         parsed.Number,
		Title:          redactHostPaths(sanitizeExportText(parsed.Title)),
		URL:            strings.TrimSpace(parsed.URL),
		State:          strings.TrimSpace(parsed.State),
		HeadBranch:     strings.TrimSpace(parsed.HeadRefName),
		BaseBranch:     strings.TrimSpace(parsed.BaseRefName),
		ReviewDecision: strings.TrimSpace(parsed.ReviewDecision),
		Mergeable:      strings.TrimSpace(parsed.Mergeable),
	}
	for _, c := range parsed.StatusCheckRollup {
		kind := classifyGHCheck(c)
		switch kind {
		case "pass":
			out.PassCount++
		case "fail":
			out.FailCount++
		default:
			out.PendingCount++
		}
		if len(out.Checks) >= maxPRCheckItems {
			continue
		}
		name := strings.TrimSpace(c.Name)
		if name == "" {
			name = strings.TrimSpace(c.Context)
		}
		url := strings.TrimSpace(c.DetailsURL)
		if url == "" {
			url = strings.TrimSpace(c.TargetURL)
		}
		out.Checks = append(out.Checks, PRCheckItem{
			Name:       redactHostPaths(sanitizeExportText(name)),
			Status:     strings.TrimSpace(c.Status),
			Conclusion: strings.TrimSpace(c.Conclusion),
			URL:        url,
		})
	}
	return out, nil
}

// BuildSanitizedPRDraft 生成当前分支的脱敏 PR 标题与改动摘要草稿（只读，绝不自动创建 PR）。
func (s *Service) BuildSanitizedPRDraft(ctx context.Context, repo string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	r := strings.TrimSpace(repo)
	if r == "" {
		return "", appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	info, err := s.workspaces.InspectRepo(ctx, r)
	if err != nil {
		return "", appErr("git", "读取仓库分支信息失败", err.Error(), r, false)
	}
	graph, gErr := s.workspaces.ReadCommitGraph(ctx, r, workspace.GraphOptions{Limit: 8})
	branch := strings.TrimSpace(info.Branch)
	if branch == "" {
		branch = "current-branch"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## PR 草稿：%s\n\n", redactHostPaths(sanitizeExportText(branch)))
	b.WriteString("### 最近提交摘要\n")
	if gErr == nil && len(graph.Nodes) > 0 {
		limit := min(len(graph.Nodes), 8)
		for _, c := range graph.Nodes[:limit] {
			short := c.SHA
			if len(short) > 7 {
				short = short[:7]
			}
			subject := redactHostPaths(sanitizeExportText(strings.TrimSpace(c.Subject)))
			fmt.Fprintf(&b, "- `%s` %s\n", short, subject)
		}
	} else {
		b.WriteString("- （请补充本次 PR 主要改动）\n")
	}
	b.WriteString("\n### 验证与未验证项\n- [ ] 自动化测试 / CI 检查\n- [ ] 人工审阅确认（绝不自动合并）\n")
	return b.String(), nil
}
