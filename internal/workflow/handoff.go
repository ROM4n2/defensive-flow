package workflow

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// HandoffSchemaVersion 标识跨 Agent 交接信封与接纳账本当前支持的唯一 schema 版本。
const HandoffSchemaVersion = 1

// HandoffKind 表示交接信封的类型。
type HandoffKind string

const (
	HandoffKindRole         HandoffKind = "role_handoff"
	HandoffKindExecutor     HandoffKind = "executor_handoff"
	HandoffKindCrossProject HandoffKind = "cross_project_handoff"
)

// HandoffPreviewVerdict 表示只读预览后的确定性裁决。
type HandoffPreviewVerdict string

const (
	HandoffVerdictReady             HandoffPreviewVerdict = "ready"
	HandoffVerdictNeedsConfirmation HandoffPreviewVerdict = "needs_confirmation"
	HandoffVerdictBlockedDuplicate  HandoffPreviewVerdict = "blocked_duplicate"
	HandoffVerdictBlockedGuard      HandoffPreviewVerdict = "blocked_guard"
	HandoffVerdictBlockedInvalid    HandoffPreviewVerdict = "blocked_invalid"
)

// HandoffRiskFlag 标注交接预览发现的显式风险标签。
type HandoffRiskFlag string

const (
	HandoffRiskStaleCandidate     HandoffRiskFlag = "stale_candidate"
	HandoffRiskStaleSpec          HandoffRiskFlag = "stale_spec"
	HandoffRiskStalePolicy        HandoffRiskFlag = "stale_policy"
	HandoffRiskCrossProject       HandoffRiskFlag = "cross_project"
	HandoffRiskScopeExpanded      HandoffRiskFlag = "scope_expanded"
	HandoffRiskDuplicate          HandoffRiskFlag = "duplicate"
	HandoffRiskGuardPaused        HandoffRiskFlag = "guard_paused"
	HandoffRiskCapabilityRevoked  HandoffRiskFlag = "capability_revoked"
	HandoffRiskUntrustedOrigin    HandoffRiskFlag = "untrusted_origin"
	HandoffRiskIncompatibleSchema HandoffRiskFlag = "incompatible_schema"
)

// HandoffSource 记录交接信封来源的最小溯源信息。
type HandoffSource struct {
	RepoID          string `json:"repo_id"`
	SessionID       string `json:"session_id"`
	TributaryID     string `json:"tributary_id"`
	AttemptID       string `json:"attempt_id"`
	Role            Role   `json:"role"`
	ExecutorProfile string `json:"executor_profile,omitempty"`
	WorktreePath    string `json:"worktree_path,omitempty"`
	BranchRef       string `json:"branch_ref,omitempty"`
}

// HandoffTarget 声明期望接收方角色、执行器与允许操作范围。
type HandoffTarget struct {
	Role            Role     `json:"role"`
	ExecutorProfile string   `json:"executor_profile,omitempty"`
	AllowedScope    []string `json:"allowed_scope,omitempty"`
}

// HandoffEnvelope 是脱敏、可审计、只读上下文的跨 Agent 交接信封（schema_version = 1）。
// 它仅标注 TrustHandoffContext 边界，绝不是权限、审批或有效验收证明。
type HandoffEnvelope struct {
	SchemaVersion   int               `json:"schema_version"`
	HandoffID       string            `json:"handoff_id"`
	Kind            HandoffKind       `json:"kind"`
	CreatedAt       time.Time         `json:"created_at"`
	Source          HandoffSource     `json:"source"`
	Target          HandoffTarget     `json:"target"`
	Goal            string            `json:"goal"`
	SpecVersion     int               `json:"spec_version,omitempty"`
	SpecSHA256      string            `json:"spec_sha256,omitempty"`
	CandidateSHA    string            `json:"candidate_sha,omitempty"`
	DecisionRefs    []string          `json:"decision_refs,omitempty"`
	EvidenceRefs    []string          `json:"evidence_refs,omitempty"`
	UnfinishedItems []string          `json:"unfinished_items,omitempty"`
	BlockingReason  string            `json:"blocking_reason,omitempty"`
	PolicyVersion   string            `json:"policy_version"`
	GuardState      string            `json:"guard_state"`
	ContentSHA256   string            `json:"content_sha256"`
	ExternalRefs    map[string]string `json:"external_refs,omitempty"`
}

