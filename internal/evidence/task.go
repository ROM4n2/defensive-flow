package evidence

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

var (
	pkgPattern  = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]*(/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*$`)
	testPattern = regexp.MustCompile(`^Test($|[A-Z0-9_][A-Za-z0-9_]*)$`)
)

// TaskDigest 计算任务原始字节的 SHA-256 十六进制摘要。
func TaskDigest(data []byte) string {
	return Sum(data)
}

// ParseTask 严格解析 task.json 字节并核对摘要、字段唯一性、包名与顶层测试名。
func ParseTask(data []byte, digest string) (workflow.Task, error) {
	var q workflow.Task
	if Sum(data) != digest || !utf8.Valid(data) {
		return q, fmt.Errorf("task confirmation mismatch or invalid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	open, err := decoder.Token()
	if err != nil || open != json.Delim('{') {
		return q, fmt.Errorf("expected task object")
	}
	fields := map[string]*string{
		"revision":   &q.Revision,
		"brief":      &q.Brief,
		"acceptance": &q.Acceptance,
		"adr":        &q.ADR,
		"plan":       &q.Plan,
		"base_sha":   &q.BaseSHA,
		"edit_path":  &q.EditPath,
		"package":    &q.Package,
		"test":       &q.Test,
		"seed_sha":   &q.SeedSHA,
	}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return q, err
		}
		name, ok := token.(string)
		if !ok {
			return q, fmt.Errorf("expected field name")
		}
		if name == "schema_version" && q.SchemaVersion == 0 {
			if err = decoder.Decode(&q.SchemaVersion); err != nil || q.SchemaVersion != 1 {
				return q, fmt.Errorf("expected task v1")
			}
			continue
		}
		field, ok := fields[name]
		if !ok {
			return q, fmt.Errorf("duplicate or unknown task field %q", name)
		}
		if err = decoder.Decode(field); err != nil || *field == "" {
			return q, fmt.Errorf("invalid field %s", name)
		}
		delete(fields, name)
	}
	if _, err = decoder.Token(); err != nil {
		return q, err
	}
	if _, err = decoder.Token(); err != io.EOF {
		return q, fmt.Errorf("trailing task content")
	}
	if !pkgPattern.MatchString(q.Package) || !testPattern.MatchString(q.Test) {
		return q, fmt.Errorf("invalid package or top-level test")
	}
	if err = workflow.ValidateTask(q, "check", digest); err != nil {
		return q, err
	}
	return q, nil
}
