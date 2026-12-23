package evidence

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// CriterionEvidenceSchemaVersion 是 artifact / manual 条件证据记录当前支持的 schema 版本。
const CriterionEvidenceSchemaVersion = 1

// CriterionEvidenceRecord 是 artifact 检查或人工确认结果的不可变证据记录。
// 与 command 日志不同，这两类条件没有 stdout/stderr，但仍须通过可读引用绑定到同一证据元组。
type CriterionEvidenceRecord struct {
	SchemaVersion int                      `json:"schema_version"`
	Kind          workflow.CriterionKind   `json:"kind"`
	CriterionID   string                   `json:"criterion_id"`
	CandidateSHA  string                   `json:"candidate_sha"`
	SpecVersion   int                      `json:"spec_version"`
	SpecSHA256    string                   `json:"spec_sha256"`
	Status        workflow.CriterionStatus `json:"status"`
	Summary       string                   `json:"summary,omitempty"`
	CheckedAt     time.Time                `json:"checked_at"`
}

// ArtifactEvidenceRef 返回 artifact 条件证据记录相对验收存储根的规范路径。
func ArtifactEvidenceRef(specSHA, candSHA, criterionID string) string {
	return fmt.Sprintf("%s/logs/%s.artifact.json", acceptanceRunDir(specSHA, candSHA), criterionID)
}

// ManualEvidenceRef 返回 manual 条件证据记录相对验收存储根的规范路径。
func ManualEvidenceRef(specSHA, candSHA, criterionID string) string {
	return fmt.Sprintf("%s/logs/%s.manual.json", acceptanceRunDir(specSHA, candSHA), criterionID)
}

func criterionEvidenceRef(kind workflow.CriterionKind, specSHA, candSHA, criterionID string) (string, error) {
	switch kind {
	case workflow.CriterionKindArtifact:
		return ArtifactEvidenceRef(specSHA, candSHA, criterionID), nil
	case workflow.CriterionKindManual:
		return ManualEvidenceRef(specSHA, candSHA, criterionID), nil
	default:
		return "", fmt.Errorf("unsupported criterion evidence kind: %q", kind)
	}
}

func validateCriterionEvidenceRecord(rec CriterionEvidenceRecord) error {
	if rec.SchemaVersion != CriterionEvidenceSchemaVersion {
		return fmt.Errorf("invalid criterion evidence schema version: %d", rec.SchemaVersion)
	}
	if rec.Kind != workflow.CriterionKindArtifact && rec.Kind != workflow.CriterionKindManual {
		return fmt.Errorf("invalid criterion evidence kind: %q", rec.Kind)
	}
	if !workflow.ValidCriterionID(rec.CriterionID) || !validHexDigest(rec.CandidateSHA, 40) ||
		!validHexDigest(rec.SpecSHA256, 64) || rec.SpecVersion < 1 {
		return fmt.Errorf("invalid criterion evidence binding")
	}
	switch rec.Status {
	case workflow.CriterionStatusPassed, workflow.CriterionStatusFailed,
		workflow.CriterionStatusUnverified, workflow.CriterionStatusBlocked:
	default:
		return fmt.Errorf("invalid criterion evidence status: %q", rec.Status)
	}
	return nil
}

// SaveCriterionEvidence 原子落盘 artifact / manual 证据记录并返回 EvidenceRef。
func SaveCriterionEvidence(root string, rec CriterionEvidenceRecord) (string, error) {
	if rec.SchemaVersion == 0 {
		rec.SchemaVersion = CriterionEvidenceSchemaVersion
	}
	if rec.SchemaVersion > CriterionEvidenceSchemaVersion {
		return "", fmt.Errorf("%w: %d", ErrUnsupportedSchemaVersion, rec.SchemaVersion)
	}
	if err := validateCriterionEvidenceRecord(rec); err != nil {
		return "", err
	}
	if rec.CheckedAt.IsZero() {
		rec.CheckedAt = time.Now().UTC()
	}
	ref, err := criterionEvidenceRef(rec.Kind, rec.SpecSHA256, rec.CandidateSHA, rec.CriterionID)
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, filepath.FromSlash(ref))
	if err := writeCanonicalJSONReplace(path, rec); err != nil {
		return "", err
	}
	return ref, nil
}

// LoadCriterionEvidence 读取并校验 artifact / manual 证据记录及其绑定。
func LoadCriterionEvidence(root, ref string, kind workflow.CriterionKind) (CriterionEvidenceRecord, error) {
	var zero CriterionEvidenceRecord
	resolved, err := resolveStoreRef(root, ref)
	if err != nil {
		return zero, err
	}
	data, err := readRegularResolved(resolved)
	if err != nil {
		return zero, err
	}
	var rec CriterionEvidenceRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return zero, err
	}
	if rec.SchemaVersion > CriterionEvidenceSchemaVersion {
		return zero, fmt.Errorf("%w: %d", ErrUnsupportedSchemaVersion, rec.SchemaVersion)
	}
	if err := DecodeCanonical(data, &rec); err != nil {
		return zero, err
	}
	if err := validateCriterionEvidenceRecord(rec); err != nil {
		return zero, err
	}
	if kind != "" && rec.Kind != kind {
		return zero, fmt.Errorf("criterion evidence kind mismatch: want %q got %q", kind, rec.Kind)
	}
	wantRef, err := criterionEvidenceRef(rec.Kind, rec.SpecSHA256, rec.CandidateSHA, rec.CriterionID)
	if err != nil {
		return zero, err
	}
	if ref != wantRef {
		return zero, fmt.Errorf("criterion evidence ref mismatch: %q", ref)
	}
	return rec, nil
}
