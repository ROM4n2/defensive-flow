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

func validCommandTaskBytes(t *testing.T) ([]byte, string) {
	t.Helper()
	task := workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "implement command verifier",
		Acceptance:    "command exits 0",
		BaseSHA:       strings.Repeat("1", 40),
		Scope:         []string{"internal/verifier", "internal/workspace"},
		Verify: workflow.VerifySpec{
			Kind:    workflow.VerifyKindCommand,
			Command: []string{"go", "test", "./..."},
		},
		Roles: workflow.RoleBindings{
			Planner:  "agy-acp",
			Builder:  "opencode-acp",
			Reviewer: "codex-cli",
		},
		MaxAttempts: 3,
	}
	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data, TaskDigest(data)
}

func validGoTestTaskBytes(t *testing.T) ([]byte, string) {
	t.Helper()
	task := workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "sort",
		Acceptance:    "empty works",
		BaseSHA:       strings.Repeat("1", 40),
		Verify: workflow.VerifySpec{
			Kind:    workflow.VerifyKindGoTest,
			Package: "example.org/sort",
			Test:    "TestEmpty",
		},
		Roles: workflow.RoleBindings{
			Planner: "agy-acp",
			Builder: "opencode-acp",
		},
	}
	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data, TaskDigest(data)
}

func TestParseTaskV4Validation(t *testing.T) {
	data, digest := validCommandTaskBytes(t)
	parsed, err := ParseTask(data, digest)
	if err != nil {
		t.Fatalf("expected valid command task, got %v", err)
	}
	if parsed.SchemaVersion != 4 || parsed.Verify.Kind != "command" || len(parsed.Verify.Command) != 3 {
		t.Fatalf("unexpected parsed command task: %+v", parsed)
	}

	gtData, gtDigest := validGoTestTaskBytes(t)
	gtParsed, err := ParseTask(gtData, gtDigest)
	if err != nil {
		t.Fatalf("expected valid go-test task, got %v", err)
	}
	if gtParsed.Verify.Package != "example.org/sort" || gtParsed.Verify.Test != "TestEmpty" {
		t.Fatalf("unexpected parsed go-test task: %+v", gtParsed)
	}

	// 摘要不匹配。
	if _, err := ParseTask(data, strings.Repeat("0", 64)); err == nil {
		t.Fatal("expected digest mismatch error")
	}

	base := strings.Repeat("1", 40)
	badCases := []string{
		// 旧 schema_version=1 被拒绝。
		`{"schema_version":1,"revision":"1","brief":"b","acceptance":"a","base_sha":"` + base + `","verify":{"kind":"command","command":["go","test"]},"roles":{"planner":"a","builder":"b"}}`,
		// 未知顶层字段。
		`{"schema_version":4,"revision":"1","brief":"b","acceptance":"a","base_sha":"` + base + `","verify":{"kind":"command","command":["go","test"]},"roles":{"planner":"a","builder":"b"},"extra":1}`,
		// 重复顶层字段。
		`{"schema_version":4,"revision":"1","revision":"2","brief":"b","acceptance":"a","base_sha":"` + base + `","verify":{"kind":"command","command":["go","test"]},"roles":{"planner":"a","builder":"b"}}`,
		// 未知/重复嵌套字段。
		`{"schema_version":4,"revision":"1","brief":"b","acceptance":"a","base_sha":"` + base + `","verify":{"kind":"command","command":["go"],"nope":1},"roles":{"planner":"a","builder":"b"}}`,
		`{"schema_version":4,"revision":"1","brief":"b","acceptance":"a","base_sha":"` + base + `","verify":{"kind":"command","command":["go"]},"roles":{"planner":"a","planner":"c","builder":"b"}}`,
		// 尾随内容。
		string(data) + ` {}`,
		// 非法 scope。
		`{"schema_version":4,"revision":"1","brief":"b","acceptance":"a","base_sha":"` + base + `","scope":["../escape"],"verify":{"kind":"command","command":["go","test"]},"roles":{"planner":"a","builder":"b"}}`,
		// 非法 go-test 包名/测试名。
		`{"schema_version":4,"revision":"1","brief":"b","acceptance":"a","base_sha":"` + base + `","verify":{"kind":"go-test","package":"bad/pkg name","test":"TestA"},"roles":{"planner":"a","builder":"b"}}`,
		`{"schema_version":4,"revision":"1","brief":"b","acceptance":"a","base_sha":"` + base + `","verify":{"kind":"go-test","package":"example.org/p","test":"NotATest"},"roles":{"planner":"a","builder":"b"}}`,
		// 非法 UTF-8。
		string([]byte{0xff, 0xfe}),
	}
	for i, raw := range badCases {
		b := []byte(raw)
		if _, err := ParseTask(b, TaskDigest(b)); err == nil {
			t.Fatalf("bad case %d unexpectedly passed: %s", i, raw)
		}
	}
}

