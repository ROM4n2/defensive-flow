package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

const (
	dfsMaxOutputBytes  = 64 * 1024
	dfsMaxTomlBytes    = 32 * 1024
	dfsReadOnlyTimeout = 10 * time.Second
	dfsRunTimeout      = 10 * time.Minute
	dfsCheckCITimeout  = 2 * time.Minute
)

var (
	dfsWinPathRe   = regexp.MustCompile(`[A-Za-z]:\\[^\s"'` + "`" + `]+`)
	dfsPosixHomeRe = regexp.MustCompile(`/(?:Users|home)/[^\s"'` + "`" + `]+`)
	dfsReceiptHead = regexp.MustCompile(`^receipt:\s*([a-zA-Z0-9_-]+)(?:\s*\(([^)]*)\))?`)
	dfsWorktreeRe  = regexp.MustCompile(`^worktree:\s*(.+?)\s*@\s*HEAD\s+(\S+)\s*/\s*tree\s+(\S+)`)
)

// DFSReceiptSummary 描述从 `dfs-cli receipt` 只读解析出的本地回执摘要（绝不替代独立 A1 验收）。
type DFSReceiptSummary struct {
	Status           string            `json:"status"` // current | expired | no_evidence | stale | missing | unknown
	Scope            string            `json:"scope,omitempty"`
	Runner           string            `json:"runner,omitempty"`
	Source           string            `json:"source,omitempty"`
	Worktree         string            `json:"worktree,omitempty"`
	Head             string            `json:"head,omitempty"`
	Tree             string            `json:"tree,omitempty"`
	ReceiptTree      string            `json:"receipt_tree,omitempty"`
	VerifiedAt       string            `json:"verified_at,omitempty"`
	Acceptance       string            `json:"acceptance,omitempty"`
	StopEvidenceNote string            `json:"stop_evidence_note,omitempty"`
	ContractMode     string            `json:"contract_mode,omitempty"` // json-v1 | legacy-text | schema-unsupported | json-error
	SchemaNotice     string            `json:"schema_notice,omitempty"`
	Impact           *DFSImpactSummary `json:"impact,omitempty"`
	RawText          string            `json:"raw_text,omitempty"`
	Markdown         string            `json:"markdown,omitempty"`
}

// DFSRepoStatus 描述目标仓库的 dfs-cli 可用性、配置存在性、回执与只读诊断信息。
type DFSRepoStatus struct {
	Repo          string                   `json:"repo"`
	Installed     bool                     `json:"installed"`
	Version       string                   `json:"version,omitempty"`
	HasConfig     bool                     `json:"has_config"`
	Receipt       DFSReceiptSummary        `json:"receipt"`
	ImpactInspect *DFSImpactInspectSummary `json:"impact_inspect,omitempty"`
	Stats         *DFSStatsSummary         `json:"stats,omitempty"`
	StatsRaw      string                   `json:"stats_raw,omitempty"`
	Events        []DFSEventSummary        `json:"events,omitempty"`
	EventsRaw     string                   `json:"events_raw,omitempty"`
	EventCount    int                      `json:"event_count"`
	Anomalies     []string                 `json:"anomalies,omitempty"`
	SchemaNotice  string                   `json:"schema_notice,omitempty"`
	IssueDraft    string                   `json:"issue_draft,omitempty"`
}

// RunDFSCommandRequest 定义受白名单约束的 dfs-cli 执行请求。
type RunDFSCommandRequest struct {
	Repo   string `json:"repo"`
	Action string `json:"action"` // "run" | "check-ci"
}

// DFSCommandResult 返回一次 dfs-cli 命令的执行摘要与刷新后的仓库状态。
type DFSCommandResult struct {
	Action     string        `json:"action"`
	ExitCode   int           `json:"exit_code"`
	Passed     bool          `json:"passed"`
	Output     string        `json:"output"`
	DurationMs int64         `json:"duration_ms"`
	Status     DFSRepoStatus `json:"status"`
}

