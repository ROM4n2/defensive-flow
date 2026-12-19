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

// ParseTask 严格解析 schema_version = 4 的 task.json 字节并核对摘要、字段唯一性与验收规格。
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
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return q, err
		}
		name, ok := token.(string)
		if !ok {
			return q, fmt.Errorf("expected field name")
		}
		if seen[name] {
			return q, fmt.Errorf("duplicate task field %q", name)
		}
		seen[name] = true
		switch name {
		case "schema_version":
			if err = decoder.Decode(&q.SchemaVersion); err != nil || q.SchemaVersion != workflow.TaskSchemaVersion {
				return q, fmt.Errorf("expected task schema_version %d", workflow.TaskSchemaVersion)
			}
		case "revision":
			if err = decodeNonEmptyString(decoder, &q.Revision, name); err != nil {
				return q, err
			}
		case "brief":
			if err = decodeNonEmptyString(decoder, &q.Brief, name); err != nil {
				return q, err
			}
		case "acceptance":
			if err = decodeNonEmptyString(decoder, &q.Acceptance, name); err != nil {
				return q, err
			}
		case "base_sha":
			if err = decodeNonEmptyString(decoder, &q.BaseSHA, name); err != nil {
				return q, err
			}
		case "scope":
			if err = decoder.Decode(&q.Scope); err != nil {
				return q, fmt.Errorf("invalid field scope: %w", err)
			}
		case "verify":
			if q.Verify, err = decodeVerifySpec(decoder); err != nil {
				return q, err
			}
		case "roles":
			if q.Roles, err = decodeRoleBindings(decoder); err != nil {
				return q, err
			}
		case "max_attempts":
			if err = decoder.Decode(&q.MaxAttempts); err != nil {
				return q, fmt.Errorf("invalid field max_attempts: %w", err)
			}
		default:
			return q, fmt.Errorf("unknown task field %q", name)
		}
	}
	if _, err = decoder.Token(); err != nil {
		return q, err
	}
	if _, err = decoder.Token(); err != io.EOF {
		return q, fmt.Errorf("trailing task content")
	}
	if q.Verify.Kind == "" {
		q.Verify.Kind = workflow.VerifyKindCommand
	}
	if q.Verify.Kind == workflow.VerifyKindGoTest {
		if !pkgPattern.MatchString(q.Verify.Package) || !testPattern.MatchString(q.Verify.Test) {
			return q, fmt.Errorf("invalid package or top-level test")
		}
	}
	if err = workflow.ValidateTask(q, "check", digest); err != nil {
		return q, err
	}
	return q, nil
}

func decodeNonEmptyString(dec *json.Decoder, dst *string, name string) error {
	if err := dec.Decode(dst); err != nil || *dst == "" {
		return fmt.Errorf("invalid field %s", name)
	}
	return nil
}

func decodeVerifySpec(dec *json.Decoder) (workflow.VerifySpec, error) {
	var v workflow.VerifySpec
	open, err := dec.Token()
	if err != nil || open != json.Delim('{') {
		return v, fmt.Errorf("expected verify object")
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return v, err
		}
		name, ok := tok.(string)
		if !ok {
			return v, fmt.Errorf("expected verify field name")
		}
		if seen[name] {
			return v, fmt.Errorf("duplicate verify field %q", name)
		}
		seen[name] = true
		switch name {
		case "kind":
			if err = decodeNonEmptyString(dec, &v.Kind, "verify.kind"); err != nil {
				return v, err
			}
		case "command":
			if err = dec.Decode(&v.Command); err != nil {
				return v, fmt.Errorf("invalid verify.command: %w", err)
			}
		case "package":
			if err = decodeNonEmptyString(dec, &v.Package, "verify.package"); err != nil {
				return v, err
			}
		case "test":
			if err = decodeNonEmptyString(dec, &v.Test, "verify.test"); err != nil {
				return v, err
			}
		default:
			return v, fmt.Errorf("unknown verify field %q", name)
		}
	}
	if _, err = dec.Token(); err != nil {
		return v, err
	}
	return v, nil
}

func decodeRoleBindings(dec *json.Decoder) (workflow.RoleBindings, error) {
	var rb workflow.RoleBindings
	open, err := dec.Token()
	if err != nil || open != json.Delim('{') {
		return rb, fmt.Errorf("expected roles object")
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return rb, err
		}
		name, ok := tok.(string)
		if !ok {
			return rb, fmt.Errorf("expected roles field name")
		}
		if seen[name] {
			return rb, fmt.Errorf("duplicate roles field %q", name)
		}
		seen[name] = true
		switch name {
		case "planner":
			if err = decodeNonEmptyString(dec, &rb.Planner, "roles.planner"); err != nil {
				return rb, err
			}
		case "builder":
			if err = decodeNonEmptyString(dec, &rb.Builder, "roles.builder"); err != nil {
				return rb, err
			}
		case "reviewer":
			if err = dec.Decode(&rb.Reviewer); err != nil {
				return rb, fmt.Errorf("invalid roles.reviewer: %w", err)
			}
		default:
			return rb, fmt.Errorf("unknown roles field %q", name)
		}
	}
	if _, err = dec.Token(); err != nil {
		return rb, err
	}
	return rb, nil
}
