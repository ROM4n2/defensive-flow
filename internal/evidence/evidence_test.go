package evidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func validTaskBytes(t *testing.T) ([]byte, string) {
	t.Helper()
	task := workflow.Task{
		SchemaVersion: 1,
		Revision:      "1",
		Brief:         "sort",
		Acceptance:    "empty works",
		ADR:           "adr",
		Plan:          "plan",
		BaseSHA:       strings.Repeat("1", 40),
		EditPath:      "sort.go",
		Package:       "example.org/sort",
		Test:          "TestEmpty",
	}
	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data, TaskDigest(data)
}

func TestParseTaskValidation(t *testing.T) {
	data, digest := validTaskBytes(t)
	parsed, err := ParseTask(data, digest)
	if err != nil {
		t.Fatalf("expected valid task, got %v", err)
	}
	if parsed.Package != "example.org/sort" || parsed.Test != "TestEmpty" {
		t.Fatalf("unexpected parsed task: %+v", parsed)
	}

	// 摘要不匹配。
	if _, err := ParseTask(data, strings.Repeat("0", 64)); err == nil {
		t.Fatal("expected digest mismatch error")
	}

	// 未知字段、重复字段、尾随内容、非法包名/测试名。
	badCases := []string{
		`{"schema_version":1,"revision":"1","brief":"b","acceptance":"a","adr":"d","plan":"p","base_sha":"` + strings.Repeat("1", 40) + `","edit_path":"x.go","package":"example.org/p","test":"TestA","extra":"nope"}`,
		`{"schema_version":1,"revision":"1","revision":"2","brief":"b","acceptance":"a","adr":"d","plan":"p","base_sha":"` + strings.Repeat("1", 40) + `","edit_path":"x.go","package":"example.org/p","test":"TestA"}`,
		string(data) + ` {}`,
		`{"schema_version":1,"revision":"1","brief":"b","acceptance":"a","adr":"d","plan":"p","base_sha":"` + strings.Repeat("1", 40) + `","edit_path":"x.go","package":"bad/pkg name","test":"TestA"}`,
		`{"schema_version":1,"revision":"1","brief":"b","acceptance":"a","adr":"d","plan":"p","base_sha":"` + strings.Repeat("1", 40) + `","edit_path":"x.go","package":"example.org/p","test":"NotATest"}`,
		string([]byte{0xff, 0xfe}),
	}
	for i, raw := range badCases {
		b := []byte(raw)
		if _, err := ParseTask(b, TaskDigest(b)); err == nil {
			t.Fatalf("bad case %d unexpectedly passed: %s", i, raw)
		}
	}
}