// PreviewDFSTomlResult 返回目标仓库的 .dfs.toml 现状与初始化提案。
type PreviewDFSTomlResult struct {
	Repo             string `json:"repo"`
	AlreadyExists    bool   `json:"already_exists"`
	ExistingContent  string `json:"existing_content,omitempty"`
	ProposedContent  string `json:"proposed_content"`
	Notice           string `json:"notice,omitempty"`
	AdvisoryProposal string `json:"advisory_proposal,omitempty"`
	AdvisoryNotice   string `json:"advisory_notice,omitempty"`
}

// WriteDFSTomlRequest 定义经用户显式确认后的 .dfs.toml 原子写入请求。
type WriteDFSTomlRequest struct {
	Repo      string `json:"repo"`
	Content   string `json:"content"`
	Confirmed bool   `json:"confirmed"`
	Overwrite bool   `json:"overwrite"`
}

type boundedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	rem := b.max - b.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			p = p[:rem]
		}
		_, _ = b.buf.Write(p)
	}
	return origLen, nil
}

func (b *boundedBuffer) String() string {
	return strings.TrimSpace(b.buf.String())
}

// ParseDFSReceiptText 容错解析 `dfs-cli receipt` 文本输出（在 #143 --json 落地前的窄适配器）。
func ParseDFSReceiptText(raw string) DFSReceiptSummary {
	trimmed := strings.TrimSpace(raw)
	sum := DFSReceiptSummary{
		Status:  "unknown",
		RawText: trimmed,
	}
	if trimmed == "" {
		sum.Status = "missing"
		return sum
	}
	low := strings.ToLower(trimmed)
	if strings.Contains(low, "no receipt") || strings.Contains(low, "missing") {
		sum.Status = "missing"
	}
	for _, line := range strings.Split(trimmed, "\n") {
		l := strings.TrimSpace(line)
		if m := dfsReceiptHead.FindStringSubmatch(l); len(m) >= 2 {
			sum.Status = strings.ToLower(m[1])
			if len(m) >= 3 && m[2] != "" {
				for _, kv := range strings.Split(m[2], ",") {
					k, v, ok := strings.Cut(strings.TrimSpace(kv), "=")
					if !ok {
						continue
					}
					switch strings.TrimSpace(k) {
					case "scope":
						sum.Scope = strings.TrimSpace(v)
					case "runner":
						sum.Runner = strings.TrimSpace(v)
					case "source":
						sum.Source = strings.TrimSpace(v)
					}
				}
			}
			continue
		}
		if m := dfsWorktreeRe.FindStringSubmatch(l); len(m) >= 4 {
			sum.Worktree = strings.TrimSpace(m[1])
			sum.Head = strings.TrimSpace(m[2])
			sum.Tree = strings.TrimSpace(m[3])
			continue
		}
		if v, ok := strings.CutPrefix(l, "verified_at:"); ok {
			sum.VerifiedAt = strings.TrimSpace(v)
			continue
		}
		if v, ok := strings.CutPrefix(l, "acceptance:"); ok {
			sum.Acceptance = strings.TrimSpace(v)
		}
	}
	return sum
}

// ParseDFSEventsText 统计 `dfs-cli inspect --events` 中的事件条数并提取异常摘要。
func ParseDFSEventsText(raw string) (count int, anomalies []string) {
	for _, line := range strings.Split(raw, "\n") {
		l := strings.TrimSpace(line)
		if !strings.HasPrefix(l, "- [") {
			continue
		}
		count++
		anomalies = append(anomalies, strings.TrimPrefix(l, "- "))
	}
	return count, anomalies
}

// redactHostPaths 移除常见宿主机绝对路径以生成可安全上报的上游 Issue 草稿。
func redactHostPaths(in string) string {
	out := dfsWinPathRe.ReplaceAllString(in, "<host-path>")
	out = dfsPosixHomeRe.ReplaceAllString(out, "<home-path>")
	return out
}

