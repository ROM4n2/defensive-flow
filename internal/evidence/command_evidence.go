package evidence

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// CommandEvidenceSchemaVersion 是 command 条件日志记录当前支持的 schema 版本。
const CommandEvidenceSchemaVersion = 1

// CommandEvidenceRecord 是 command 条件在独立检出中执行后的不可变结果与日志摘要。
type CommandEvidenceRecord struct {
	SchemaVersion int                      `json:"schema_version"`
	CriterionID   string                   `json:"criterion_id"`
	CandidateSHA  string                   `json:"candidate_sha"`
	SpecVersion   int                      `json:"spec_version"`
	SpecSHA256    string                   `json:"spec_sha256"`
	Argv          []string                 `json:"argv"`
	ArgvHash      string                   `json:"argv_hash"`
	Status        workflow.CriterionStatus `json:"status"`
	ExitCode      *int                     `json:"exit_code"`
	Summary       string                   `json:"summary,omitempty"`
	StdoutSHA256  string                   `json:"stdout_sha256"`
	StderrSHA256  string                   `json:"stderr_sha256"`
	StdoutBytes   int64                    `json:"stdout_bytes"`
	StderrBytes   int64                    `json:"stderr_bytes"`
	CheckedAt     time.Time                `json:"checked_at"`
}

// ArgvHash 返回显式 argv 的规范 SHA-256 摘要。
func ArgvHash(argv []string) string {
	data, _ := json.Marshal(argv)
	return Sum(data)
}

// CommandEvidenceRef 返回 command 条件日志记录相对验收存储根的规范路径。
func CommandEvidenceRef(specSHA, candSHA, criterionID string) string {
	return fmt.Sprintf("%s/logs/%s.json", acceptanceRunDir(specSHA, candSHA), criterionID)
}

func validateCommandEvidenceRecord(rec CommandEvidenceRecord) error {
	if rec.SchemaVersion != CommandEvidenceSchemaVersion {
		return fmt.Errorf("invalid command evidence schema version: %d", rec.SchemaVersion)
	}
	if !workflow.ValidCriterionID(rec.CriterionID) || !validHexDigest(rec.CandidateSHA, 40) ||
		!validHexDigest(rec.SpecSHA256, 64) || rec.SpecVersion < 1 {
		return fmt.Errorf("invalid command evidence binding")
	}
	if len(rec.Argv) == 0 || strings.TrimSpace(rec.Argv[0]) == "" {
		return fmt.Errorf("command evidence requires non-empty argv")
	}
	if !validHexDigest(rec.ArgvHash, 64) || rec.ArgvHash != ArgvHash(rec.Argv) {
		return fmt.Errorf("command evidence argv_hash verification failed")
	}
	if !validHexDigest(rec.StdoutSHA256, 64) || !validHexDigest(rec.StderrSHA256, 64) ||
		rec.StdoutBytes < 0 || rec.StderrBytes < 0 {
		return fmt.Errorf("invalid command evidence log metadata")
	}
	switch rec.Status {
	case workflow.CriterionStatusPassed:
		if rec.ExitCode == nil || *rec.ExitCode != 0 {
			return fmt.Errorf("passed command evidence requires exit_code 0")
		}
	case workflow.CriterionStatusFailed, workflow.CriterionStatusUnverified, workflow.CriterionStatusBlocked:
	default:
		return fmt.Errorf("invalid command evidence status: %q", rec.Status)
	}
	return nil
}

// SaveCommandEvidence 计算 argv 与有界日志摘要并原子落盘 command 证据记录，返回 EvidenceRef。
func SaveCommandEvidence(root string, rec CommandEvidenceRecord, stdout, stderr []byte) (string, error) {
	if rec.SchemaVersion == 0 {
		rec.SchemaVersion = CommandEvidenceSchemaVersion
	}
	if rec.SchemaVersion != CommandEvidenceSchemaVersion {
		if rec.SchemaVersion > CommandEvidenceSchemaVersion {
			return "", fmt.Errorf("%w: %d", ErrUnsupportedSchemaVersion, rec.SchemaVersion)
		}
		return "", fmt.Errorf("invalid command evidence schema version: %d", rec.SchemaVersion)
	}
	if !workflow.ValidCriterionID(rec.CriterionID) || !validHexDigest(rec.CandidateSHA, 40) ||
		!validHexDigest(rec.SpecSHA256, 64) || rec.SpecVersion < 1 {
		return "", fmt.Errorf("invalid command evidence binding")
	}
	if len(rec.Argv) == 0 || strings.TrimSpace(rec.Argv[0]) == "" {
		return "", fmt.Errorf("command evidence requires non-empty argv")
	}
	switch rec.Status {
	case workflow.CriterionStatusPassed:
		if rec.ExitCode == nil || *rec.ExitCode != 0 {
			return "", fmt.Errorf("passed command evidence requires exit_code 0")
		}
	case workflow.CriterionStatusFailed, workflow.CriterionStatusUnverified, workflow.CriterionStatusBlocked:
	default:
		return "", fmt.Errorf("invalid command evidence status: %q", rec.Status)
	}
	computedHash := ArgvHash(rec.Argv)
	if rec.ArgvHash != "" && rec.ArgvHash != computedHash {
		return "", fmt.Errorf("command evidence argv_hash mismatch")
	}
	rec.ArgvHash = computedHash
	rec.Argv = append([]string(nil), rec.Argv...)
	rec.StdoutSHA256 = Sum(stdout)
	rec.StderrSHA256 = Sum(stderr)
	rec.StdoutBytes = int64(len(stdout))
	rec.StderrBytes = int64(len(stderr))
	if rec.CheckedAt.IsZero() {
		rec.CheckedAt = time.Now().UTC()
	}
	dir := filepath.Join(root, filepath.FromSlash(acceptanceRunDir(rec.SpecSHA256, rec.CandidateSHA)), "logs")
	if err := writeFileReplace(filepath.Join(dir, rec.CriterionID+".stdout.log"), stdout); err != nil {
		return "", err
	}
	if err := writeFileReplace(filepath.Join(dir, rec.CriterionID+".stderr.log"), stderr); err != nil {
		return "", err
	}
	if err := writeCanonicalJSONReplace(filepath.Join(dir, rec.CriterionID+".json"), rec); err != nil {
		return "", err
	}
	return CommandEvidenceRef(rec.SpecSHA256, rec.CandidateSHA, rec.CriterionID), nil
}

