package trial

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"io"
	"regexp"
	"unicode/utf8"
)

var pkgPattern = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]*(/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*$`)
var testPattern = regexp.MustCompile(`^Test($|[A-Z0-9_][A-Za-z0-9_]*)$`)

func TaskDigest(data []byte) string {
	return sum(data)
}

func ParseTask(data []byte, digest string) (workflow.Task, error) {
	return parseTask(data, digest)
}

func parseTask(data []byte, digest string) (workflow.Task, error) {
	var q workflow.Task
	if sum(data) != digest || !utf8.Valid(data) {
		return q, fmt.Errorf("task confirmation mismatch or invalid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	open, e := decoder.Token()
	if e != nil || open != json.Delim('{') {
		return q, fmt.Errorf("expected task object")
	}
	fields := map[string]*string{"revision": &q.Revision, "brief": &q.Brief, "acceptance": &q.Acceptance, "adr": &q.ADR, "plan": &q.Plan, "base_sha": &q.BaseSHA, "edit_path": &q.EditPath, "package": &q.Package, "test": &q.Test, "seed_sha": &q.SeedSHA}
	for decoder.More() {
		token, e := decoder.Token()
		if e != nil {
			return q, e
		}
		name, ok := token.(string)
		if !ok {
			return q, fmt.Errorf("expected field name")
		}
		if name == "schema_version" && q.SchemaVersion == 0 {
			if e = decoder.Decode(&q.SchemaVersion); e != nil || q.SchemaVersion != 1 {
				return q, fmt.Errorf("expected task v1")
			}
			continue
		}
		field, ok := fields[name]
		if !ok {
			return q, fmt.Errorf("duplicate or unknown task field %q", name)
		}
		if e = decoder.Decode(field); e != nil || *field == "" {
			return q, fmt.Errorf("invalid field %s", name)
		}
		delete(fields, name)
	}
	if _, e = decoder.Token(); e != nil {
		return q, e
	}
	if _, e = decoder.Token(); e != io.EOF {
		return q, fmt.Errorf("trailing task content")
	}
	if !pkgPattern.MatchString(q.Package) || !testPattern.MatchString(q.Test) {
		return q, fmt.Errorf("invalid package or top-level test")
	}
	_, e = workflow.NewTrial(q, "check", digest)
	return q, e
}