// HandoffPreviewFacts 汇总从当前磁盘、Git 与守卫权威状态只读采集的事实。
// ContentHashMismatch 由 L1/L2 计算 canonical SHA-256 后填入（保持 workflow 零 JSON/crypto 依赖）。
type HandoffPreviewFacts struct {
	TargetRepoID        string
	TargetTributaryID   string
	CurrentCandidateSHA string
	WorktreeClean       bool
	CurrentSpecVersion  int
	CurrentSpecSHA256   string
	CurrentPolicyVer    string
	CurrentGuardState     string
	SourceAllowedScope    []string
	TargetProfileOverride bool
	Duplicate             bool
	CapabilityRevoked     bool
	SchemaIncompatible    bool
	UntrustedOrigin       bool
	ContentHashMismatch   bool
}

// HandoffPreview 是只读预览与一致性核验的确定性裁决输出。
type HandoffPreview struct {
	HandoffID                string                `json:"handoff_id"`
	Kind                     HandoffKind           `json:"kind"`
	Verdict                  HandoffPreviewVerdict `json:"verdict"`
	TrustBoundary            InputTrustBoundary    `json:"trust_boundary"`
	RequiresExplicitApproval bool                  `json:"requires_explicit_approval"`
	CanAccept                bool                  `json:"can_accept"`
	ContentSHA256            string                `json:"content_sha256,omitempty"`
	RiskFlags                []HandoffRiskFlag     `json:"risk_flags,omitempty"`
	Reasons                  []string              `json:"reasons,omitempty"`
}

// HandoffAcceptance 记录一次已接纳交接的可撤销绑定，用于幂等去重与撤权失效。
type HandoffAcceptance struct {
	HandoffID         string      `json:"handoff_id"`
	ContentSHA256     string      `json:"content_sha256"`
	Kind              HandoffKind `json:"kind"`
	RecipientProfile  string      `json:"recipient_profile,omitempty"`
	RecipientRole     Role        `json:"recipient_role"`
	TargetRepoID      string      `json:"target_repo_id"`
	TargetTributaryID string      `json:"target_tributary_id"`
	AllowedScope      []string    `json:"allowed_scope,omitempty"`
	PolicyVersion     string      `json:"policy_version"`
	NewAttemptID      string      `json:"new_attempt_id,omitempty"`
	ConfirmedByUser   bool        `json:"confirmed_by_user"`
	Revoked           bool        `json:"revoked,omitempty"`
	AcceptedAt        time.Time   `json:"accepted_at"`
}

// HandoffLedger 是落盘于 handoffs/accepted.json 的单版本幂等接纳账本。
type HandoffLedger struct {
	SchemaVersion int                 `json:"schema_version"`
	Acceptances   []HandoffAcceptance `json:"acceptances,omitempty"`
	UpdatedAt     time.Time           `json:"updated_at"`
}

// ValidHandoffID 校验交接标识（小写字母/数字开头，仅含小写字母、数字、-、_，长度 <= 64）。
func ValidHandoffID(s string) bool { return ValidCriterionID(s) }

// ValidHandoffKind 判断交接类型枚举是否合法。
func ValidHandoffKind(k HandoffKind) bool {
	return k == HandoffKindRole || k == HandoffKindExecutor || k == HandoffKindCrossProject
}

func validWorkflowRole(r Role) bool {
	return r == RolePlanner || r == RoleBuilder || r == RoleReviewer
}

func rolePrivilegeRank(r Role) int {
	switch r {
	case RoleReviewer:
		return 1
	case RolePlanner:
		return 2
	case RoleBuilder:
		return 3
	default:
		return 0
	}
}

// IsRoleEscalated 判断目标角色权限是否高于来源角色。
func IsRoleEscalated(sourceRole, targetRole Role) bool {
	return rolePrivilegeRank(targetRole) > rolePrivilegeRank(sourceRole)
}

// IsScopeExpanded 判断目标允许路径集合是否超出基准范围（Fail-Closed）。
func IsScopeExpanded(baseScope, targetScope []string) bool {
	if len(baseScope) == 0 && len(targetScope) == 0 {
		return false
	}
	if len(baseScope) == 0 || len(targetScope) == 0 {
		return true
	}
	for _, tgt := range targetScope {
		if !slices.ContainsFunc(baseScope, func(base string) bool {
			return tgt == base || strings.HasPrefix(tgt, base+"/")
		}) {
			return true
		}
	}
	return false
}

func validateUniqueScopeList(scope []string) error {
	seen := make(map[string]bool, len(scope))
	for _, p := range scope {
		if err := ValidateScopePath(p); err != nil {
			return err
		}
		if seen[p] {
			return fmt.Errorf("duplicate scope path: %q", p)
		}
		seen[p] = true
	}
	return nil
}

