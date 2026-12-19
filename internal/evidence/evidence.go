package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// GoTestArgv 返回标准 Go 测试验收命令行副本（避免调用方修改共享切片）。
func GoTestArgv() []string {
	return []string{"go", "test", "-count=1", "-json", "./..."}
}

// Detail 是校验通过后的完整验收证据明细。
type Detail struct {
	Key          workflow.Key    `json:"key"`
	Kind         string          `json:"kind"`
	Report       workflow.Report `json:"report"`
	Package      string          `json:"package,omitempty"`
	Test         string          `json:"test,omitempty"`
	Argv         []string        `json:"argv,omitempty"`
	TargetStatus string          `json:"target_status,omitempty"`
	Failures     []string        `json:"failures,omitempty"`
	ExitCode     *int            `json:"exit_code"`
	Fault        string          `json:"fault,omitempty"`
	StartedAt    time.Time       `json:"started_at"`
	EndedAt      time.Time       `json:"ended_at"`
	StdoutPath   string          `json:"stdout_path"`
	StderrPath   string          `json:"stderr_path"`
	StdoutSHA256 string          `json:"stdout_sha256"`
	StderrSHA256 string          `json:"stderr_sha256"`
	StdoutBytes  int64           `json:"stdout_bytes"`
	StderrBytes  int64           `json:"stderr_bytes"`
}

// Result 是 attempts/<N>/result.json 的规范落盘结构（支持 command 与 go-test 双模式）。
type Result struct {
	Key         workflow.Key `json:"key"`
	Kind        string       `json:"kind,omitempty"`
	Package     string       `json:"package,omitempty"`
	Test        string       `json:"test,omitempty"`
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
	Assessment  Assessment   `json:"assessment"`
	Stdout      string       `json:"stdout"`
	Stderr      string       `json:"stderr"`
	OutHash     string       `json:"stdout_sha256"`
	ErrHash     string       `json:"stderr_sha256"`
}

// EffectiveKind 返回结果对应的验收模式（空值默认为 go-test 以兼容无 Kind 字段测试夹具）。
func (r Result) EffectiveKind() string {
	if r.Kind != "" {
		return r.Kind
	}
	if r.Package != "" || r.Test != "" {
		return workflow.VerifyKindGoTest
	}
	return workflow.VerifyKindCommand
}

// Assess 基于执行故障、洁净状态、模式与 stdout 推导证据裁定。
func (r Result) Assess(out []byte) Assessment {
	if r.Fault != "" {
		return Assessment{Outcome: "blocked", Reason: r.Fault}
	}
	if r.Code == nil || !r.CleanAfter || r.After != r.Before {
		return Assessment{Outcome: "blocked", Reason: "drift"}
	}
	if r.EffectiveKind() == workflow.VerifyKindCommand {
		if *r.Code == 0 {
			return Assessment{Outcome: "accepted"}
		}
		return Assessment{Outcome: "rejected", Reason: "command_failed"}
	}
	return AssessGoTestJSON(out, r.Package, r.Test, *r.Code)
}

// Sum 计算字节切片的 SHA-256 小写十六进制摘要。
func Sum(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// CreateExclusive 以 O_CREATE|O_EXCL|O_WRONLY 和 0600 权限新建文件。
func CreateExclusive(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
}

// WriteCanonicalJSON 以规范缩进 JSON 排他写盘并 fsync。
func WriteCanonicalJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := CreateExclusive(path)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Sync(), f.Close())
}

// DecodeCanonical 只接受本程序生成的规范缩进 JSON，避免重复字段、未知键和尾随内容。
func DecodeCanonical(data []byte, v any) error {
	if err := json.Unmarshal(data, v); err != nil {
		return err
	}
	got, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if !bytes.Equal(data, got) {
		return fmt.Errorf("noncanonical record")
	}
	return nil
}

// ReadRegular 读取 root 下指定的常规文件，拒绝目录、符号链接等非普通文件。
func ReadRegular(root, name string) ([]byte, error) {
	path := filepath.Join(root, name)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not regular: %s", name)
	}
	return os.ReadFile(path)
}

