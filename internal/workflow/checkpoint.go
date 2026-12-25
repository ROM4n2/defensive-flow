package workflow

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	// CheckpointSchemaVersion 标识尝试恢复检查点当前支持的 schema 版本（独立于应用版本）。
	CheckpointSchemaVersion = 1
	// DefaultPolicyVersion 是 Wave 2A 默认策略版本槽（供 Wave 2B 严格守卫演进）。
	DefaultPolicyVersion = "default-v1"
	// GuardStateStandard 是默认守卫状态槽。
	GuardStateStandard = "standard"
)

// AttemptStatus 表示单次支流执行尝试的持久化状态。
type AttemptStatus string

const (
	AttemptStatusRunning           AttemptStatus = "running"
	AttemptStatusCompleted         AttemptStatus = "completed"
	AttemptStatusInterrupted       AttemptStatus = "interrupted"
	AttemptStatusNeedsConfirmation AttemptStatus = "needs_confirmation"
	AttemptStatusRecovered         AttemptStatus = "recovered"
	AttemptStatusAbandoned         AttemptStatus = "abandoned"
	AttemptStatusFailed            AttemptStatus = "failed"
	AttemptStatusCancelled         AttemptStatus = "cancelled"
)

// RecoveryDisposition 表示只读现场核对后的确定性恢复裁决。
type RecoveryDisposition string

const (
	RecoveryNone               RecoveryDisposition = "none"
	RecoveryRecoveredCandidate RecoveryDisposition = "recovered_candidate"
	RecoveryInterruptedNoEdit  RecoveryDisposition = "interrupted_no_edit"
	RecoveryNeedsConfirmation  RecoveryDisposition = "needs_confirmation"
	RecoveryIncompatibleSchema RecoveryDisposition = "incompatible_schema"
	RecoveryCorruptRecord      RecoveryDisposition = "corrupt_record"
)

// CandidateSource 记录候选提交的归属来源，便于区分自动提交、trailer 恢复与人工认领。
type CandidateSource string

const (
	CandidateSourceFlowCommit       CandidateSource = "flow_commit"
	CandidateSourceRecoveredTrailer CandidateSource = "recovered_trailer"
	CandidateSourceManualClaim      CandidateSource = "manual_claim"
)

// ApprovalBinding 将一次人工确认绑定到确切的支流、尝试、候选、规约与策略版本。
type ApprovalBinding struct {
	TributaryID   string    `json:"tributary_id"`
	AttemptID     string    `json:"attempt_id"`
	CandidateSHA  string    `json:"candidate_sha"`
	SpecVersion   int       `json:"spec_version"`
	SpecSHA256    string    `json:"spec_sha256"`
	PolicyVersion string    `json:"policy_version"`
	CriterionID   string    `json:"criterion_id"`
	Note          string    `json:"note,omitempty"`
	ConfirmedAt   time.Time `json:"confirmed_at"`
	Revoked       bool      `json:"revoked,omitempty"`
}

// HandoffSummary 记录尝试检查点挂载的跨 Agent 可移植交接轻量摘要。
type HandoffSummary struct {
	HandoffID     string      `json:"handoff_id"`
	Kind          HandoffKind `json:"kind,omitempty"`
	ContentSHA256 string      `json:"content_sha256,omitempty"`
	Goal          string      `json:"goal"`
	Scope         []string    `json:"scope,omitempty"`
	NextStep      string      `json:"next_step,omitempty"`
}