func TestReadDetailAndAttemptThree(t *testing.T) {
	root := t.TempDir()
	taskData, digest := validTaskBytes(t)
	if err := os.WriteFile(filepath.Join(root, "task.json"), taskData, 0o600); err != nil {
		t.Fatal(err)
	}

	cand := strings.Repeat("a", 40)
	// 验证 Attempt == 3 不再被旧硬编码 (Attempt > 2) 误拒。
	k := workflow.Key{RunID: "wb-1", SpecSHA256: digest, Attempt: 3, Candidate: cand}
	attemptDir := filepath.Join(root, "attempts", "3")
	if err := os.MkdirAll(attemptDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stdout := []byte(strings.Join([]string{
		`{"Action":"start","Package":"example.org/sort"}`,
		`{"Action":"run","Package":"example.org/sort","Test":"TestEmpty"}`,
		`{"Action":"pass","Package":"example.org/sort","Test":"TestEmpty"}`,
		`{"Action":"pass","Package":"example.org/sort"}`,
	}, "\n") + "\n")
	stderr := []byte{}
	if err := os.WriteFile(filepath.Join(attemptDir, "stdout.log"), stdout, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attemptDir, "stderr.log"), stderr, 0o600); err != nil {
		t.Fatal(err)
	}

	code := 0
	start := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	r := Result{
		Key:         k,
		Package:     "example.org/sort",
		Test:        "TestEmpty",
		Argv:        GoTestArgv(),
		Tree:        "verify-3",
		Before:      cand,
		After:       cand,
		CleanBefore: true,
		CleanAfter:  true,
		Start:       start,
		End:         start.Add(time.Second),
		Code:        &code,
		Stdout:      "stdout.log",
		Stderr:      "stderr.log",
		OutHash:     Sum(stdout),
		ErrHash:     Sum(stderr),
	}
	r.Assessment = r.Assess(stdout)
	if err := WriteCanonicalJSON(filepath.Join(attemptDir, "result.json"), r); err != nil {
		t.Fatal(err)
	}

	detail, hash, err := ReadDetail(root, k)
	if err != nil {
		t.Fatalf("expected Attempt==3 ReadDetail to succeed, got %v", err)
	}
	if detail.Report.Outcome != "accepted" || detail.StdoutBytes != int64(len(stdout)) || len(hash) != 64 {
		t.Fatalf("unexpected detail: %+v hash=%q", detail, hash)
	}

	// Attempt == 0 必须被拒绝。
	badKey := k
	badKey.Attempt = 0
	if _, _, err := ReadDetail(root, badKey); err == nil {
		t.Fatal("expected Attempt==0 to fail")
	}

	// 篡改 stdout.log 后 ReadDetail 必须失败。
	if err := os.WriteFile(filepath.Join(attemptDir, "stdout.log"), append(stdout, ' '), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadDetail(root, k); err == nil {
		t.Fatal("expected tampered stdout.log to fail ReadDetail")
	}
	// 恢复后篡改 result.json 格式（非规范缩进）必须失败。
	if err := os.WriteFile(filepath.Join(attemptDir, "stdout.log"), stdout, 0o600); err != nil {
		t.Fatal(err)
	}
	rawResult, err := os.ReadFile(filepath.Join(attemptDir, "result.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attemptDir, "result.json"), append(rawResult, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadDetail(root, k); err == nil {
		t.Fatal("expected non-canonical result.json to fail ReadDetail")
	}
}

func TestAssessGoTestJSONAndFailureSummary(t *testing.T) {
	failStream := []byte(strings.Join([]string{
		`{"Action":"start","Package":"example.org/sort"}`,
		`{"Action":"run","Package":"example.org/sort","Test":"TestEmpty"}`,
		`{"Action":"fail","Package":"example.org/sort","Test":"TestEmpty"}`,
		`{"Action":"fail","Package":"example.org/sort"}`,
	}, "\n") + "\n")
	a := AssessGoTestJSON(failStream, "example.org/sort", "TestEmpty", 1)
	if a.Outcome != "rejected" || a.Reason != "test_failed" || len(a.Failures) != 1 {
		t.Fatalf("unexpected fail assessment: %+v", a)
	}

	// 半截流（无结尾换行）与构建失败。
	if got := AssessGoTestJSON(failStream[:len(failStream)-1], "example.org/sort", "TestEmpty", 1); got.Outcome != "blocked" || got.Reason != "incomplete" {
		t.Fatalf("expected incomplete for truncated stream, got %+v", got)
	}
	buildFail := []byte(`{"Action":"build-fail","Package":"example.org/sort"}` + "\n")
	if got := AssessGoTestJSON(buildFail, "example.org/sort", "TestEmpty", 1); got.Outcome != "blocked" || got.Reason != "build_error" {
		t.Fatalf("expected build_error, got %+v", got)
	}

	// FailureSummary 只保留合法名称并附相对证据路径。
	root := t.TempDir()
	evRel := "attempts/1/result.json"
	if err := os.MkdirAll(filepath.Join(root, "attempts", "1"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := Result{
		Assessment: Assessment{
			Outcome:  "rejected",
			Reason:   "test_failed",
			Failures: []string{"example.org/sort.TestEmpty", "bad name with spaces"},
		},
	}
	if err := WriteCanonicalJSON(filepath.Join(root, evRel), r); err != nil {
		t.Fatal(err)
	}
	msg, err := FailureSummary(root, workflow.Report{Evidence: evRel})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "example.org/sort.TestEmpty") || strings.Contains(msg, "bad name") || !strings.Contains(msg, evRel) {
		t.Fatalf("unexpected FailureSummary: %q", msg)
	}
}
