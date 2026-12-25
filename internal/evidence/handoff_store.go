package evidence

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// HandoffsDirName 是单条支流交接信封与接纳账本的标准子目录名。
	HandoffsDirName = "handoffs"
	// HandoffLedgerFileName 是单条支流幂等接纳账本文件名。
	HandoffLedgerFileName = "accepted.json"
	// HandoffSupportedMin 是当前支持读取的最小交接 schema 版本。
	HandoffSupportedMin = 1
	// HandoffSupportedMax 是当前支持读取的最大交接 schema 版本。
	HandoffSupportedMax = 1
)

func sortedStringClone(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}

// ComputeHandoffContentSHA256 对规范化交接载荷计算稳定 SHA-256（不含 content_sha256 本身，不修改入参）。
func ComputeHandoffContentSHA256(env workflow.HandoffEnvelope) (string, error) {
	canon := env
	canon.ContentSHA256 = ""
	if !env.CreatedAt.IsZero() {
		canon.CreatedAt = env.CreatedAt.UTC()
	}
	canon.Target.AllowedScope = sortedStringClone(env.Target.AllowedScope)
	canon.DecisionRefs = sortedStringClone(env.DecisionRefs)
	canon.EvidenceRefs = sortedStringClone(env.EvidenceRefs)
	canon.UnfinishedItems = sortedStringClone(env.UnfinishedItems)
	raw, err := json.Marshal(canon)
	if err != nil {
		return "", fmt.Errorf("marshal handoff content: %w", err)
	}
	return Sum(raw), nil
}

func checkHandoffSchemaHeader(data []byte, path string) error {
	var header struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrCorruptRecord, path, err)
	}
	if header.SchemaVersion == nil {
		return fmt.Errorf("%w: %s: missing schema_version", ErrCorruptRecord, path)
	}
	ver := *header.SchemaVersion
	if ver < HandoffSupportedMin || ver > HandoffSupportedMax {
		return &SchemaVersionError{
			DiskVersion:  ver,
			SupportedMin: HandoffSupportedMin,
			SupportedMax: HandoffSupportedMax,
			Path:         path,
		}
	}
	return nil
}

func decodeSingleJSON(data []byte, path string, dst any) error {
	if err := checkHandoffSchemaHeader(data, path); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrCorruptRecord, path, err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("%w: %s: trailing content after JSON object", ErrCorruptRecord, path)
	}
	return nil
}

func rejectSymlinkTarget(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("not regular: %s", path)
	}
	return nil
}

func handoffEnvelopePath(tribDir, handoffID string) (string, error) {
	if !workflow.ValidHandoffID(handoffID) {
		return "", fmt.Errorf("invalid handoff_id: %q", handoffID)
	}
	return filepath.Join(tribDir, HandoffsDirName, handoffID+".json"), nil
}

func prepareHandoffForSave(path string, env workflow.HandoffEnvelope) (workflow.HandoffEnvelope, error) {
	if env.SchemaVersion < HandoffSupportedMin || env.SchemaVersion > HandoffSupportedMax {
		return workflow.HandoffEnvelope{}, &SchemaVersionError{
			DiskVersion:  env.SchemaVersion,
			SupportedMin: HandoffSupportedMin,
			SupportedMax: HandoffSupportedMax,
			Path:         path,
		}
	}
	if err := workflow.ValidateHandoffEnvelope(env); err != nil {
		return workflow.HandoffEnvelope{}, err
	}
	sum, err := ComputeHandoffContentSHA256(env)
	if err != nil {
		return workflow.HandoffEnvelope{}, err
	}
	if env.ContentSHA256 != "" && env.ContentSHA256 != sum {
		return workflow.HandoffEnvelope{}, fmt.Errorf("handoff content_sha256 mismatch: got %q want %q", env.ContentSHA256, sum)
	}
	env.ContentSHA256 = sum
	return env, nil
}

// SaveHandoffEnvelopeFile 校验版本与摘要后原子写入指定离线 JSON 文件（拒绝覆盖符号链接或目录）。
func SaveHandoffEnvelopeFile(path string, env workflow.HandoffEnvelope) error {
	if err := rejectSymlinkTarget(path); err != nil {
		return err
	}
	prepared, err := prepareHandoffForSave(path, env)
	if err != nil {
		return err
	}
	return writeCanonicalJSONReplace(path, prepared)
}

