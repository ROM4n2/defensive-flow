package evidence

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ErrUnsupportedSchemaVersion 表示磁盘记录声明的 schema_version 超出当前支持范围（永久错误）。
var ErrUnsupportedSchemaVersion = errors.New("unsupported acceptance schema version")

func validHexDigest(s string, n int) bool {
	if len(s) != n {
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

func validStoreRef(ref string) bool {
	if ref == "" || strings.ContainsRune(ref, 0) || strings.Contains(ref, `\`) || strings.HasPrefix(ref, "/") {
		return false
	}
	if len(ref) >= 2 && ref[1] == ':' {
		return false
	}
	for _, seg := range strings.Split(ref, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func acceptanceRunDir(specSHA, candSHA string) string {
	return fmt.Sprintf("runs/%s-%s", specSHA[:8], candSHA[:8])
}

func acceptanceSpecDigest(spec workflow.AcceptanceSpec) (string, error) {
	unsigned := spec
	unsigned.SpecSHA256 = ""
	data, err := json.Marshal(unsigned)
	if err != nil {
		return "", err
	}
	return Sum(data), nil
}

// SaveAcceptanceSpec 校验并排他落盘不可变规约版本到 specs/v<N>.json，返回规约 SHA-256。
func SaveAcceptanceSpec(root string, spec workflow.AcceptanceSpec) (string, error) {
	if spec.SchemaVersion != workflow.AcceptanceSpecSchemaVersion {
		return "", fmt.Errorf("%w: %d", ErrUnsupportedSchemaVersion, spec.SchemaVersion)
	}
	if spec.CreatedAt.IsZero() {
		spec.CreatedAt = time.Now().UTC()
	}
	if err := workflow.ValidateAcceptanceSpec(spec); err != nil {
		return "", err
	}
	digest, err := acceptanceSpecDigest(spec)
	if err != nil {
		return "", err
	}
	if spec.SpecSHA256 != "" && spec.SpecSHA256 != digest {
		return "", fmt.Errorf("acceptance spec sha256 mismatch: got %q want %q", spec.SpecSHA256, digest)
	}
	spec.SpecSHA256 = digest
	dir := filepath.Join(root, "specs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("v%d.json", spec.SpecVersion))
	if err := WriteCanonicalJSON(path, spec); err != nil {
		return "", err
	}
	return digest, nil
}

func decodeAcceptanceSpec(data []byte, wantVersion int) (workflow.AcceptanceSpec, error) {
	var spec workflow.AcceptanceSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return spec, err
	}
	if spec.SchemaVersion != workflow.AcceptanceSpecSchemaVersion {
		if spec.SchemaVersion > workflow.AcceptanceSpecSchemaVersion {
			return spec, fmt.Errorf("%w: %d", ErrUnsupportedSchemaVersion, spec.SchemaVersion)
		}
		return spec, fmt.Errorf("invalid acceptance spec schema version: %d", spec.SchemaVersion)
	}
	if err := DecodeCanonical(data, &spec); err != nil {
		return spec, err
	}
	if err := workflow.ValidateAcceptanceSpec(spec); err != nil {
		return spec, err
	}
	if wantVersion > 0 && spec.SpecVersion != wantVersion {
		return spec, fmt.Errorf("acceptance spec version mismatch: file v%d contains v%d", wantVersion, spec.SpecVersion)
	}
	digest, err := acceptanceSpecDigest(spec)
	if err != nil {
		return spec, err
	}
	if spec.SpecSHA256 == "" || spec.SpecSHA256 != digest {
		return spec, fmt.Errorf("acceptance spec sha256 verification failed: got %q", spec.SpecSHA256)
	}
	return spec, nil
}

// LoadAcceptanceSpec 读取并校验指定版本的不可变规约，拒绝篡改与未知未来 schema。
func LoadAcceptanceSpec(root string, version int) (workflow.AcceptanceSpec, error) {
	var zero workflow.AcceptanceSpec
	if version < 1 {
		return zero, fmt.Errorf("invalid acceptance spec version: %d", version)
	}
	data, err := ReadRegular(root, fmt.Sprintf("specs/v%d.json", version))
	if err != nil {
		return zero, err
	}
	return decodeAcceptanceSpec(data, version)
}

// ListAcceptanceSpecs 按版本号升序返回全部可读规约。
func ListAcceptanceSpecs(root string) ([]workflow.AcceptanceSpec, error) {
	dir := filepath.Join(root, "specs")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	type specFile struct {
		version int
		name    string
	}
	var files []specFile
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "v") || !strings.HasSuffix(name, ".json") {
			continue
		}
		numStr := strings.TrimSuffix(strings.TrimPrefix(name, "v"), ".json")
		version, err := strconv.Atoi(numStr)
		if err != nil || version < 1 || strconv.Itoa(version) != numStr {
			continue
		}
		files = append(files, specFile{version: version, name: name})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].version < files[j].version })
	specs := make([]workflow.AcceptanceSpec, 0, len(files))
	for _, f := range files {
		data, err := ReadRegular(root, "specs/"+f.name)
		if err != nil {
			return nil, err
		}
		spec, err := decodeAcceptanceSpec(data, f.version)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func validCriterionKind(kind workflow.CriterionKind) bool {
	switch kind {
	case workflow.CriterionKindCommand, workflow.CriterionKindArtifact, workflow.CriterionKindManual, workflow.CriterionKindFormalProof:
		return true
	}
	return false
}

func validCriterionStatus(status workflow.CriterionStatus) bool {
	switch status {
	case workflow.CriterionStatusPassed, workflow.CriterionStatusFailed, workflow.CriterionStatusUnverified,
		workflow.CriterionStatusPendingManual, workflow.CriterionStatusBlocked:
		return true
	}
	return false
}

func validateTableRecord(table workflow.AcceptanceEvidenceTable) error {
	if table.SchemaVersion != workflow.AcceptanceSpecSchemaVersion {
		if table.SchemaVersion > workflow.AcceptanceSpecSchemaVersion {
			return fmt.Errorf("%w: %d", ErrUnsupportedSchemaVersion, table.SchemaVersion)
		}
		return fmt.Errorf("invalid acceptance table schema version: %d", table.SchemaVersion)
	}
	if !validHexDigest(table.SpecSHA256, 64) || !validHexDigest(table.CandidateSHA, 40) || table.SpecVersion < 1 {
		return fmt.Errorf("invalid acceptance table binding")
	}
	seen := make(map[string]bool, len(table.Items))
	for _, item := range table.Items {
		if !workflow.ValidCriterionID(item.CriterionID) || seen[item.CriterionID] {
			return fmt.Errorf("invalid or duplicate criterion id in table: %q", item.CriterionID)
		}
		seen[item.CriterionID] = true
		if item.CandidateSHA != table.CandidateSHA || item.SpecVersion != table.SpecVersion || item.SpecSHA256 != table.SpecSHA256 {
			return fmt.Errorf("criterion %q binding does not match table", item.CriterionID)
		}
		if !validCriterionKind(item.Kind) || !validCriterionStatus(item.Status) {
			return fmt.Errorf("criterion %q has invalid kind or status", item.CriterionID)
		}
		if item.EvidenceRef != "" && !validStoreRef(item.EvidenceRef) {
			return fmt.Errorf("criterion %q has invalid evidence ref", item.CriterionID)
		}
		if item.ReusedFrom != "" && !validStoreRef(item.ReusedFrom) {
			return fmt.Errorf("criterion %q has invalid reused_from ref", item.CriterionID)
		}
	}
	return nil
}

func verifyTableAgainstSpec(root string, table workflow.AcceptanceEvidenceTable) error {
	spec, err := LoadAcceptanceSpec(root, table.SpecVersion)
	if err != nil {
		return err
	}
	if spec.SpecSHA256 != table.SpecSHA256 {
		return fmt.Errorf("acceptance table spec sha256 mismatch")
	}
	summary := workflow.AggregateAcceptanceStatus(spec, table.Items)
	if summary.Counts != table.Counts || summary.AllRequiredPassed != table.AllRequiredPassed {
		return fmt.Errorf("acceptance table summary does not match items")
	}
	return verifyPassedCriterionEvidence(root, spec, table)
}

func verifyPassedCriterionEvidence(root string, spec workflow.AcceptanceSpec, table workflow.AcceptanceEvidenceTable) error {
	criteria := make(map[string]workflow.CriterionSpec, len(spec.Criteria))
	for _, criterion := range spec.Criteria {
		criteria[criterion.ID] = criterion
	}
	for _, item := range table.Items {
		criterion, ok := criteria[item.CriterionID]
		if !ok {
			return fmt.Errorf("criterion %q is not defined by acceptance spec", item.CriterionID)
		}
		if item.Kind != criterion.Kind {
			return fmt.Errorf("criterion %q kind mismatch: want %q got %q", item.CriterionID, criterion.Kind, item.Kind)
		}
		if item.Status != workflow.CriterionStatusPassed {
			continue
		}
		switch criterion.Kind {
		case workflow.CriterionKindCommand:
			if err := verifyPassedCommandEvidence(root, spec, table, criterion, item); err != nil {
				return err
			}
		case workflow.CriterionKindArtifact:
			if err := verifyPassedCriterionRecord(root, table, criterion, item, workflow.CriterionKindArtifact); err != nil {
				return err
			}
		case workflow.CriterionKindManual:
			if err := verifyPassedCriterionRecord(root, table, criterion, item, workflow.CriterionKindManual); err != nil {
				return err
			}
			if item.CheckedAt.IsZero() {
				return fmt.Errorf("criterion %q passed manual evidence missing checked_at", item.CriterionID)
			}
		case workflow.CriterionKindFormalProof:
			return fmt.Errorf("criterion %q formal_proof cannot be passed", item.CriterionID)
		default:
			return fmt.Errorf("criterion %q has unsupported kind %q", item.CriterionID, criterion.Kind)
		}
	}
	return nil
}

func verifyPassedCommandEvidence(root string, spec workflow.AcceptanceSpec, table workflow.AcceptanceEvidenceTable, criterion workflow.CriterionSpec, item workflow.CriterionEvidence) error {
	expectedRef := CommandEvidenceRef(spec.SpecSHA256, table.CandidateSHA, criterion.ID)
	if item.EvidenceRef != expectedRef {
		return fmt.Errorf("criterion %q command evidence ref mismatch: got %q", item.CriterionID, item.EvidenceRef)
	}
	rec, _, _, err := LoadCommandEvidence(root, item.EvidenceRef)
	if err != nil {
		return fmt.Errorf("criterion %q command evidence unreadable: %w", item.CriterionID, err)
	}
	if rec.CriterionID != criterion.ID || rec.CandidateSHA != table.CandidateSHA ||
		rec.SpecVersion != table.SpecVersion || rec.SpecSHA256 != table.SpecSHA256 {
		return fmt.Errorf("criterion %q command evidence binding mismatch", item.CriterionID)
	}
	if rec.Status != workflow.CriterionStatusPassed || rec.ExitCode == nil || *rec.ExitCode != 0 {
		return fmt.Errorf("criterion %q command evidence is not a passed run", item.CriterionID)
	}
	if rec.ArgvHash != ArgvHash(criterion.Command) || !slices.Equal(rec.Argv, criterion.Command) {
		return fmt.Errorf("criterion %q command evidence argv mismatch", item.CriterionID)
	}
	return nil
}

func verifyPassedCriterionRecord(root string, table workflow.AcceptanceEvidenceTable, criterion workflow.CriterionSpec, item workflow.CriterionEvidence, kind workflow.CriterionKind) error {
	expectedRef, err := criterionEvidenceRef(kind, table.SpecSHA256, table.CandidateSHA, criterion.ID)
	if err != nil {
		return err
	}
	if item.EvidenceRef != expectedRef {
		return fmt.Errorf("criterion %q %s evidence ref mismatch: got %q", item.CriterionID, kind, item.EvidenceRef)
	}
	rec, err := LoadCriterionEvidence(root, item.EvidenceRef, kind)
	if err != nil {
		return fmt.Errorf("criterion %q %s evidence unreadable: %w", item.CriterionID, kind, err)
	}
	if rec.CriterionID != criterion.ID || rec.CandidateSHA != table.CandidateSHA ||
		rec.SpecVersion != table.SpecVersion || rec.SpecSHA256 != table.SpecSHA256 {
		return fmt.Errorf("criterion %q %s evidence binding mismatch", item.CriterionID, kind)
	}
	if rec.Status != workflow.CriterionStatusPassed || rec.CheckedAt.IsZero() {
		return fmt.Errorf("criterion %q %s evidence is not a passed confirmation", item.CriterionID, kind)
	}
	return nil
}

// SaveAcceptanceTable 校验绑定与聚合一致性后原子替换 (specSHA, candSHA) 证据表。
func SaveAcceptanceTable(root string, table workflow.AcceptanceEvidenceTable) error {
	if err := validateTableRecord(table); err != nil {
		return err
	}
	if err := verifyTableAgainstSpec(root, table); err != nil {
		return err
	}
	path := filepath.Join(root, filepath.FromSlash(acceptanceRunDir(table.SpecSHA256, table.CandidateSHA)), "table.json")
	return writeCanonicalJSONReplace(path, table)
}

// LoadAcceptanceTable 读取并校验 (specSHA, candSHA) 证据表及其规约绑定。
func LoadAcceptanceTable(root, specSHA, candSHA string) (workflow.AcceptanceEvidenceTable, error) {
	var zero workflow.AcceptanceEvidenceTable
	if !validHexDigest(specSHA, 64) || !validHexDigest(candSHA, 40) {
		return zero, fmt.Errorf("invalid acceptance table lookup key")
	}
	data, err := ReadRegular(root, acceptanceRunDir(specSHA, candSHA)+"/table.json")
	if err != nil {
		return zero, err
	}
	var table workflow.AcceptanceEvidenceTable
	if err := json.Unmarshal(data, &table); err != nil {
		return table, err
	}
	if table.SchemaVersion > workflow.AcceptanceSpecSchemaVersion {
		return table, fmt.Errorf("%w: %d", ErrUnsupportedSchemaVersion, table.SchemaVersion)
	}
	if err := DecodeCanonical(data, &table); err != nil {
		return table, err
	}
	if err := validateTableRecord(table); err != nil {
		return table, err
	}
	if table.SpecSHA256 != specSHA || table.CandidateSHA != candSHA {
		return table, fmt.Errorf("acceptance table lookup binding mismatch")
	}
	if err := verifyTableAgainstSpec(root, table); err != nil {
		return table, err
	}
	return table, nil
}

func writeFileReplace(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpPath, path)
		if renameErr == nil {
			cleanup = false
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return renameErr
}

func writeCanonicalJSONReplace(path string, v any) error {
	payload, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFileReplace(path, payload)
}