func TestReadDetailCommandMode(t *testing.T) {
	root := t.TempDir()
	taskData, digest := validCommandTaskBytes(t)
	if err := os.WriteFile(filepath.Join(root, "task.json"), taskData, 0o600); err != nil {
		t.Fatal(err)
	}

	cand := strings.Repeat("a", 40)
	writeAttempt := func(attempt int, code int, fault string, cleanAfter bool, stdout []byte) workflow.Key {
		t.Helper()
		k := workflow.Key{RunID: "wb-1", SpecSHA256: digest, Attempt: attempt, Candidate: cand}
		dir := filepath.Join(root, "attempts", string(rune('0'+attempt)))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		stderr := []byte{}
		if err := os.WriteFile(filepath.Join(dir, "stdout.log"), stdout, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "stderr.log"), stderr, 0o600); err != nil {
			t.Fatal(err)
		}
		start := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
		r := Result{
			Key:         k,
			Kind:        workflow.VerifyKindCommand,
			Argv:        []string{"go", "test", "./..."},
			Tree:        "verify-" + string(rune('0'+attempt)),
			Before:      cand,
			After:       cand,
			CleanBefore: true,
			CleanAfter:  cleanAfter,
			Start:       start,
			End:         start.Add(time.Second),
			Code:        &code,
			Fault:       fault,
			Stdout:      "stdout.log",
			Stderr:      "stderr.log",
			OutHash:     Sum(stdout),
			ErrHash:     Sum(stderr),
		}
		r.Assessment = r.Assess(stdout)
		if err := WriteCanonicalJSON(filepath.Join(dir, "result.json"), r); err != nil {
			t.Fatal(err)
		}
		return k
	}

	// 退出码 0 -> accepted。
	k1 := writeAttempt(1, 0, "", true, []byte("ok all\n"))
	d1, _, err := ReadDetail(root, k1)
	if err != nil {
		t.Fatalf("expected command pass ReadDetail ok, got %v", err)
	}
	if d1.Report.Outcome != "accepted" || d1.Kind != "command" {
		t.Fatalf("unexpected d1: %+v", d1)
	}

	// 非零退出且无 fault -> rejected(command_failed)。
	k2 := writeAttempt(2, 2, "", true, []byte("failed\n"))
	d2, _, err := ReadDetail(root, k2)
	if err != nil {
		t.Fatalf("expected command fail ReadDetail ok, got %v", err)
	}
	if d2.Report.Outcome != "rejected" || d2.Report.Reason != "command_failed" {
		t.Fatalf("unexpected d2: %+v", d2)
	}
	summary, err := FailureSummary(root, d2.Report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "command_failed") || !strings.Contains(summary, "exit 2") || !strings.Contains(summary, d2.Report.Evidence) {
		t.Fatalf("unexpected command FailureSummary: %q", summary)
	}

	// 脏工作树 -> blocked(drift)。
	k3 := writeAttempt(3, 0, "", false, []byte("ok\n"))
	d3, _, err := ReadDetail(root, k3)
	if err != nil {
		t.Fatalf("expected drift ReadDetail ok, got %v", err)
	}
	if d3.Report.Outcome != "blocked" || d3.Report.Reason != "drift" {
		t.Fatalf("unexpected d3: %+v", d3)
	}

	// 超时故障 -> blocked(idle_timeout)。
	k4 := writeAttempt(4, -1, "idle_timeout", true, []byte{})
	d4, _, err := ReadDetail(root, k4)
	if err != nil {
		t.Fatalf("expected timeout ReadDetail ok, got %v", err)
	}
	if d4.Report.Outcome != "blocked" || d4.Report.Reason != "idle_timeout" {
		t.Fatalf("unexpected d4: %+v", d4)
	}
}

func TestReadDetailGoTestModeAndIntegrity(t *testing.T) {
	root := t.TempDir()
	taskData, digest := validGoTestTaskBytes(t)
	if err := os.WriteFile(filepath.Join(root, "task.json"), taskData, 0o600); err != nil {
		t.Fatal(err)
	}

	cand := strings.Repeat("a", 40)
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
		Kind:        workflow.VerifyKindGoTest,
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
		t.Fatalf("expected go-test ReadDetail ok, got %v", err)
	}
	if detail.Report.Outcome != "accepted" || detail.Kind != "go-test" || len(hash) != 64 {
		t.Fatalf("unexpected detail: %+v hash=%q", detail, hash)
	}

	// 篡改 stdout.log 后 ReadDetail 必须失败。
	if err := os.WriteFile(filepath.Join(attemptDir, "stdout.log"), append(stdout, ' '), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadDetail(root, k); err == nil {
		t.Fatal("expected tampered stdout.log to fail ReadDetail")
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

	if got := AssessGoTestJSON(failStream[:len(failStream)-1], "example.org/sort", "TestEmpty", 1); got.Outcome != "blocked" || got.Reason != "incomplete" {
		t.Fatalf("expected incomplete for truncated stream, got %+v", got)
	}
	buildFail := []byte(`{"Action":"build-fail","Package":"example.org/sort"}` + "\n")
	if got := AssessGoTestJSON(buildFail, "example.org/sort", "TestEmpty", 1); got.Outcome != "blocked" || got.Reason != "build_error" {
		t.Fatalf("expected build_error, got %+v", got)
	}

	root := t.TempDir()
	evRel := "attempts/1/result.json"
	if err := os.MkdirAll(filepath.Join(root, "attempts", "1"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := Result{
		Kind: workflow.VerifyKindGoTest,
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