// ValidateHandoffEnvelope 校验交接信封的 schema 版本、标识、角色、范围、摘要格式与引用一致性。
func ValidateHandoffEnvelope(env HandoffEnvelope) error {
	if env.SchemaVersion != HandoffSchemaVersion {
		return fmt.Errorf("unsupported handoff schema version: %d", env.SchemaVersion)
	}
	if !ValidHandoffID(env.HandoffID) || !ValidHandoffKind(env.Kind) || env.CreatedAt.IsZero() {
		return fmt.Errorf("invalid handoff_id, kind, or created_at")
	}
	if strings.TrimSpace(env.Source.RepoID) == "" || strings.TrimSpace(env.Source.SessionID) == "" ||
		strings.TrimSpace(env.Source.TributaryID) == "" || !ValidAttemptID(env.Source.AttemptID) {
		return fmt.Errorf("invalid handoff source identity")
	}
	if !validWorkflowRole(env.Source.Role) || !validWorkflowRole(env.Target.Role) {
		return fmt.Errorf("invalid handoff source or target role")
	}
	if err := validateUniqueScopeList(env.Target.AllowedScope); err != nil {
		return fmt.Errorf("handoff target allowed_scope: %w", err)
	}
	if strings.TrimSpace(env.Goal) == "" || strings.TrimSpace(env.PolicyVersion) == "" {
		return fmt.Errorf("handoff requires non-empty goal and policy_version")
	}
	if env.CandidateSHA != "" && !validHex(env.CandidateSHA, 40) {
		return fmt.Errorf("invalid handoff candidate_sha: %q", env.CandidateSHA)
	}
	if (env.SpecVersion > 0) != (env.SpecSHA256 != "") {
		return fmt.Errorf("handoff spec_version and spec_sha256 must be set together")
	}
	if env.SpecSHA256 != "" && !validHex(env.SpecSHA256, 64) {
		return fmt.Errorf("invalid handoff spec_sha256: %q", env.SpecSHA256)
	}
	if env.ContentSHA256 != "" && !validHex(env.ContentSHA256, 64) {
		return fmt.Errorf("invalid handoff content_sha256: %q", env.ContentSHA256)
	}
	return nil
}

// ValidateHandoffLedger 校验幂等接纳账本的版本、主键唯一性与绑定字段。
func ValidateHandoffLedger(l HandoffLedger) error {
	if l.SchemaVersion != HandoffSchemaVersion {
		return fmt.Errorf("unsupported handoff ledger schema version: %d", l.SchemaVersion)
	}
	seen := make(map[string]bool, len(l.Acceptances))
	for i, a := range l.Acceptances {
		if !ValidHandoffID(a.HandoffID) || seen[a.HandoffID] {
			return fmt.Errorf("ledger[%d]: invalid or duplicate handoff_id %q", i, a.HandoffID)
		}
		seen[a.HandoffID] = true
		if !ValidHandoffKind(a.Kind) || !validHex(a.ContentSHA256, 64) {
			return fmt.Errorf("ledger[%d]: invalid kind or content_sha256", i)
		}
		if !validWorkflowRole(a.RecipientRole) || strings.TrimSpace(a.TargetRepoID) == "" ||
			strings.TrimSpace(a.TargetTributaryID) == "" || strings.TrimSpace(a.PolicyVersion) == "" {
			return fmt.Errorf("ledger[%d]: incomplete recipient or target binding", i)
		}
		if err := validateUniqueScopeList(a.AllowedScope); err != nil {
			return fmt.Errorf("ledger[%d] allowed_scope: %w", i, err)
		}
		if a.AcceptedAt.IsZero() {
			return fmt.Errorf("ledger[%d]: missing accepted_at", i)
		}
	}
	return nil
}