func canonical(path string) (string, error) {
	p, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

// ReadDetail 校验任务与尝试目录完整性，并返回完整证据明细及 result.json 摘要。
func ReadDetail(root string, k workflow.Key) (Detail, string, error) {
	data, err := ReadRegular(root, "task.json")
	if err != nil {
		return Detail{}, "", err
	}
	task, err := ParseTask(data, k.SpecSHA256)
	if err != nil {
		return Detail{}, "", err
	}
	return ReadResultDetailForVerify(root, k, task.Verify)
}

// ReadResultDetail 兼容 go-test 模式的参数签名。
func ReadResultDetail(root string, k workflow.Key, pkg, test string) (Detail, string, error) {
	return ReadResultDetailForVerify(root, k, workflow.VerifySpec{
		Kind:    workflow.VerifyKindGoTest,
		Package: pkg,
		Test:    test,
	})
}

// ReadResultDetailForVerify 校验指定 attempt 的 result.json、日志摘要与裁定一致性。
func ReadResultDetailForVerify(root string, k workflow.Key, spec workflow.VerifySpec) (Detail, string, error) {
	var zero Detail
	if k.Attempt < 1 {
		return zero, "", fmt.Errorf("evidence mismatch")
	}
	relDir := fmt.Sprintf("attempts/%d", k.Attempt)
	path := relDir + "/result.json"
	dir := filepath.Dir(filepath.Join(root, path))
	real, err := canonical(dir)
	if err != nil {
		return zero, "", err
	}
	base, err := canonical(root)
	if err != nil || real != filepath.Dir(filepath.Join(base, path)) {
		return zero, "", fmt.Errorf("invalid attempt path")
	}
	data, err := ReadRegular(dir, "result.json")
	if err != nil {
		return zero, "", err
	}
	var r Result
	if err = DecodeCanonical(data, &r); err != nil {
		return zero, "", err
	}
	kind := spec.Kind
	if kind == "" {
		kind = workflow.VerifyKindCommand
	}
	if k != r.Key ||
		r.EffectiveKind() != kind ||
		r.Tree != fmt.Sprintf("verify-%d", k.Attempt) ||
		!r.CleanBefore ||
		r.Before != k.Candidate ||
		r.Start.IsZero() ||
		r.End.Before(r.Start) ||
		r.Stdout != "stdout.log" ||
		r.Stderr != "stderr.log" {
		return zero, "", fmt.Errorf("evidence mismatch")
	}
	switch kind {
	case workflow.VerifyKindGoTest:
		if !slices.Equal(r.Argv, GoTestArgv()) || (spec.Package != "" && (spec.Package != r.Package || spec.Test != r.Test)) {
			return zero, "", fmt.Errorf("evidence mismatch")
		}
	case workflow.VerifyKindCommand:
		if len(r.Argv) == 0 || (len(spec.Command) > 0 && !slices.Equal(r.Argv, spec.Command)) {
			return zero, "", fmt.Errorf("evidence mismatch")
		}
	default:
		return zero, "", fmt.Errorf("unsupported verify kind: %q", kind)
	}
	out, err := ReadRegular(dir, r.Stdout)
	if err != nil {
		return zero, "", err
	}
	stderr, err := ReadRegular(dir, r.Stderr)
	if err != nil {
		return zero, "", err
	}
	if r.OutHash != Sum(out) || r.ErrHash != Sum(stderr) || !reflect.DeepEqual(r.Assessment, r.Assess(out)) {
		return zero, "", fmt.Errorf("evidence integrity failure")
	}
	report := workflow.Report{Key: k, Outcome: r.Assessment.Outcome, Reason: r.Assessment.Reason, Evidence: path}
	detail := Detail{
		Key:          k,
		Kind:         kind,
		Report:       report,
		Package:      r.Package,
		Test:         r.Test,
		Argv:         slices.Clone(r.Argv),
		TargetStatus: r.Assessment.Target,
		Failures:     slices.Clone(r.Assessment.Failures),
		ExitCode:     r.Code,
		Fault:        r.Fault,
		StartedAt:    r.Start,
		EndedAt:      r.End,
		StdoutPath:   relDir + "/" + r.Stdout,
		StderrPath:   relDir + "/" + r.Stderr,
		StdoutSHA256: r.OutHash,
		StderrSHA256: r.ErrHash,
		StdoutBytes:  int64(len(out)),
		StderrBytes:  int64(len(stderr)),
	}
	return detail, Sum(data), nil
}

// FailureSummary 提取失败摘要和证据相对路径，不转发原始测试输出文本。
func FailureSummary(root string, p workflow.Report) (string, error) {
	data, err := ReadRegular(root, p.Evidence)
	if err != nil {
		return "", err
	}
	var r Result
	if err = DecodeCanonical(data, &r); err != nil {
		return "", err
	}
	if r.Assessment.Reason == "command_failed" {
		codeStr := "unknown"
		if r.Code != nil {
			codeStr = fmt.Sprintf("%d", *r.Code)
		}
		return fmt.Sprintf("command_failed: exit %s (%s)", codeStr, p.Evidence), nil
	}
	msg := "test_failed: "
	for _, name := range r.Assessment.Failures {
		if len(msg)+len(name) > 800 {
			break
		}
		if pkgPattern.MatchString(name) {
			msg += name + " "
		}
	}
	return msg + "(" + p.Evidence + ")", nil
}