func resolveStoreRef(root, ref string) (string, error) {
	if !validStoreRef(ref) {
		return "", fmt.Errorf("invalid evidence ref: %q", ref)
	}
	base, err := canonical(root)
	if err != nil {
		return "", err
	}
	target, err := canonical(filepath.Join(root, filepath.FromSlash(ref)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("evidence ref escapes root: %q", ref)
	}
	return target, nil
}

func readRegularResolved(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not regular: %s", filepath.Base(path))
	}
	return os.ReadFile(path)
}

// LoadCommandEvidence 读取并校验 command 证据记录及其 stdout/stderr 日志摘要。
func LoadCommandEvidence(root, ref string) (CommandEvidenceRecord, []byte, []byte, error) {
	var zero CommandEvidenceRecord
	resolved, err := resolveStoreRef(root, ref)
	if err != nil {
		return zero, nil, nil, err
	}
	data, err := readRegularResolved(resolved)
	if err != nil {
		return zero, nil, nil, err
	}
	var rec CommandEvidenceRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return zero, nil, nil, err
	}
	if rec.SchemaVersion > CommandEvidenceSchemaVersion {
		return zero, nil, nil, fmt.Errorf("%w: %d", ErrUnsupportedSchemaVersion, rec.SchemaVersion)
	}
	if err := DecodeCanonical(data, &rec); err != nil {
		return zero, nil, nil, err
	}
	if err := validateCommandEvidenceRecord(rec); err != nil {
		return zero, nil, nil, err
	}
	if ref != CommandEvidenceRef(rec.SpecSHA256, rec.CandidateSHA, rec.CriterionID) {
		return zero, nil, nil, fmt.Errorf("command evidence ref mismatch: %q", ref)
	}
	dir := filepath.Dir(resolved)
	stdout, err := readRegularResolved(filepath.Join(dir, rec.CriterionID+".stdout.log"))
	if err != nil {
		return zero, nil, nil, err
	}
	stderr, err := readRegularResolved(filepath.Join(dir, rec.CriterionID+".stderr.log"))
	if err != nil {
		return zero, nil, nil, err
	}
	if Sum(stdout) != rec.StdoutSHA256 || int64(len(stdout)) != rec.StdoutBytes ||
		Sum(stderr) != rec.StderrSHA256 || int64(len(stderr)) != rec.StderrBytes {
		return zero, nil, nil, fmt.Errorf("command evidence log sha256 verification failed")
	}
	return rec, stdout, stderr, nil
}

// FindReusableCommandEvidence 在 (specSHA, candSHA) 既有表中查找完全匹配且日志校验通过的 command 证据。
func FindReusableCommandEvidence(root, specSHA, candSHA, criterionID, argvHash string) (workflow.CriterionEvidence, bool, error) {
	var zero workflow.CriterionEvidence
	if !validHexDigest(specSHA, 64) || !validHexDigest(candSHA, 40) ||
		!workflow.ValidCriterionID(criterionID) || !validHexDigest(argvHash, 64) {
		return zero, false, fmt.Errorf("invalid reuse lookup key")
	}
	table, err := LoadAcceptanceTable(root, specSHA, candSHA)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return zero, false, nil
		}
		return zero, false, err
	}
	var item workflow.CriterionEvidence
	found := false
	for _, candidate := range table.Items {
		if candidate.CriterionID == criterionID {
			item = candidate
			found = true
			break
		}
	}
	if !found || item.Kind != workflow.CriterionKindCommand ||
		item.Status != workflow.CriterionStatusPassed || item.EvidenceRef == "" {
		return zero, false, nil
	}
	if item.CandidateSHA != candSHA || item.SpecVersion != table.SpecVersion || item.SpecSHA256 != specSHA {
		return zero, false, fmt.Errorf("reusable evidence binding mismatch")
	}
	rec, _, _, err := LoadCommandEvidence(root, item.EvidenceRef)
	if err != nil {
		return zero, false, err
	}
	if rec.CriterionID != criterionID || rec.CandidateSHA != candSHA ||
		rec.SpecVersion != table.SpecVersion || rec.SpecSHA256 != specSHA {
		return zero, false, fmt.Errorf("command evidence binding mismatch")
	}
	if rec.Status != workflow.CriterionStatusPassed || rec.ExitCode == nil || *rec.ExitCode != 0 {
		return zero, false, fmt.Errorf("command evidence is not a passed run")
	}
	if rec.ArgvHash != argvHash {
		return zero, false, nil
	}
	reused := item
	if reused.ReusedFrom == "" {
		reused.ReusedFrom = item.EvidenceRef
	}
	return reused, true, nil
}
