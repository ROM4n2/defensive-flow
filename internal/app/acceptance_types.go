package app

import (
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// AcceptanceSummary 是支流胶囊与汇流卡展示的 L0 紧凑验收摘要。
type AcceptanceSummary struct {
	HasSpec           bool                      `json:"has_spec"`
	HasEvidence       bool                      `json:"has_evidence"`
	SpecVersion       int                       `json:"spec_version,omitempty"`
	SpecSHA256        string                    `json:"spec_sha256,omitempty"`
	AllRequiredPassed bool                      `json:"all_required_passed"`
	Counts            workflow.AcceptanceCounts `json:"counts"`
	Label             string                    `json:"label"`
	GateEligible      bool                      `json:"gate_eligible"`
	GateReason        string                    `json:"gate_reason,omitempty"`
}

// AcceptanceVersionSummary 是历史规约版本的只读摘要。
type AcceptanceVersionSummary struct {
	SpecVersion       int                       `json:"spec_version"`
	SpecSHA256        string                    `json:"spec_sha256"`
	HasTable          bool                      `json:"has_table"`
	AllRequiredPassed bool                      `json:"all_required_passed"`
	Counts            workflow.AcceptanceCounts `json:"counts"`
	Summary           string                    `json:"summary,omitempty"`
}

// AcceptanceView 是验收规约与证据表的渐进式披露视图（L0 汇总 + L1 逐条 + L2 证据引用）。
type AcceptanceView struct {
	TributaryID       string                            `json:"tributary_id"`
	CandidateSHA      string                            `json:"candidate_sha,omitempty"`
	IsCurrent         bool                              `json:"is_current"`
	HasSpec           bool                              `json:"has_spec"`
	HasEvidence       bool                              `json:"has_evidence"`
	SpecVersion       int                               `json:"spec_version,omitempty"`
	SpecSHA256        string                            `json:"spec_sha256,omitempty"`
	AllRequiredPassed bool                              `json:"all_required_passed"`
	GateEligible      bool                              `json:"gate_eligible"`
	GateReason        string                            `json:"gate_reason,omitempty"`
	Counts            workflow.AcceptanceCounts         `json:"counts"`
	Summary           string                            `json:"summary"`
	Spec              *workflow.AcceptanceSpec          `json:"spec,omitempty"`
	Table             *workflow.AcceptanceEvidenceTable `json:"table,omitempty"`
	History           []AcceptanceVersionSummary        `json:"history,omitempty"`
}

// ConfirmAcceptanceSpecRequest 描述确认并持久化新版本只读验收规约的请求。
type ConfirmAcceptanceSpecRequest struct {
	SessionID   string                   `json:"session_id"`
	TributaryID string                   `json:"tributary_id"`
	Criteria    []workflow.CriterionSpec `json:"criteria"`
}

// InspectAcceptanceRequest 描述读取支流验收视图的请求（SpecVersion=0 表示当前最新规约）。
type InspectAcceptanceRequest struct {
	SessionID   string `json:"session_id"`
	TributaryID string `json:"tributary_id"`
	SpecVersion int    `json:"spec_version,omitempty"`
}

// ConfirmManualCriterionRequest 描述对当前候选与规约版本人工确认一条 manual 条件的请求。
type ConfirmManualCriterionRequest struct {
	SessionID    string `json:"session_id"`
	TributaryID  string `json:"tributary_id"`
	CriterionID  string `json:"criterion_id"`
	CandidateSHA string `json:"candidate_sha"`
	SpecVersion  int    `json:"spec_version"`
	Note         string `json:"note,omitempty"`
}

// ReadAcceptanceCriterionLogRequest 描述按需深钻单条条件日志/证据详情的请求。
type ReadAcceptanceCriterionLogRequest struct {
	SessionID    string `json:"session_id"`
	TributaryID  string `json:"tributary_id"`
	CriterionID  string `json:"criterion_id"`
	SpecVersion  int    `json:"spec_version,omitempty"`
	CandidateSHA string `json:"candidate_sha,omitempty"`
}

// AcceptanceCriterionLogView 是单条条件的 L2 有界日志与证据详情。
type AcceptanceCriterionLogView struct {
	TributaryID  string                   `json:"tributary_id"`
	CriterionID  string                   `json:"criterion_id"`
	Kind         workflow.CriterionKind   `json:"kind"`
	Status       workflow.CriterionStatus `json:"status"`
	CandidateSHA string                   `json:"candidate_sha"`
	SpecVersion  int                      `json:"spec_version"`
	SpecSHA256   string                   `json:"spec_sha256"`
	Summary      string                   `json:"summary,omitempty"`
	EvidenceRef  string                   `json:"evidence_ref,omitempty"`
	ReusedFrom   string                   `json:"reused_from,omitempty"`
	Argv         []string                 `json:"argv,omitempty"`
	ExitCode     *int                     `json:"exit_code"`
	Stdout       string                   `json:"stdout,omitempty"`
	Stderr       string                   `json:"stderr,omitempty"`
	Truncated    bool                     `json:"truncated"`
	CheckedAt    time.Time                `json:"checked_at,omitempty"`
}