// LoadHandoffEnvelopeFile 只读加载并校验指定离线交接信封文件（拒绝符号链接与非普通文件）。
// 未知版本返回 *SchemaVersionError，损坏 JSON 或契约违例返回 ErrCorruptRecord，且绝不修改原文件。
func LoadHandoffEnvelopeFile(path string) (workflow.HandoffEnvelope, error) {
	dir := filepath.Dir(path)
	name := filepath.Base(path)
	data, err := ReadRegular(dir, name)
	if err != nil {
		return workflow.HandoffEnvelope{}, err
	}
	var env workflow.HandoffEnvelope
	if err := decodeSingleJSON(data, path, &env); err != nil {
		return workflow.HandoffEnvelope{}, err
	}
	if err := workflow.ValidateHandoffEnvelope(env); err != nil {
		return workflow.HandoffEnvelope{}, fmt.Errorf("%w: %s: %v", ErrCorruptRecord, path, err)
	}
	return env, nil
}

// SaveHandoffEnvelope 原子写入 tribDir/handoffs/<handoff_id>.json，返回写入路径。
func SaveHandoffEnvelope(tribDir string, env workflow.HandoffEnvelope) (string, error) {
	path, err := handoffEnvelopePath(tribDir, env.HandoffID)
	if err != nil {
		return "", err
	}
	if err := SaveHandoffEnvelopeFile(path, env); err != nil {
		return "", err
	}
	return path, nil
}

// LoadHandoffEnvelope 只读加载 tribDir/handoffs/<handoff_id>.json。
func LoadHandoffEnvelope(tribDir, handoffID string) (workflow.HandoffEnvelope, error) {
	path, err := handoffEnvelopePath(tribDir, handoffID)
	if err != nil {
		return workflow.HandoffEnvelope{}, err
	}
	return LoadHandoffEnvelopeFile(path)
}

// ListHandoffEnvelopes 按时间升序（同时间按 handoff_id）列出 tribDir/handoffs/ 下的全部信封。
func ListHandoffEnvelopes(tribDir string) ([]workflow.HandoffEnvelope, error) {
	dir := filepath.Join(tribDir, HandoffsDirName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []workflow.HandoffEnvelope
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") || name == HandoffLedgerFileName {
			continue
		}
		env, err := LoadHandoffEnvelopeFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		out = append(out, env)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].HandoffID < out[j].HandoffID
	})
	return out, nil
}

// LoadHandoffLedger 只读加载 tribDir/handoffs/accepted.json；文件不存在时返回空 v1 账本。
func LoadHandoffLedger(tribDir string) (workflow.HandoffLedger, error) {
	rel := filepath.Join(HandoffsDirName, HandoffLedgerFileName)
	path := filepath.Join(tribDir, rel)
	data, err := ReadRegular(tribDir, rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return workflow.HandoffLedger{SchemaVersion: workflow.HandoffSchemaVersion}, nil
		}
		return workflow.HandoffLedger{}, err
	}
	var ledger workflow.HandoffLedger
	if err := decodeSingleJSON(data, path, &ledger); err != nil {
		return workflow.HandoffLedger{}, err
	}
	if err := workflow.ValidateHandoffLedger(ledger); err != nil {
		return workflow.HandoffLedger{}, fmt.Errorf("%w: %s: %v", ErrCorruptRecord, path, err)
	}
	return ledger, nil
}

// SaveHandoffLedger 校验版本与绑定完整性后原子写入 tribDir/handoffs/accepted.json。
func SaveHandoffLedger(tribDir string, ledger workflow.HandoffLedger) error {
	path := filepath.Join(tribDir, HandoffsDirName, HandoffLedgerFileName)
	if err := rejectSymlinkTarget(path); err != nil {
		return err
	}
	if ledger.SchemaVersion < HandoffSupportedMin || ledger.SchemaVersion > HandoffSupportedMax {
		return &SchemaVersionError{
			DiskVersion:  ledger.SchemaVersion,
			SupportedMin: HandoffSupportedMin,
			SupportedMax: HandoffSupportedMax,
			Path:         path,
		}
	}
	if err := workflow.ValidateHandoffLedger(ledger); err != nil {
		return err
	}
	return writeCanonicalJSONReplace(path, ledger)
}
