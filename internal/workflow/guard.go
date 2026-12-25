package workflow

import (
	"fmt"
	"strings"
	"time"
)

// GuardMode 表示支流或评审执行时的权限守卫模式。
type GuardMode string

const (
	GuardModeStandard GuardMode = "standard"
	GuardModeStrict   GuardMode = "strict"
)

// GuardDecision 表示统一三态权限裁决结果。
type GuardDecision string

const (
	GuardDecisionAllow GuardDecision = "allow"
	GuardDecisionAsk   GuardDecision = "ask"
	GuardDecisionDeny  GuardDecision = "deny"
)

// InputTrustBoundary 标注触发受保护操作的输入信任边界，防止外部文本或交接摘要提权。
type InputTrustBoundary string

const (
	TrustSystem         InputTrustBoundary = "system"
	TrustUserConfirmed  InputTrustBoundary = "user_confirmed"
	TrustExternalText   InputTrustBoundary = "external_text"
	TrustHandoffContext InputTrustBoundary = "handoff_context"
)

// GuardStatePausedFailure 标识运行中守卫健康检查失败后暂停受保护操作的状态。
const GuardStatePausedFailure = "paused_guard_failure"

// ExecutionCharter 声明一次受控尝试的角色、边界、激活守卫、超时与失效停止条件。
type ExecutionCharter struct {
	TributaryID    string    `json:"tributary_id"`
	AttemptID      string    `json:"attempt_id"`
	Role           Role      `json:"role"`
	GuardMode      GuardMode `json:"guard_mode"`
	PolicyVersion  string    `json:"policy_version"`
	AllowedScope   []string  `json:"allowed_scope,omitempty"`
	ActiveGuards   []string  `json:"active_guards,omitempty"`
	TimeoutSeconds int       `json:"timeout_seconds,omitempty"`
	StopConditions []string  `json:"stop_conditions,omitempty"`
	DeclaredAt     time.Time `json:"declared_at"`
}

// GuardDecisionRecord 记录一次关键权限裁决的可审计事实（经脱敏后持久化）。
type GuardDecisionRecord struct {
	RecordID           string             `json:"record_id"`
	TributaryID        string             `json:"tributary_id"`
	AttemptID          string             `json:"attempt_id"`
	PolicyVersion      string             `json:"policy_version"`
	Operation          string             `json:"operation"`
	TargetPath         string             `json:"target_path,omitempty"`
	InputTrustBoundary InputTrustBoundary `json:"input_trust_boundary"`
	Decision           GuardDecision      `json:"decision"`
	Reason             string             `json:"reason,omitempty"`
	ApprovalRef        string             `json:"approval_ref,omitempty"`
	DurationMs         int64              `json:"duration_ms"`
	DecidedAt          time.Time          `json:"decided_at"`
}

// CapabilityRevocation 记录后端持有的能力撤权项。
type CapabilityRevocation struct {
	RevocationID  string    `json:"revocation_id"`
	TributaryID   string    `json:"tributary_id"`
	Capability    string    `json:"capability"`
	TargetPrefix  string    `json:"target_prefix,omitempty"`
	PolicyVersion string    `json:"policy_version,omitempty"`
	Reason        string    `json:"reason,omitempty"`
	RevokedAt     time.Time `json:"revoked_at"`
	Active        bool      `json:"active"`
}

// GuardApprovalGrant 记录一次仅针对单次尝试/操作/路径/策略版本的例外放行。
type GuardApprovalGrant struct {
	GrantID       string    `json:"grant_id"`
	TributaryID   string    `json:"tributary_id"`
	AttemptID     string    `json:"attempt_id"`
	Operation     string    `json:"operation"`
	TargetPath    string    `json:"target_path,omitempty"`
	PolicyVersion string    `json:"policy_version"`
	Reason        string    `json:"reason,omitempty"`
	GrantedAt     time.Time `json:"granted_at"`
	Used          bool      `json:"used,omitempty"`
	Revoked       bool      `json:"revoked,omitempty"`
}

