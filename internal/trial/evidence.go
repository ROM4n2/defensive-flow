package trial

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"
)

type result struct {
	Key         workflow.Key `json:"key"`
	Package     string       `json:"package"`
	Test        string       `json:"test"`
	Argv        []string     `json:"argv"`
	Tree        string       `json:"worktree"`
	Before      string       `json:"before_sha"`
	After       string       `json:"after_sha"`
	CleanBefore bool         `json:"clean_before"`
	CleanAfter  bool         `json:"clean_after"`
	Start       time.Time    `json:"started_at"`
	End         time.Time    `json:"ended_at"`
	Code        *int         `json:"exit_code"`
	Fault       string       `json:"fault,omitempty"`
	Assessment  assessment   `json:"assessment"`
	Stdout      string       `json:"stdout"`
	Stderr      string       `json:"stderr"`
	OutHash     string       `json:"stdout_sha256"`
	ErrHash     string       `json:"stderr_sha256"`
}

func sum(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func create(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
}
func save(path string, data []byte) error {
	f, e := create(path)
	if e != nil {
		return e
	}
	_, e = f.Write(data)
	return errors.Join(e, f.Sync(), f.Close())
}
func saveJSON(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	return save(path, b)
}
func regular(root, name string) ([]byte, error) {
	path := filepath.Join(root, name)
	info, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not regular: %s", name)
	}
	return os.ReadFile(path)
}

// 只读回放只接受本程序生成的规范格式，避免重复字段、未知键和尾随内容。
func decode(data []byte, v any) error {
	if e := json.Unmarshal(data, v); e != nil {
		return e
	}
	got, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	if !bytes.Equal(data, got) {
		return fmt.Errorf("noncanonical record")
	}
	return nil
}
func (r result) assess(out []byte) assessment {
	if r.Fault != "" {
		return assessment{Outcome: "blocked", Reason: r.Fault}
	}
	if r.Code == nil || !r.CleanAfter || r.After != r.Before {
		return assessment{Outcome: "blocked", Reason: "drift"}
	}
	return classify(out, r.Package, r.Test, *r.Code)
}
func ReadEvidence(root string, k workflow.Key) (workflow.Report, error) {
	data, e := regular(root, "task.json")
	if e != nil {
		return workflow.Report{}, e
	}
	task, e := parseTask(data, k.SpecSHA256)
	if e != nil {
		return workflow.Report{}, e
	}
	p, _, e := readResult(root, k, task.Package, task.Test)
	return p, e
}
func readResult(root string, k workflow.Key, pkg, test string) (workflow.Report, string, error) {
	var zero workflow.Report
	path := fmt.Sprintf("attempts/%d/result.json", k.Attempt)
	dir := filepath.Dir(filepath.Join(root, path))
	real, e := canonical(dir)
	if e != nil {
		return zero, "", e
	}
	base, e := canonical(root)
	if e != nil || real != filepath.Dir(filepath.Join(base, path)) {
		return zero, "", fmt.Errorf("invalid attempt path")
	}
	data, e := regular(dir, "result.json")
	if e != nil {
		return zero, "", e
	}
	var r result
	if e = decode(data, &r); e != nil {
		return zero, "", e
	}
	if k != r.Key || k.Attempt < 1 || k.Attempt > 2 || r.Tree != fmt.Sprintf("verify-%d", k.Attempt) || !slices.Equal(r.Argv, argv) || !r.CleanBefore || r.Before != k.Candidate || r.Start.IsZero() || r.End.Before(r.Start) || r.Stdout != "stdout.log" || r.Stderr != "stderr.log" || (pkg != "" && (pkg != r.Package || test != r.Test)) {
		return zero, "", fmt.Errorf("evidence mismatch")
	}
	out, e := regular(dir, r.Stdout)
	if e != nil {
		return zero, "", e
	}
	stderr, e := regular(dir, r.Stderr)
	if e != nil {
		return zero, "", e
	}
	if r.OutHash != sum(out) || r.ErrHash != sum(stderr) || !reflect.DeepEqual(r.Assessment, r.assess(out)) {
		return zero, "", fmt.Errorf("evidence integrity failure")
	}
	return workflow.Report{Key: k, Outcome: r.Assessment.Outcome, Reason: r.Assessment.Reason, Evidence: path}, sum(data), nil
}