// BuildSanitizedDFSIssueDraft 根据版本与摩擦事件生成脱敏的 ROM4n2/defensive-cli Issue 草稿。
func BuildSanitizedDFSIssueDraft(version string, anomalies []string) string {
	ver := strings.TrimSpace(version)
	if ver == "" {
		ver = "unknown"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### 环境与版本\n- `%s`\n\n### 观测到的摩擦/异常事件（已脱敏）\n", ver)
	limit := min(len(anomalies), 10)
	for _, item := range anomalies[:limit] {
		fmt.Fprintf(&b, "- %s\n", redactHostPaths(strings.TrimSpace(item)))
	}
	if len(anomalies) > limit {
		fmt.Fprintf(&b, "- …（其余 %d 条已省略）\n", len(anomalies)-limit)
	}
	b.WriteString("\n### 补充说明\n- 以上内容由 dfs-flow 只读收集自 `dfs-cli inspect --events`，提交前请再次确认无敏感信息。\n")
	return b.String()
}

// ExtractDFSTomlProposal 分离 `dfs-cli inspect --toml` 输出中的提示行与可落盘 TOML 内容。
func ExtractDFSTomlProposal(raw string) (tomlContent, notice string) {
	tomlContent, notice, hasProposal := extractDFSTomlProposalWithFlag(raw)
	if !hasProposal {
		tomlContent = "# .dfs.toml（初始化模板，请按仓库实际测试命令调整）\n[tests]\n# command = [\"go\", \"test\", \"./...\"]\n"
	}
	return tomlContent, notice
}

func extractDFSTomlProposalWithFlag(raw string) (tomlContent, notice string, hasProposal bool) {
	var tomlLines, noticeLines []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[BLOCK]") || strings.HasPrefix(t, "[NEXT]") {
			noticeLines = append(noticeLines, t)
			continue
		}
		if strings.HasPrefix(t, "# Advisory proposal only:") {
			noticeLines = append(noticeLines, strings.TrimSpace(strings.TrimPrefix(t, "#")))
			continue
		}
		tomlLines = append(tomlLines, line)
	}
	tomlContent = strings.TrimSpace(strings.Join(tomlLines, "\n"))
	notice = strings.TrimSpace(strings.Join(noticeLines, "\n"))
	return tomlContent, notice, tomlContent != ""
}

func (s *Service) lookupDFSCLI() (string, bool) {
	look := s.dfsLookPath
	if look == nil {
		look = proc.CachedLookPath
	}
	bin, err := look("dfs-cli")
	if err != nil || strings.TrimSpace(bin) == "" {
		return "", false
	}
	return bin, true
}

func (s *Service) runDFSQuick(ctx context.Context, bin, dir string, args []string, timeout time.Duration) (proc.Result, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := &boundedBuffer{max: dfsMaxOutputBytes}
	res, err := s.proc.Run(cctx, proc.Spec{
		Path:           bin,
		Args:           args,
		Dir:            dir,
		Stdout:         out,
		Stderr:         out,
		CeilingTimeout: timeout,
	})
	return res, out.String(), err
}