// ReviewRunSummary 记录一次强制只读 Reviewer 运行的隔离与洁净度摘要。
type ReviewRunSummary struct {
	ReviewID        string    `json:"review_id"`
	TributaryID     string    `json:"tributary_id"`
	CandidateSHA    string    `json:"candidate_sha"`
	ReviewerProfile string    `json:"reviewer_profile"`
	GuardMode       GuardMode `json:"guard_mode"`
	Verdict         string    `json:"verdict,omitempty"`
	Summary         string    `json:"summary,omitempty"`
	ArtifactDir     string    `json:"artifact_dir"`
	CleanBefore     bool      `json:"clean_before"`
	CleanAfter      bool      `json:"clean_after"`
	DeniedCount     int       `json:"denied_count"`
	Status          string    `json:"status"`
	FinishedAt      time.Time `json:"finished_at"`
}

// ValidGuardMode 判断守卫模式枚举是否合法。
func ValidGuardMode(m GuardMode) bool {
	return m == GuardModeStandard || m == GuardModeStrict
}

// ValidGuardDecision 判断三态裁决枚举是否合法。
func ValidGuardDecision(d GuardDecision) bool {
	return d == GuardDecisionAllow || d == GuardDecisionAsk || d == GuardDecisionDeny
}

// ValidInputTrustBoundary 判断输入信任边界枚举是否合法。
func ValidInputTrustBoundary(b InputTrustBoundary) bool {
	switch b {
	case TrustSystem, TrustUserConfirmed, TrustExternalText, TrustHandoffContext:
		return true
	}
	return false
}

// IsUntrustedInputBoundary 判断输入边界是否属于禁止提权的不可信文本或交接上下文。
func IsUntrustedInputBoundary(b InputTrustBoundary) bool {
	return b == TrustExternalText || b == TrustHandoffContext
}

// ValidateExecutionCharter 校验严格/标准执行宪章的必填字段与路径范围。
func ValidateExecutionCharter(c ExecutionCharter) error {
	if strings.TrimSpace(c.TributaryID) == "" || !ValidAttemptID(c.AttemptID) {
		return fmt.Errorf("charter requires tributary_id and valid attempt_id")
	}
	switch c.Role {
	case RolePlanner, RoleBuilder, RoleReviewer:
	default:
		return fmt.Errorf("charter has unsupported role: %q", c.Role)
	}
	if !ValidGuardMode(c.GuardMode) {
		return fmt.Errorf("charter has unsupported guard_mode: %q", c.GuardMode)
	}
	if strings.TrimSpace(c.PolicyVersion) == "" {
		return fmt.Errorf("charter requires policy_version")
	}
	if c.Role != RoleReviewer && len(c.AllowedScope) == 0 {
		return fmt.Errorf("charter requires non-empty allowed_scope for role %q", c.Role)
	}
	seen := make(map[string]bool, len(c.AllowedScope))
	for _, p := range c.AllowedScope {
		if err := ValidateScopePath(p); err != nil {
			return fmt.Errorf("charter allowed_scope: %w", err)
		}
		if seen[p] {
			return fmt.Errorf("charter duplicate allowed_scope: %q", p)
		}
		seen[p] = true
	}
	if c.TimeoutSeconds < 0 {
		return fmt.Errorf("charter timeout_seconds must be non-negative")
	}
	if c.DeclaredAt.IsZero() {
		return fmt.Errorf("charter requires declared_at")
	}
	return nil
}

// ValidateGuardDecisionRecord 校验脱敏后的权限裁决审计记录。
func ValidateGuardDecisionRecord(r GuardDecisionRecord) error {
	if strings.TrimSpace(r.RecordID) == "" || strings.TrimSpace(r.TributaryID) == "" || !ValidAttemptID(r.AttemptID) {
		return fmt.Errorf("decision record requires record_id, tributary_id and valid attempt_id")
	}
	if strings.TrimSpace(r.PolicyVersion) == "" || strings.TrimSpace(r.Operation) == "" {
		return fmt.Errorf("decision record requires policy_version and operation")
	}
	if !ValidInputTrustBoundary(r.InputTrustBoundary) {
		return fmt.Errorf("decision record has unsupported input_trust_boundary: %q", r.InputTrustBoundary)
	}
	if !ValidGuardDecision(r.Decision) {
		return fmt.Errorf("decision record has unsupported decision: %q", r.Decision)
	}
	if r.DurationMs < 0 {
		return fmt.Errorf("decision record duration_ms must be non-negative")
	}
	if r.DecidedAt.IsZero() {
		return fmt.Errorf("decision record requires decided_at")
	}
	return nil
}

