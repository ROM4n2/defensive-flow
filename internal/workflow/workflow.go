// Package workflow 定义独立于 CLI 或 GUI 的工作台六阶段四角色状态机与转移规则。
package workflow

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Stage 表示工作台固定封闭的流程阶段。
type Stage string

const (
	Intake   Stage = "intake"
	Plan     Stage = "plan"
	Build    Stage = "build"
	Verify   Stage = "verify"
	Review   Stage = "review"
	Complete Stage = "complete"
)

// Role 表示工作台中的异构协作角色。
type Role string

const (
	RolePlanner  Role = "planner"
	RoleBuilder  Role = "builder"
	RoleReviewer Role = "reviewer"
)

const (
	TaskSchemaVersion  = 4
	RunSchemaVersion   = 4
	DefaultMaxAttempts = 3
	MaxAllowedAttempts = 10

	VerifyKindCommand = "command"
	VerifyKindGoTest  = "go-test"
)

// RoleBindings 定义任务各角色默认绑定的 AgentProfile ID。
type RoleBindings struct {
	Planner  string `json:"planner"`
	Builder  string `json:"builder"`
	Reviewer string `json:"reviewer,omitempty"`
}

// VerifySpec 描述独立验收器的执行方式（通用显式 argv 命令或 go-test JSON 模式）。
type VerifySpec struct {
	Kind    string   `json:"kind"`
	Command []string `json:"command,omitempty"`
	Package string   `json:"package,omitempty"`
	Test    string   `json:"test,omitempty"`
}

// Task 描述 schema_version = 4 的真实多文件工程任务契约。
type Task struct {
	SchemaVersion int          `json:"schema_version"`
	Revision      string       `json:"revision"`
	Brief         string       `json:"brief"`
	Acceptance    string       `json:"acceptance"`
	BaseSHA       string       `json:"base_sha"`
	Scope         []string     `json:"scope,omitempty"`
	Verify        VerifySpec   `json:"verify"`
	Roles         RoleBindings `json:"roles"`
	MaxAttempts   int          `json:"max_attempts,omitempty"`
}

// EffectiveMaxAttempts 返回实际生效的最大编码尝试次数。
func (t Task) EffectiveMaxAttempts() int {
	if t.MaxAttempts <= 0 {
		return DefaultMaxAttempts
	}
	return t.MaxAttempts
}

// EffectiveVerifyKind 返回规范化的验收模式（空值默认为 command）。
func (t Task) EffectiveVerifyKind() string {
	if strings.TrimSpace(t.Verify.Kind) == "" {
		return VerifyKindCommand
	}
	return t.Verify.Kind
}

// PlanRevision 记录一次 Planner 产出的方案修订与审阅意见。
type PlanRevision struct {
	Revision       int    `json:"revision"`
	PlannerProfile string `json:"planner_profile"`
	Artifact       string `json:"artifact"`
	Feedback       string `json:"feedback,omitempty"`
	Confirmed      bool   `json:"confirmed,omitempty"`
}

// ReviewIssue 表示 Reviewer 提出的一条可执行审查问题。
type ReviewIssue struct {
	Severity string `json:"severity,omitempty"`
	File     string `json:"file,omitempty"`
	Message  string `json:"message"`
}

// ReviewReport 表示 Reviewer 对指定候选 SHA 的结构化审查结论。
type ReviewReport struct {
	Attempt         int           `json:"attempt"`
	Candidate       string        `json:"candidate"`
	ReviewerProfile string        `json:"reviewer_profile"`
	Verdict         string        `json:"verdict"`
	Summary         string        `json:"summary"`
	Issues          []ReviewIssue `json:"issues,omitempty"`
	Artifact        string        `json:"artifact,omitempty"`
}

// Key 唯一标识一次尝试及其候选提交。
type Key struct {
	RunID      string `json:"run_id"`
	SpecSHA256 string `json:"spec_sha256"`
	Attempt    int    `json:"attempt"`
	Candidate  string `json:"candidate"`
}

// Report 记录独立验收器对候选提交的裁定与证据路径。
type Report struct {
	Key      Key    `json:"key"`
	Outcome  string `json:"outcome"`
	Reason   string `json:"reason"`
	Evidence string `json:"evidence"`
}

// Attempt 记录单轮 Builder 提交、独立验收报告及可选 Reviewer 审查报告。
type Attempt struct {
	Key            Key           `json:"key"`
	BuilderProfile string        `json:"builder_profile"`
	Report         *Report       `json:"report,omitempty"`
	Review         *ReviewReport `json:"review,omitempty"`
}

// Event 记录工作台状态机的一条不可变转移事件。
type Event struct {
	Role      string `json:"role"`
	Decision  string `json:"decision"`
	Candidate string `json:"candidate,omitempty"`
	Evidence  string `json:"evidence,omitempty"`
}

// Run 表示 schema_version = 4 的工作台运行快照。
type Run struct {
	SchemaVersion int            `json:"schema_version"`
	Mode          string         `json:"mode"`
	Draft         bool           `json:"draft,omitempty"`
	Stage         Stage          `json:"stage"`
	Gate          Gate           `json:"gate,omitempty"`
	Brief         string         `json:"brief"`
	Acceptance    string         `json:"acceptance"`
	RunID         string         `json:"run_id,omitempty"`
	SpecSHA256    string         `json:"spec_sha256,omitempty"`
	BaseSHA       string         `json:"base_sha,omitempty"`
	Candidate     string         `json:"candidate,omitempty"`
	Roles         RoleBindings   `json:"roles"`
	MaxAttempts   int            `json:"max_attempts"`
	PlanRevisions []PlanRevision `json:"plan_revisions,omitempty"`
	Attempts      []Attempt      `json:"attempts,omitempty"`
	Events        []Event        `json:"events,omitempty"`
	StopReason    string         `json:"stop_reason,omitempty"`
	task          Task
}

