package evidence

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// CheckpointFileName 是单条支流崩溃恢复检查点的标准文件名。
	CheckpointFileName = "checkpoint.json"
	// CheckpointSupportedMin 是当前版本支持读取的最小检查点 schema 版本。
	CheckpointSupportedMin = 1
	// CheckpointSupportedMax 是当前版本支持读取的最大检查点 schema 版本。
	CheckpointSupportedMax = 1
)

// ErrCorruptRecord 表示检查点 JSON 语法损坏或字段违反结构契约（永久错误，严禁覆盖原文件）。
var ErrCorruptRecord = errors.New("corrupt checkpoint record")

// SchemaVersionError 描述磁盘 schema_version 超出当前程序支持范围的永久错误。
type SchemaVersionError struct {
	DiskVersion  int
	SupportedMin int
	SupportedMax int
	Path         string
}

func (e *SchemaVersionError) Error() string {
	return fmt.Sprintf("%s: disk schema_version=%d (supported %d..%d)",
		ErrUnsupportedSchemaVersion.Error(), e.DiskVersion, e.SupportedMin, e.SupportedMax)
}

func (e *SchemaVersionError) Unwrap() error {
	return ErrUnsupportedSchemaVersion
}

func decodeCheckpointJSON(data []byte, path string) (workflow.AttemptCheckpoint, error) {
	var header struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return workflow.AttemptCheckpoint{}, fmt.Errorf("%w: %s: %v", ErrCorruptRecord, path, err)
	}
	if header.SchemaVersion == nil {
		return workflow.AttemptCheckpoint{}, fmt.Errorf("%w: %s: missing schema_version", ErrCorruptRecord, path)
	}
	ver := *header.SchemaVersion
	if ver < CheckpointSupportedMin || ver > CheckpointSupportedMax {
		return workflow.AttemptCheckpoint{}, &SchemaVersionError{
			DiskVersion:  ver,
			SupportedMin: CheckpointSupportedMin,
			SupportedMax: CheckpointSupportedMax,
			Path:         path,
		}
	}

	var cp workflow.AttemptCheckpoint
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&cp); err != nil {
		return workflow.AttemptCheckpoint{}, fmt.Errorf("%w: %s: %v", ErrCorruptRecord, path, err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return workflow.AttemptCheckpoint{}, fmt.Errorf("%w: %s: trailing content after JSON object", ErrCorruptRecord, path)
	}
	if err := workflow.ValidateAttemptCheckpoint(cp); err != nil {
		return workflow.AttemptCheckpoint{}, fmt.Errorf("%w: %s: %v", ErrCorruptRecord, path, err)
	}
	return cp, nil
}

// SaveAttemptCheckpoint 校验版本与契约后原子写入 tribDir/checkpoint.json。
func SaveAttemptCheckpoint(tribDir string, cp workflow.AttemptCheckpoint) error {
	path := filepath.Join(tribDir, CheckpointFileName)
	if cp.SchemaVersion < CheckpointSupportedMin || cp.SchemaVersion > CheckpointSupportedMax {
		return &SchemaVersionError{
			DiskVersion:  cp.SchemaVersion,
			SupportedMin: CheckpointSupportedMin,
			SupportedMax: CheckpointSupportedMax,
			Path:         path,
		}
	}
	if err := workflow.ValidateAttemptCheckpoint(cp); err != nil {
		return err
	}
	return writeCanonicalJSONReplace(path, cp)
}

// LoadAttemptCheckpoint 只读加载并校验 tribDir/checkpoint.json。
// 未知未来 schema_version 返回 *SchemaVersionError（包装 ErrUnsupportedSchemaVersion），
// 损坏 JSON 返回 ErrCorruptRecord；两条错误路径均绝不修改或删除磁盘原文件。
// 若文件不存在则返回 os.ErrNotExist（供旧支流兼容）。
func LoadAttemptCheckpoint(tribDir string) (workflow.AttemptCheckpoint, error) {
	path := filepath.Join(tribDir, CheckpointFileName)
	data, err := ReadRegular(tribDir, CheckpointFileName)
	if err != nil {
		return workflow.AttemptCheckpoint{}, err
	}
	return decodeCheckpointJSON(data, path)
}