// AttemptCheckpoint 是落盘于 checkpoint.json 的版本化崩溃恢复检查点。
type AttemptCheckpoint struct {
	SchemaVersion    int               `json:"schema_version"`
	TributaryID      string            `json:"tributary_id"`
	SessionID        string            `json:"session_id"`
	AttemptID        string            `json:"attempt_id"`
	AttemptSeq       int               `json:"attempt_seq"`
	WorktreePath     string            `json:"worktree_path"`
	BranchRef        string            `json:"branch_ref"`
	StartSHA         string            `json:"start_sha"`
	CandidateSHA     string            `json:"candidate_sha,omitempty"`
	CandidateSource  CandidateSource   `json:"candidate_source,omitempty"`
	Status           AttemptStatus     `json:"status"`
	PolicyVersion    string            `json:"policy_version,omitempty"`
	GuardState       string            `json:"guard_state,omitempty"`
	HandoffID        string            `json:"handoff_id,omitempty"`
	Handoff          *HandoffSummary   `json:"handoff,omitempty"`
	ApprovalBindings []ApprovalBinding `json:"approval_bindings,omitempty"`
	ExternalRefs     map[string]string `json:"external_refs,omitempty"`
	StartedAt        time.Time         `json:"started_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

// WorktreeProbeFacts 描述从隔离 Worktree 中只读采集到的 Git 归属事实。
type WorktreeProbeFacts struct {
	Exists           bool
	PathMatched      bool
	CommonDirMatched bool
	ExpectedBranch   string
	ActualBranch     string
	DetachedHEAD     bool
	Clean            bool
	DirtyPaths       []string
	StartSHA         string
	HeadSHA          string
	StartIsAncestor  bool
	AttemptIDMatched bool
	TributaryMatched bool
}

// RecoveryObservation 是供快照、CLI 与 UI 展示的只读恢复现场与建议结论。
type RecoveryObservation struct {
	Disposition       RecoveryDisposition `json:"disposition"`
	Reason            string              `json:"reason,omitempty"`
	AttemptID         string              `json:"attempt_id,omitempty"`
	WorktreePath      string              `json:"worktree_path,omitempty"`
	ExpectedBranch    string              `json:"expected_branch,omitempty"`
	ActualBranch      string              `json:"actual_branch,omitempty"`
	StartSHA          string              `json:"start_sha,omitempty"`
	HeadSHA           string              `json:"head_sha,omitempty"`
	Clean             bool                `json:"clean"`
	DirtyPaths        []string            `json:"dirty_paths,omitempty"`
	CanClaimCandidate bool                `json:"can_claim_candidate"`
	DiskSchemaVersion int                 `json:"disk_schema_version,omitempty"`
	SupportedMin      int                 `json:"supported_min,omitempty"`
	SupportedMax      int                 `json:"supported_max,omitempty"`
}

// ValidAttemptID 校验尝试标识（小写字母/数字开头，仅含小写字母、数字、-、_，长度 <= 64）。
func ValidAttemptID(s string) bool {
	return ValidCriterionID(s)
}

func validAttemptStatus(status AttemptStatus) bool {
	switch status {
	case AttemptStatusRunning, AttemptStatusCompleted, AttemptStatusInterrupted,
		AttemptStatusNeedsConfirmation, AttemptStatusRecovered, AttemptStatusAbandoned,
		AttemptStatusFailed, AttemptStatusCancelled:
		return true
	}
	return false
}

func validCandidateSource(src CandidateSource) bool {
	switch src {
	case "", CandidateSourceFlowCommit, CandidateSourceRecoveredTrailer, CandidateSourceManualClaim:
		return true
	}
	return false
}

// ValidateApprovalBinding 校验持久化人工确认绑定记录的结构完整性。
func ValidateApprovalBinding(b ApprovalBinding) error {
	if strings.TrimSpace(b.TributaryID) == "" || !ValidAttemptID(b.AttemptID) {
		return fmt.Errorf("invalid approval binding tributary or attempt id")
	}
	if !validHex(b.CandidateSHA, 40) || b.SpecVersion < 1 || !validHex(b.SpecSHA256, 64) {
		return fmt.Errorf("invalid approval binding candidate or spec reference")
	}
	if !ValidCriterionID(b.CriterionID) {
		return fmt.Errorf("invalid approval binding criterion id: %q", b.CriterionID)
	}
	return nil
}

// IsApprovalBindingValid 判断已有人工确认绑定是否仍适用于当前候选、规约与策略版本。
func IsApprovalBindingValid(b ApprovalBinding, tribID, attemptID, candSHA string, specVersion int, specSHA, policyVersion string) bool {
	if b.Revoked {
		return false
	}
	return b.TributaryID == tribID &&
		b.AttemptID == attemptID &&
		b.CandidateSHA == candSHA &&
		b.SpecVersion == specVersion &&
		b.SpecSHA256 == specSHA &&
		b.PolicyVersion == policyVersion
}

// ValidateAttemptCheckpoint 校验崩溃恢复检查点核心字段与扩展槽合法性。
func ValidateAttemptCheckpoint(cp AttemptCheckpoint) error {
	if cp.SchemaVersion != CheckpointSchemaVersion {
		return fmt.Errorf("unsupported checkpoint schema version: %d", cp.SchemaVersion)
	}
	if strings.TrimSpace(cp.TributaryID) == "" || strings.TrimSpace(cp.SessionID) == "" {
		return fmt.Errorf("checkpoint requires tributary_id and session_id")
	}
	if !ValidAttemptID(cp.AttemptID) || cp.AttemptSeq < 1 {
		return fmt.Errorf("invalid checkpoint attempt_id or attempt_seq")
	}
	if strings.TrimSpace(cp.WorktreePath) == "" || strings.TrimSpace(cp.BranchRef) == "" {
		return fmt.Errorf("checkpoint requires worktree_path and branch_ref")
	}
	if !validHex(cp.StartSHA, 40) {
		return fmt.Errorf("invalid checkpoint start_sha: %q", cp.StartSHA)
	}
	if cp.CandidateSHA != "" && !validHex(cp.CandidateSHA, 40) {
		return fmt.Errorf("invalid checkpoint candidate_sha: %q", cp.CandidateSHA)
	}
	if !validCandidateSource(cp.CandidateSource) || !validAttemptStatus(cp.Status) {
		return fmt.Errorf("invalid checkpoint candidate_source or status")
	}
	if cp.StartedAt.IsZero() {
		return fmt.Errorf("checkpoint requires started_at")
	}
	if cp.Handoff != nil {
		if cp.Handoff.Kind != "" && !ValidHandoffKind(cp.Handoff.Kind) {
			return fmt.Errorf("checkpoint handoff invalid kind: %q", cp.Handoff.Kind)
		}
		if cp.Handoff.ContentSHA256 != "" && !validHex(cp.Handoff.ContentSHA256, 64) {
			return fmt.Errorf("checkpoint handoff invalid content_sha256")
		}
		for _, p := range cp.Handoff.Scope {
			if err := ValidateScopePath(p); err != nil {
				return fmt.Errorf("checkpoint handoff scope: %w", err)
			}
		}
	}
	for i, b := range cp.ApprovalBindings {
		if err := ValidateApprovalBinding(b); err != nil {
			return fmt.Errorf("checkpoint approval_bindings[%d]: %w", i, err)
		}
	}
	return nil
}

// DecideRecoveryDisposition 根据只读 Git 现场事实纯函数式裁决恢复去向。
func DecideRecoveryDisposition(f WorktreeProbeFacts) RecoveryObservation {
	obs := RecoveryObservation{
		ExpectedBranch: f.ExpectedBranch,
		ActualBranch:   f.ActualBranch,
		StartSHA:       f.StartSHA,
		HeadSHA:        f.HeadSHA,
		Clean:          f.Clean,
		DirtyPaths:     slices.Clone(f.DirtyPaths),
	}
	needsConfirm := func(reason string, canClaim bool) RecoveryObservation {
		obs.Disposition = RecoveryNeedsConfirmation
		obs.Reason = reason
		obs.CanClaimCandidate = canClaim
		return obs
	}
	if !f.Exists {
		return needsConfirm("隔离 Worktree 目录不存在", false)
	}
	if !f.PathMatched || !f.CommonDirMatched {
		return needsConfirm("工作树路径或仓库归属与检查点不一致", false)
	}
	if f.DetachedHEAD {
		return needsConfirm("工作树处于 detached HEAD 状态", false)
	}
	if f.ExpectedBranch == "" || f.ActualBranch != f.ExpectedBranch {
		return needsConfirm("工作树当前分支与检查点预期分支不一致", false)
	}
	if !f.Clean {
		return needsConfirm("工作树存在未提交或未跟踪改动", false)
	}
	if f.HeadSHA == "" || f.StartSHA == "" {
		return needsConfirm("无法确认工作树 HEAD 或起始提交", false)
	}
	if f.HeadSHA == f.StartSHA {
		obs.Disposition = RecoveryInterruptedNoEdit
		obs.Reason = "工作区干净且无新增提交"
		return obs
	}
	if !f.StartIsAncestor {
		return needsConfirm("当前 HEAD 非起始提交的后代（历史可能已重写）", false)
	}
	if f.AttemptIDMatched && f.TributaryMatched {
		obs.Disposition = RecoveryRecoveredCandidate
		obs.Reason = "HEAD 携带匹配的尝试与支流归属 trailer"
		obs.CanClaimCandidate = true
		return obs
	}
	return needsConfirm("检测到新增提交，但缺少匹配的 DFS-Attempt-ID/DFS-Tributary-ID trailer", true)
}