// normalizePolicyPath 规范化相对/绝对策略路径（统一斜杠、折叠重复斜杠、解析 . 与 ..、转小写）。
func normalizePolicyPath(p string) string {
	s := strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	if s == "" {
		return ""
	}
	isAbs := strings.HasPrefix(s, "/")
	drive := ""
	if len(s) >= 2 && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) && s[1] == ':' {
		drive = strings.ToLower(s[:2])
		s = s[2:]
		if strings.HasPrefix(s, "/") {
			isAbs = true
		}
	}
	parts := strings.Split(s, "/")
	var stack []string
	for _, seg := range parts {
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(stack) > 0 && stack[len(stack)-1] != ".." {
				stack = stack[:len(stack)-1]
			} else if !isAbs {
				stack = append(stack, "..")
			}
		default:
			stack = append(stack, strings.ToLower(seg))
		}
	}
	joined := strings.Join(stack, "/")
	if drive != "" {
		if isAbs {
			return drive + "/" + joined
		}
		return drive + joined
	}
	if isAbs {
		return "/" + joined
	}
	return joined
}

// IsCapabilityRevoked 判断目标操作与路径在给定策略版本下是否命中生效中的撤权项。
// 调用方如持有 workDir，应先将绝对路径转换为相对 workDir 的路径后再传入。
func IsCapabilityRevoked(revocations []CapabilityRevocation, tributaryID, capability, targetPath, policyVersion string) bool {
	cleanTarget := normalizePolicyPath(targetPath)
	for _, rev := range revocations {
		if !rev.Active || rev.TributaryID != tributaryID {
			continue
		}
		if rev.PolicyVersion != "" && policyVersion != "" && rev.PolicyVersion != policyVersion {
			continue
		}
		if rev.Capability != "" && rev.Capability != "*" && rev.Capability != capability {
			continue
		}
		prefix := normalizePolicyPath(rev.TargetPrefix)
		if prefix == "" ||
			(prefix == "/" && strings.HasPrefix(cleanTarget, "/")) ||
			cleanTarget == prefix ||
			strings.HasPrefix(cleanTarget, prefix+"/") {
			return true
		}
	}
	return false
}

// IsScopeRevoked 判断目标能力及其范围集合是否命中生效中的撤权项（覆盖空范围与父/子路径双向重叠）。
func IsScopeRevoked(revocations []CapabilityRevocation, tributaryID, capability string, scope []string, policyVersion string) bool {
	for _, rev := range revocations {
		if !rev.Active || rev.TributaryID != tributaryID {
			continue
		}
		if rev.PolicyVersion != "" && policyVersion != "" && rev.PolicyVersion != policyVersion {
			continue
		}
		if rev.Capability != "" && rev.Capability != "*" && rev.Capability != capability {
			continue
		}
		prefix := normalizePolicyPath(rev.TargetPrefix)
		if prefix == "" || len(scope) == 0 {
			return true
		}
		for _, p := range scope {
			clean := normalizePolicyPath(p)
			if (prefix == "/" && strings.HasPrefix(clean, "/")) ||
				clean == prefix ||
				strings.HasPrefix(clean, prefix+"/") ||
				strings.HasPrefix(prefix, clean+"/") {
				return true
			}
		}
	}
	return false
}

// IsGuardApprovalGrantValid 校验单次例外审批授权是否仍匹配当前尝试、操作、路径与策略版本。
func IsGuardApprovalGrantValid(g GuardApprovalGrant, tributaryID, attemptID, operation, targetPath, policyVersion string) bool {
	if g.Used || g.Revoked {
		return false
	}
	return g.TributaryID == tributaryID &&
		g.AttemptID == attemptID &&
		g.Operation == operation &&
		g.TargetPath == targetPath &&
		g.PolicyVersion == policyVersion
}