func validHex(s string, n int) bool {
	return len(s) == n && strings.Trim(s, "0123456789abcdef") == ""
}

// ValidProfileID 校验 AgentProfile 标识符格式（小写字母/数字开头，仅含小写字母、数字、-、_，长度 <= 64）。
func ValidProfileID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLower && !isDigit {
			return false
		}
		if !isLower && !isDigit && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// ValidateScopePath 校验可选目录白名单前缀：必须是规范的 POSIX 相对路径，禁止绝对路径、反斜杠与 .. 逃逸。
func ValidateScopePath(p string) error {
	if p == "" || !utf8.ValidString(p) || strings.ContainsRune(p, 0) {
		return fmt.Errorf("invalid scope path %q", p)
	}
	if strings.Contains(p, `\`) || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return fmt.Errorf("scope path must be normalized relative POSIX prefix: %q", p)
	}
	if len(p) >= 2 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' {
		return fmt.Errorf("scope path must not contain drive prefix: %q", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("scope path contains disallowed segment: %q", p)
		}
	}
	return nil
}

// ValidateTask 校验 v4 任务契约版本、摘要、基线提交、角色绑定、范围白名单与验收规格。
func ValidateTask(task Task, runID, digest string) error {
	if task.SchemaVersion != TaskSchemaVersion || !validHex(digest, 64) || !validHex(task.BaseSHA, 40) {
		return fmt.Errorf("invalid task schema version (%d), digest or base SHA", task.SchemaVersion)
	}
	for _, field := range []string{runID, task.Revision, task.Brief, task.Acceptance} {
		if strings.TrimSpace(field) == "" {
			return fmt.Errorf("run ID, revision, brief and acceptance must be nonempty")
		}
	}
	if !ValidProfileID(task.Roles.Planner) || !ValidProfileID(task.Roles.Builder) {
		return fmt.Errorf("invalid planner or builder profile id")
	}
	if task.Roles.Reviewer != "" && !ValidProfileID(task.Roles.Reviewer) {
		return fmt.Errorf("invalid reviewer profile id: %q", task.Roles.Reviewer)
	}
	if task.MaxAttempts < 0 || task.MaxAttempts > MaxAllowedAttempts {
		return fmt.Errorf("max_attempts must be between 1 and %d (or 0 for default)", MaxAllowedAttempts)
	}
	seenScope := make(map[string]bool, len(task.Scope))
	for _, s := range task.Scope {
		if err := ValidateScopePath(s); err != nil {
			return err
		}
		if seenScope[s] {
			return fmt.Errorf("duplicate scope path: %q", s)
		}
		seenScope[s] = true
	}
	switch kind := task.EffectiveVerifyKind(); kind {
	case VerifyKindCommand:
		if len(task.Verify.Command) == 0 || strings.TrimSpace(task.Verify.Command[0]) == "" {
			return fmt.Errorf("verify.command requires non-empty executable argv")
		}
		if task.Verify.Package != "" || task.Verify.Test != "" {
			return fmt.Errorf("verify.package/test are only allowed for go-test mode")
		}
	case VerifyKindGoTest:
		if strings.TrimSpace(task.Verify.Package) == "" || strings.TrimSpace(task.Verify.Test) == "" {
			return fmt.Errorf("verify.package and verify.test are required for go-test mode")
		}
		if len(task.Verify.Command) > 0 {
			return fmt.Errorf("verify.command is not allowed for go-test mode")
		}
	default:
		return fmt.Errorf("unsupported verify.kind: %q", kind)
	}
	return nil
}

// ValidateReviewReport 校验 Reviewer 输出的结构化审查报告。
func ValidateReviewReport(rep ReviewReport) error {
	if rep.Attempt < 1 || !validHex(rep.Candidate, 40) {
		return fmt.Errorf("invalid review attempt or candidate SHA")
	}
	if !ValidProfileID(rep.ReviewerProfile) {
		return fmt.Errorf("invalid reviewer profile id: %q", rep.ReviewerProfile)
	}
	if rep.Verdict != "approve" && rep.Verdict != "reject" {
		return fmt.Errorf("invalid review verdict: %q", rep.Verdict)
	}
	if strings.TrimSpace(rep.Summary) == "" {
		return fmt.Errorf("review summary is required")
	}
	return nil
}

func isFailureStopReason(reason string) bool {
	switch reason {
	case "timeout", "idle_timeout", "ceiling_timeout", "process", "build_error", "incomplete", "evidence", "drift", "input", "git", "executor", "protocol", "scope_violation":
		return true
	default:
		return false
	}
}

func (r *Run) advance(expected, next Stage, event Event) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if r.Stage != expected {
		return fmt.Errorf("stage %q does not accept %q (requires %q)", r.Stage, event.Decision, expected)
	}
	r.Stage = next
	r.Events = append(slices.Clip(r.Events), event)
	return nil
}
