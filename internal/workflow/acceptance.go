package workflow

import (
	"fmt"
	"strings"
	"time"
)

// AcceptanceSpecSchemaVersion 是版本化验收规约当前支持的 schema 版本。
const AcceptanceSpecSchemaVersion = 1

// CriterionKind 表示单条验收条件的证据类型。
type CriterionKind string

const (
	CriterionKindCommand     CriterionKind = "command"
	CriterionKindArtifact    CriterionKind = "artifact"
	CriterionKindManual      CriterionKind = "manual"
	CriterionKindFormalProof CriterionKind = "formal_proof"
)

// CriterionStatus 表示单条验收条件的裁定状态。
type CriterionStatus string

const (
	CriterionStatusPassed        CriterionStatus = "passed"
	CriterionStatusFailed        CriterionStatus = "failed"
	CriterionStatusUnverified    CriterionStatus = "unverified"
	CriterionStatusPendingManual CriterionStatus = "pending_manual"
	CriterionStatusBlocked       CriterionStatus = "blocked"
)

// AcceptanceSpec 是只读不可变的版本化验收规约。
type AcceptanceSpec struct {
	SchemaVersion int             `json:"schema_version"`
	SpecVersion   int             `json:"spec_version"`
	SpecSHA256    string          `json:"spec_sha256,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	Criteria      []CriterionSpec `json:"criteria"`
}

// CriterionSpec 描述单条稳定验收条件及其通过标准。
type CriterionSpec struct {
	ID             string        `json:"id"`
	Title          string        `json:"title"`
	Description    string        `json:"description,omitempty"`
	Required       bool          `json:"required"`
	Kind           CriterionKind `json:"kind"`
	Command        []string      `json:"command,omitempty"`
	ArtifactPath   string        `json:"artifact_path,omitempty"`
	ArtifactGlob   string        `json:"artifact_glob,omitempty"`
	MinBytes       int64         `json:"min_bytes,omitempty"`
	ExpectedSHA256 string        `json:"expected_sha256,omitempty"`
}

// CriterionEvidence 是绑定到候选 SHA 与规约版本的逐条验收证据。
type CriterionEvidence struct {
	CriterionID  string          `json:"criterion_id"`
	Kind         CriterionKind   `json:"kind"`
	Status       CriterionStatus `json:"status"`
	CandidateSHA string          `json:"candidate_sha"`
	SpecVersion  int             `json:"spec_version"`
	SpecSHA256   string          `json:"spec_sha256"`
	EvidenceRef  string          `json:"evidence_ref,omitempty"`
	ReusedFrom   string          `json:"reused_from,omitempty"`
	Summary      string          `json:"summary,omitempty"`
	CheckedAt    time.Time       `json:"checked_at"`
}

// AcceptanceCounts 是当前规约各状态条件的绝对计数。
type AcceptanceCounts struct {
	Passed        int `json:"passed"`
	Failed        int `json:"failed"`
	Unverified    int `json:"unverified"`
	PendingManual int `json:"pending_manual"`
	Blocked       int `json:"blocked"`
}

// AcceptanceEvidenceTable 是绑定 (CandidateSHA, SpecVersion, SpecSHA256) 的完整证据表。
type AcceptanceEvidenceTable struct {
	SchemaVersion     int                 `json:"schema_version"`
	TributaryID       string              `json:"tributary_id"`
	CandidateSHA      string              `json:"candidate_sha"`
	SpecVersion       int                 `json:"spec_version"`
	SpecSHA256        string              `json:"spec_sha256"`
	Items             []CriterionEvidence `json:"items"`
	AllRequiredPassed bool                `json:"all_required_passed"`
	Counts            AcceptanceCounts    `json:"counts"`
}

// AcceptanceSummary 是由规约与证据实时派生的汇总状态。
type AcceptanceSummary struct {
	AllRequiredPassed bool             `json:"all_required_passed"`
	Counts            AcceptanceCounts `json:"counts"`
}

// ValidCriterionID 校验稳定条件标识（小写字母/数字开头，仅含小写字母、数字、-、_，长度 <= 64）。
func ValidCriterionID(s string) bool {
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

func validateArtifactPattern(pattern string) error {
	if err := ValidateScopePath(pattern); err != nil {
		return err
	}
	for _, seg := range strings.Split(pattern, "/") {
		if strings.EqualFold(seg, ".git") {
			return fmt.Errorf("artifact pattern must not reference .git: %q", pattern)
		}
	}
	return nil
}

func validateCriterionSpec(c CriterionSpec) error {
	if !ValidCriterionID(c.ID) {
		return fmt.Errorf("invalid criterion id: %q", c.ID)
	}
	if strings.TrimSpace(c.Title) == "" {
		return fmt.Errorf("criterion %q requires a non-empty title", c.ID)
	}
	if c.MinBytes < 0 {
		return fmt.Errorf("criterion %q min_bytes must be >= 0", c.ID)
	}
	if c.ExpectedSHA256 != "" && !validHex(c.ExpectedSHA256, 64) {
		return fmt.Errorf("criterion %q has invalid expected_sha256", c.ID)
	}
	hasArtifactFields := c.ArtifactPath != "" || c.ArtifactGlob != "" || c.MinBytes != 0 || c.ExpectedSHA256 != ""
	switch c.Kind {
	case CriterionKindCommand:
		if hasArtifactFields {
			return fmt.Errorf("criterion %q: artifact fields are only allowed for artifact kind", c.ID)
		}
		if len(c.Command) == 0 || strings.TrimSpace(c.Command[0]) == "" {
			return fmt.Errorf("criterion %q: command kind requires non-empty argv", c.ID)
		}
	case CriterionKindArtifact:
		if len(c.Command) > 0 {
			return fmt.Errorf("criterion %q: command is only allowed for command kind", c.ID)
		}
		if (c.ArtifactPath == "") == (c.ArtifactGlob == "") {
			return fmt.Errorf("criterion %q: artifact kind requires exactly one of artifact_path or artifact_glob", c.ID)
		}
		if c.ArtifactPath != "" {
			if err := validateArtifactPattern(c.ArtifactPath); err != nil {
				return fmt.Errorf("criterion %q artifact_path: %w", c.ID, err)
			}
			if strings.ContainsAny(c.ArtifactPath, "*?[{") {
				return fmt.Errorf("criterion %q artifact_path must be an exact path without glob metacharacters", c.ID)
			}
		}
		if c.ArtifactGlob != "" {
			if err := validateArtifactPattern(c.ArtifactGlob); err != nil {
				return fmt.Errorf("criterion %q artifact_glob: %w", c.ID, err)
			}
		}
	case CriterionKindManual, CriterionKindFormalProof:
		if len(c.Command) > 0 || hasArtifactFields {
			return fmt.Errorf("criterion %q: %s kind does not accept command or artifact fields", c.ID, c.Kind)
		}
	default:
		return fmt.Errorf("criterion %q: unsupported kind: %q", c.ID, c.Kind)
	}
	return nil
}

// ValidateAcceptanceSpec 校验验收规约的 schema 版本、条件标识唯一性、类型字段与必填约束。
func ValidateAcceptanceSpec(spec AcceptanceSpec) error {
	if spec.SchemaVersion != AcceptanceSpecSchemaVersion {
		return fmt.Errorf("unsupported acceptance spec schema version: %d", spec.SchemaVersion)
	}
	if spec.SpecVersion < 1 {
		return fmt.Errorf("acceptance spec version must be >= 1")
	}
	if spec.SpecSHA256 != "" && !validHex(spec.SpecSHA256, 64) {
		return fmt.Errorf("invalid acceptance spec sha256: %q", spec.SpecSHA256)
	}
	if len(spec.Criteria) == 0 {
		return fmt.Errorf("acceptance spec requires at least one criterion")
	}
	seen := make(map[string]bool, len(spec.Criteria))
	requiredCount := 0
	for i, c := range spec.Criteria {
		if err := validateCriterionSpec(c); err != nil {
			return fmt.Errorf("criterion[%d]: %w", i, err)
		}
		if seen[c.ID] {
			return fmt.Errorf("duplicate criterion id: %q", c.ID)
		}
		seen[c.ID] = true
		if c.Required {
			requiredCount++
		}
	}
	if requiredCount == 0 {
		return fmt.Errorf("acceptance spec requires at least one required criterion")
	}
	return nil
}

func normalizeCriterionStatus(spec AcceptanceSpec, criterion CriterionSpec, item CriterionEvidence, found bool) CriterionStatus {
	if criterion.Kind == CriterionKindFormalProof {
		return CriterionStatusUnverified
	}
	bound := found && item.Kind == criterion.Kind && item.SpecVersion == spec.SpecVersion &&
		(spec.SpecSHA256 == "" || item.SpecSHA256 == spec.SpecSHA256)
	if criterion.Kind == CriterionKindManual {
		if !bound {
			return CriterionStatusPendingManual
		}
		switch item.Status {
		case CriterionStatusPassed, CriterionStatusFailed, CriterionStatusBlocked:
			return item.Status
		default:
			return CriterionStatusPendingManual
		}
	}
	if !bound {
		return CriterionStatusUnverified
	}
	switch item.Status {
	case CriterionStatusPassed, CriterionStatusFailed, CriterionStatusUnverified, CriterionStatusBlocked:
		return item.Status
	default:
		return CriterionStatusUnverified
	}
}

// AggregateAcceptanceStatus 按规约逐条匹配当前版本证据并实时派生计数与必过闸门。
func AggregateAcceptanceStatus(spec AcceptanceSpec, items []CriterionEvidence) AcceptanceSummary {
	byID := make(map[string]CriterionEvidence, len(items))
	for _, item := range items {
		if _, exists := byID[item.CriterionID]; !exists {
			byID[item.CriterionID] = item
		}
	}
	var summary AcceptanceSummary
	allRequiredPassed := true
	for _, criterion := range spec.Criteria {
		item, found := byID[criterion.ID]
		status := normalizeCriterionStatus(spec, criterion, item, found)
		switch status {
		case CriterionStatusPassed:
			summary.Counts.Passed++
		case CriterionStatusFailed:
			summary.Counts.Failed++
		case CriterionStatusUnverified:
			summary.Counts.Unverified++
		case CriterionStatusPendingManual:
			summary.Counts.PendingManual++
		case CriterionStatusBlocked:
			summary.Counts.Blocked++
		}
		if criterion.Required && status != CriterionStatusPassed {
			allRequiredPassed = false
		}
	}
	summary.AllRequiredPassed = allRequiredPassed
	return summary
}