// InspectDFSStatus 只读探测目标仓库的 dfs-cli 版本、回执鲜度、统计与摩擦事件。
// 未安装 dfs-cli 时静默返回 Installed=false, err=nil（零硬依赖）。
func (s *Service) InspectDFSStatus(ctx context.Context, repo string) (DFSRepoStatus, error) {
	repoRoot, err := s.resolveRepoRootForFiles(repo)
	if err != nil {
		return DFSRepoStatus{}, err
	}
	status := DFSRepoStatus{
		Repo:      repoRoot,
		HasConfig: fileExists(filepath.Join(repoRoot, ".dfs.toml")),
		Receipt:   DFSReceiptSummary{Status: "missing"},
	}
	bin, ok := s.lookupDFSCLI()
	if !ok {
		return status, nil
	}
	status.Installed = true

	if _, verOut, err := s.runDFSQuick(ctx, bin, repoRoot, []string{"--version"}, dfsReadOnlyTimeout); err == nil {
		status.Version = firstNonEmptyLine(verOut)
	}
	status.Receipt = s.inspectDFSReceipt(ctx, bin, repoRoot)

	if _, mdOut, err := s.runDFSQuick(ctx, bin, repoRoot, []string{"-C", repoRoot, "receipt", "--markdown"}, dfsReadOnlyTimeout); err == nil {
		status.Receipt.Markdown = mdOut
	}
	var notices []string
	if status.Receipt.SchemaNotice != "" {
		notices = append(notices, status.Receipt.SchemaNotice)
	}
	impactSum, impactNotice := s.inspectDFSImpact(ctx, bin, repoRoot)
	status.ImpactInspect = impactSum
	if impactNotice != "" {
		notices = append(notices, impactNotice)
	}
	statsSum, statsRaw, statsNotice := s.inspectDFSStats(ctx, bin, repoRoot)
	status.Stats = statsSum
	status.StatsRaw = statsRaw
	if statsNotice != "" {
		notices = append(notices, statsNotice)
	}
	events, anomalies, eventsRaw, eventsNotice := s.inspectDFSEvents(ctx, bin, repoRoot)
	status.Events = events
	status.EventsRaw = eventsRaw
	status.Anomalies = anomalies
	if len(events) > 0 {
		status.EventCount = len(events)
	} else {
		status.EventCount = len(anomalies)
	}
	if eventsNotice != "" {
		notices = append(notices, eventsNotice)
	}
	status.SchemaNotice = strings.Join(notices, " ")
	if len(anomalies) > 0 {
		status.IssueDraft = BuildSanitizedDFSIssueDraft(status.Version, anomalies)
	}
	return status, nil
}

// RunDFSCommand 在白名单约束下执行 `dfs-cli run` 或 `dfs-cli check --mode ci` 并返回刷新后的状态。
func (s *Service) RunDFSCommand(ctx context.Context, req RunDFSCommandRequest) (DFSCommandResult, error) {
	repoRoot, err := s.resolveRepoRootForFiles(req.Repo)
	if err != nil {
		return DFSCommandResult{}, err
	}
	bin, ok := s.lookupDFSCLI()
	if !ok {
		return DFSCommandResult{}, appErr("env", "未检测到 dfs-cli 可执行文件", "请先安装并确认 dfs-cli 在 PATH 中可用", "", false)
	}
	var args []string
	var timeout time.Duration
	switch strings.TrimSpace(req.Action) {
	case "run":
		args = []string{"-C", repoRoot, "run"}
		timeout = dfsRunTimeout
	case "check-ci":
		args = []string{"-C", repoRoot, "check", "--mode", "ci"}
		timeout = dfsCheckCITimeout
	default:
		return DFSCommandResult{}, appErr("input", "不支持的 dfs-cli 动作", req.Action, "仅允许 run 或 check-ci", false)
	}

	start := time.Now()
	res, out, runErr := s.runDFSQuick(ctx, bin, repoRoot, args, timeout)
	dur := time.Since(start).Milliseconds()
	passed := runErr == nil && res.Fault == proc.FaultNone && res.ExitCode == 0
	if runErr != nil && out == "" {
		out = runErr.Error()
	}
	refreshed, _ := s.InspectDFSStatus(ctx, repoRoot)
	return DFSCommandResult{
		Action:     req.Action,
		ExitCode:   res.ExitCode,
		Passed:     passed,
		Output:     out,
		DurationMs: dur,
		Status:     refreshed,
	}, nil
}