// EvaluateHandoffPreview 根据权威现场事实纯函数式计算交接只读预览裁决与风险标签。
func EvaluateHandoffPreview(env HandoffEnvelope, f HandoffPreviewFacts) HandoffPreview {
	p := HandoffPreview{
		HandoffID:     env.HandoffID,
		Kind:          env.Kind,
		TrustBoundary: TrustHandoffContext,
		ContentSHA256: env.ContentSHA256,
	}
	addRisk := func(flag HandoffRiskFlag, reason string) {
		if !slices.Contains(p.RiskFlags, flag) {
			p.RiskFlags = append(p.RiskFlags, flag)
		}
		p.Reasons = append(p.Reasons, reason)
	}

	invalid := f.SchemaIncompatible || env.SchemaVersion != HandoffSchemaVersion
	if invalid {
		addRisk(HandoffRiskIncompatibleSchema, fmt.Sprintf("不支持的交接信封 schema_version=%d", env.SchemaVersion))
	}
	if err := ValidateHandoffEnvelope(env); err != nil {
		if env.SchemaVersion == HandoffSchemaVersion {
			addRisk(HandoffRiskUntrustedOrigin, "交接信封结构或来源信息不合法: "+err.Error())
		}
		invalid = true
	} else if f.UntrustedOrigin || f.ContentHashMismatch || env.ContentSHA256 == "" {
		addRisk(HandoffRiskUntrustedOrigin, "交接信封来源不可信或内容摘要不匹配")
		invalid = true
	}

	guardBlocked := f.CurrentGuardState == GuardStatePausedFailure || env.GuardState == GuardStatePausedFailure
	if guardBlocked {
		addRisk(HandoffRiskGuardPaused, "守卫处于 paused_guard_failure 状态，已阻止交接派工")
	}
	if f.CapabilityRevoked {
		addRisk(HandoffRiskCapabilityRevoked, "相关能力或绑定已被撤销，已阻止交接派工")
		guardBlocked = true
	}
	if f.Duplicate {
		addRisk(HandoffRiskDuplicate, "相同 handoff_id 已处理，禁止重复派工")
	}

	needsConfirm := env.Kind == HandoffKindCrossProject || (f.TargetRepoID != "" && env.Source.RepoID != f.TargetRepoID)
	if needsConfirm {
		addRisk(HandoffRiskCrossProject, "跨项目交接需人工确认最小必要内容并签署可撤销绑定")
	}
	scopeExpanded := IsRoleEscalated(env.Source.Role, env.Target.Role) ||
		(env.Target.Role == RoleReviewer && len(env.Target.AllowedScope) > 0) ||
		(env.Target.Role != RoleReviewer && (len(f.SourceAllowedScope) > 0 || len(env.Target.AllowedScope) > 0) &&
			IsScopeExpanded(f.SourceAllowedScope, env.Target.AllowedScope))
	if scopeExpanded {
		addRisk(HandoffRiskScopeExpanded, "目标角色或允许写入范围超出源任务边界，需显式二次确认")
		needsConfirm = true
	}
	if !f.WorktreeClean || (env.CandidateSHA != "" && (f.CurrentCandidateSHA == "" || env.CandidateSHA != f.CurrentCandidateSHA)) {
		addRisk(HandoffRiskStaleCandidate, "当前候选提交已变化或工作树存在未提交改动")
		needsConfirm = true
	}
	if env.SpecSHA256 != "" && (env.SpecVersion != f.CurrentSpecVersion || env.SpecSHA256 != f.CurrentSpecSHA256) {
		addRisk(HandoffRiskStaleSpec, "验收规约版本或摘要已发生漂移，旧验收不会转移为新候选证据")
		needsConfirm = true
	}
	if f.CurrentPolicyVer != "" && env.PolicyVersion != f.CurrentPolicyVer {
		addRisk(HandoffRiskStalePolicy, fmt.Sprintf("交接策略版本 %s 与当前 %s 不一致，需重新核验并显式确认", env.PolicyVersion, f.CurrentPolicyVer))
		needsConfirm = true
	}
	if f.TargetProfileOverride {
		needsConfirm = true
	}

	switch {
	case invalid:
		p.Verdict, p.RequiresExplicitApproval, p.CanAccept = HandoffVerdictBlockedInvalid, true, false
	case guardBlocked:
		p.Verdict, p.RequiresExplicitApproval, p.CanAccept = HandoffVerdictBlockedGuard, true, false
	case f.Duplicate:
		p.Verdict, p.RequiresExplicitApproval, p.CanAccept = HandoffVerdictBlockedDuplicate, false, false
	case needsConfirm:
		p.Verdict, p.RequiresExplicitApproval, p.CanAccept = HandoffVerdictNeedsConfirmation, true, true
	case env.Kind == HandoffKindRole && env.Target.Role == RoleReviewer:
		p.Verdict, p.RequiresExplicitApproval, p.CanAccept = HandoffVerdictReady, false, true
	default:
		p.Verdict, p.RequiresExplicitApproval, p.CanAccept = HandoffVerdictReady, true, true
	}
	return p
}