// PreviewDFSToml 只读预览目标仓库现有 .dfs.toml 或 `dfs-cli inspect --toml` 初始化提案。
func (s *Service) PreviewDFSToml(ctx context.Context, repo string) (PreviewDFSTomlResult, error) {
	repoRoot, err := s.resolveRepoRootForFiles(repo)
	if err != nil {
		return PreviewDFSTomlResult{}, err
	}
	target := filepath.Join(repoRoot, ".dfs.toml")
	if fileExists(target) {
		raw, err := os.ReadFile(target)
		if err != nil {
			return PreviewDFSTomlResult{}, appErr("evidence", "读取现有 .dfs.toml 失败", err.Error(), target, false)
		}
		existing := string(raw)
		res := PreviewDFSTomlResult{
			Repo:            repoRoot,
			AlreadyExists:   true,
			ExistingContent: existing,
			ProposedContent: existing,
			Notice:          "仓库已存在 .dfs.toml；默认保留原文件，仅在确认覆盖时写回。",
		}
		if bin, ok := s.lookupDFSCLI(); ok {
			_, out, _ := s.runDFSQuick(ctx, bin, repoRoot, []string{"-C", repoRoot, "inspect", "--toml"}, dfsReadOnlyTimeout)
			if strings.TrimSpace(out) != "" {
				advToml, advNotice, hasProposal := extractDFSTomlProposalWithFlag(out)
				if hasProposal && strings.TrimSpace(advToml) != strings.TrimSpace(existing) {
					res.AdvisoryProposal = advToml
					res.AdvisoryNotice = advNotice
				}
			}
		}
		return res, nil
	}
	if bin, ok := s.lookupDFSCLI(); ok {
		_, out, _ := s.runDFSQuick(ctx, bin, repoRoot, []string{"-C", repoRoot, "inspect", "--toml"}, dfsReadOnlyTimeout)
		tomlContent, notice := ExtractDFSTomlProposal(out)
		return PreviewDFSTomlResult{
			Repo:            repoRoot,
			AlreadyExists:   false,
			ProposedContent: tomlContent,
			Notice:          notice,
		}, nil
	}
	tomlContent, _ := ExtractDFSTomlProposal("")
	return PreviewDFSTomlResult{
		Repo:            repoRoot,
		AlreadyExists:   false,
		ProposedContent: tomlContent,
		Notice:          "未检测到 dfs-cli，已提供最小初始化模板。",
	}, nil
}

// WriteDFSToml 仅在用户显式确认后原子写入目标仓库 .dfs.toml（默认拒绝覆盖已有文件）。
func (s *Service) WriteDFSToml(ctx context.Context, req WriteDFSTomlRequest) (DFSRepoStatus, error) {
	if !req.Confirmed {
		return DFSRepoStatus{}, appErr("input", "写入 .dfs.toml 需要用户显式确认", "", "", false)
	}
	repoRoot, err := s.resolveRepoRootForFiles(req.Repo)
	if err != nil {
		return DFSRepoStatus{}, err
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return DFSRepoStatus{}, appErr("input", ".dfs.toml 内容不能为空", "", "", false)
	}
	if len(content) > dfsMaxTomlBytes {
		return DFSRepoStatus{}, appErr("input", ".dfs.toml 内容超出上限（32 KiB）", "", "", false)
	}
	target := filepath.Join(repoRoot, ".dfs.toml")
	if fileExists(target) && !req.Overwrite {
		return DFSRepoStatus{}, appErr("conflict", ".dfs.toml 已存在，请确认是否覆盖", target, "", false)
	}
	if err := writeAtomicBytes(target, []byte(strings.TrimRight(req.Content, "\r\n")+"\n")); err != nil {
		return DFSRepoStatus{}, appErr("evidence", "写入 .dfs.toml 失败", err.Error(), target, false)
	}
	s.RecordDiagEvent(DiagLogEntry{
		Source:  "app",
		Level:   "info",
		Op:      "WriteDFSToml",
		OK:      true,
		Message: "已确认写入 .dfs.toml",
	})
	return s.InspectDFSStatus(ctx, repoRoot)
}

func firstNonEmptyLine(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}
