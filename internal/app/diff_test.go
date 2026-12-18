package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestReadCandidateDiffTwoRoundWorkbench(t *testing.T) {
	svc, out := newLogTestRun(t)
	ctx := t.Context()

	view, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Attempts) != 2 {
		t.Fatalf("expected 2 recorded attempts, got %d", len(view.Attempts))
	}
	base := view.BaseSHA
	candA := view.Attempts[0].Candidate
	candB := view.Attempts[1].Candidate
	if base == "" || candA == "" || candB == "" || candA == base || candB == candA {
		t.Fatalf("unexpected fixture shas: base=%s A=%s B=%s", base, candA, candB)
	}
	runJSONBefore, err := os.ReadFile(filepath.Join(out, "run.json"))
	if err != nil {
		t.Fatal(err)
	}

	// 默认：最新轮次 base..B。
	latest, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out})
	if err != nil {
		t.Fatal(err)
	}
	if latest.RunDir != out || latest.Attempt != 2 || latest.Against != "base" || latest.FromSHA != base || latest.ToSHA != candB {
		t.Fatalf("unexpected latest diff header: %+v", latest)
	}
	if len(latest.Files) != 1 || latest.Files[0].Path != "p.go" || latest.Files[0].Status != "M" ||
		latest.Files[0].Additions != 1 || latest.Files[0].Deletions != 1 || latest.Files[0].Binary {
		t.Fatalf("unexpected latest files: %+v", latest.Files)
	}
	if latest.Truncated || latest.TotalBytes != int64(len(latest.Patch)) || latest.TotalBytes == 0 {
		t.Fatalf("unexpected latest patch metadata: truncated=%v total=%d len=%d", latest.Truncated, latest.TotalBytes, len(latest.Patch))
	}
	if !strings.Contains(latest.Patch, "-func F() int { return 0 }") || !strings.Contains(latest.Patch, "+func F() int { return 2 }") {
		t.Fatalf("unexpected base..B patch:\n%s", latest.Patch)
	}

	// 第 1 轮：base..A。
	first, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out, Attempt: 1})
	if err != nil {
		t.Fatal(err)
	}
	if first.Attempt != 1 || first.Against != "base" || first.FromSHA != base || first.ToSHA != candA {
		t.Fatalf("unexpected attempt 1 diff header: %+v", first)
	}
	if !strings.Contains(first.Patch, "-func F() int { return 0 }") || !strings.Contains(first.Patch, "+func F() int { return 1 }") ||
		strings.Contains(first.Patch, "return 2") {
		t.Fatalf("unexpected base..A patch:\n%s", first.Patch)
	}

	// 第 2 轮 against=prev：A..B。
	prev, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out, Attempt: 2, Against: "prev"})
	if err != nil {
		t.Fatal(err)
	}
	if prev.Attempt != 2 || prev.Against != "prev" || prev.FromSHA != candA || prev.ToSHA != candB {
		t.Fatalf("unexpected attempt 2 prev diff header: %+v", prev)
	}
	if !strings.Contains(prev.Patch, "-func F() int { return 1 }") || !strings.Contains(prev.Patch, "+func F() int { return 2 }") ||
		strings.Contains(prev.Patch, "return 0") {
		t.Fatalf("unexpected A..B patch:\n%s", prev.Patch)
	}

	// 第 1 轮 against=prev 退化为 base..A。
	degraded, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out, Attempt: 1, Against: "prev"})
	if err != nil {
		t.Fatal(err)
	}
	if degraded.Attempt != 1 || degraded.Against != "base" || degraded.FromSHA != base || degraded.ToSHA != candA {
		t.Fatalf("unexpected degraded prev diff header: %+v", degraded)
	}
	if !strings.Contains(degraded.Patch, "+func F() int { return 1 }") || strings.Contains(degraded.Patch, "return 2") {
		t.Fatalf("unexpected degraded patch:\n%s", degraded.Patch)
	}

	// 通过已登记候选 SHA 指定轮次。
	byCandidate, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out, Candidate: candB})
	if err != nil {
		t.Fatal(err)
	}
	if byCandidate.Attempt != 2 || byCandidate.FromSHA != base || byCandidate.ToSHA != candB {
		t.Fatalf("unexpected candidate diff header: %+v", byCandidate)
	}

	// stat-only 与 path 过滤。
	statOnly, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out, StatOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(statOnly.Files) != 1 || statOnly.Patch != "" || statOnly.Truncated || statOnly.TotalBytes != 0 {
		t.Fatalf("unexpected stat-only diff: %+v", statOnly)
	}
	filtered, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out, Path: "p.go"})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Files) != 1 || filtered.Files[0].Path != "p.go" || filtered.Patch != latest.Patch {
		t.Fatalf("unexpected filtered diff: %+v", filtered)
	}
	unchanged, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out, Path: "go.mod"})
	if err != nil {
		t.Fatal(err)
	}
	if len(unchanged.Files) != 0 || unchanged.Patch != "" || unchanged.TotalBytes != 0 || unchanged.Truncated {
		t.Fatalf("unexpected unchanged path diff: %+v", unchanged)
	}
	unchangedJSON, err := json.Marshal(unchanged)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unchangedJSON), `"files":[]`) {
		t.Fatalf("empty files must serialize as json array: %s", unchangedJSON)
	}

	// 超限截断保留完整字节数并保证 UTF-8 边界合法。
	truncated, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out, MaxBytes: 24})
	if err != nil {
		t.Fatal(err)
	}
	if !truncated.Truncated || truncated.TotalBytes != latest.TotalBytes || len(truncated.Patch) == 0 ||
		len(truncated.Patch) > 24 || !utf8.ValidString(truncated.Patch) || !strings.HasPrefix(latest.Patch, truncated.Patch) {
		t.Fatalf("unexpected truncated diff: truncated=%v total=%d len=%d patch=%q",
			truncated.Truncated, truncated.TotalBytes, len(truncated.Patch), truncated.Patch)
	}

	// 只读保证：run.json 字节未被修改。
	runJSONAfter, err := os.ReadFile(filepath.Join(out, "run.json"))
	if err != nil || string(runJSONAfter) != string(runJSONBefore) {
		t.Fatalf("ReadCandidateDiff must not modify run.json: err=%v", err)
	}

	// 30 秒只读超时保护与取消路径分类。
	originalTimeout := svc.diffTimeout
	svc.diffTimeout = time.Nanosecond
	_, err = svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out})
	svc.diffTimeout = originalTimeout
	var appErrObj *AppError
	if !errors.As(err, &appErrObj) || appErrObj.Code != "timeout" || appErrObj.SuggestedAction != ActionInspectLogs {
		t.Fatalf("expected timeout error with suggested action, got %+v (%v)", appErrObj, err)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	_, err = svc.ReadCandidateDiff(cancelCtx, DiffRequest{RunDir: out})
	appErrObj = nil
	if !errors.As(err, &appErrObj) || appErrObj.Code != "cancelled" || appErrObj.SuggestedAction != ActionNone {
		t.Fatalf("expected cancelled error, got %+v (%v)", appErrObj, err)
	}
}

func TestReadCandidateDiffValidationErrors(t *testing.T) {
	svc, out, _ := newLockTestRun(t)
	ctx := t.Context()
	view, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	base := view.BaseSHA

	cases := []struct {
		name       string
		req        DiffRequest
		wantCode   string
		wantAction SuggestedAction
		wantRetry  bool
	}{
		{"attempt-and-candidate", DiffRequest{RunDir: out, Attempt: 1, Candidate: base}, "input", ActionFixInput, false},
		{"negative-attempt", DiffRequest{RunDir: out, Attempt: -1}, "input", ActionFixInput, false},
		{"unrecorded-attempt", DiffRequest{RunDir: out, Attempt: 1}, "input", ActionFixInput, false},
		{"invalid-against", DiffRequest{RunDir: out, Against: "head"}, "input", ActionFixInput, false},
		{"unregistered-sha", DiffRequest{RunDir: out, Candidate: base}, "stale_candidate", ActionRefresh, true},
		{"malformed-sha", DiffRequest{RunDir: out, Candidate: "not-a-commit"}, "input", ActionFixInput, false},
		{"uppercase-sha", DiffRequest{RunDir: out, Candidate: strings.ToUpper(base)}, "input", ActionFixInput, false},
		{"padded-sha", DiffRequest{RunDir: out, Candidate: " " + base}, "input", ActionFixInput, false},
		{"invalid-path-traversal", DiffRequest{RunDir: out, Path: "../p.go"}, "input", ActionFixInput, false},
		{"invalid-path-absolute", DiffRequest{RunDir: out, Path: "/etc/passwd"}, "input", ActionFixInput, false},
		{"negative-max-bytes", DiffRequest{RunDir: out, MaxBytes: -1}, "input", ActionFixInput, false},
		{"missing-run-dir", DiffRequest{RunDir: ""}, "input", ActionFixInput, false},
	}
	for _, tc := range cases {
		_, err := svc.ReadCandidateDiff(ctx, tc.req)
		var appErrObj *AppError
		if !errors.As(err, &appErrObj) || appErrObj.Code != tc.wantCode || appErrObj.SuggestedAction != tc.wantAction || appErrObj.Retryable != tc.wantRetry {
			t.Fatalf("%s: unexpected error %+v (%v)", tc.name, appErrObj, err)
		}
	}

	// 尚未登记任何候选时默认最新轮次返回 input 错误。
	_, err = svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out})
	var appErrObj *AppError
	if !errors.As(err, &appErrObj) || appErrObj.Code != "input" || appErrObj.SuggestedAction != ActionFixInput {
		t.Fatalf("empty run default diff must fail with input, got %+v (%v)", appErrObj, err)
	}

	// v1 模拟记录不支持候选 Diff。
	simDir := t.TempDir()
	simRun := workflow.Run{
		SchemaVersion: 1,
		Mode:          "simulation",
		Stage:         workflow.Intake,
		Brief:         "brief",
		Acceptance:    "acceptance",
		Events:        []workflow.Event{},
	}
	simBytes, err := json.MarshalIndent(simRun, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(simDir, "run.json"), simBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: simDir})
	appErrObj = nil
	if !errors.As(err, &appErrObj) || appErrObj.Code != "input" || appErrObj.SuggestedAction != ActionFixInput {
		t.Fatalf("simulation run must fail with input, got %+v (%v)", appErrObj, err)
	}
}

func TestReadCandidateDiffMissingRepoKeepsInspectAndLogs(t *testing.T) {
	svc, out := newLogTestRun(t)
	ctx := t.Context()
	before, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	repo := before.Repo
	if repo == "" {
		t.Fatal("expected recorded source repo path")
	}
	moved := repo + "-moved"
	if err := os.Rename(repo, moved); err != nil {
		t.Fatalf("failed to move source repo: %v", err)
	}
	t.Cleanup(func() { _ = os.Rename(moved, repo) })

	_, err = svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out})
	var appErrObj *AppError
	if !errors.As(err, &appErrObj) || appErrObj.Code != "git" || appErrObj.SuggestedAction != ActionRefresh || appErrObj.Retryable {
		t.Fatalf("expected git error with suggested action, got %+v (%v)", appErrObj, err)
	}

	after, err := svc.Inspect(out)
	if err != nil {
		t.Fatalf("Inspect must stay available when source repo is missing: %v", err)
	}
	if after.Stage != before.Stage || after.Candidate != before.Candidate || len(after.Attempts) != len(before.Attempts) {
		t.Fatalf("Inspect changed after repo removal: before=%+v after=%+v", before, after)
	}
	chunk, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "stdout"})
	if err != nil || chunk.Total == 0 || chunk.Content == "" || !chunk.EOF {
		t.Fatalf("ReadLog must stay available when source repo is missing: chunk=%+v err=%v", chunk, err)
	}
}

func TestReadCandidateDiffTrialV2ReadOnly(t *testing.T) {
	repo, out, task := makeRepoFixture(t, false)
	ctx := t.Context()

	specBytes, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	specPath := filepath.Join(t.TempDir(), "task.json")
	if err := os.WriteFile(specPath, specBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	run, err := trial.Run(ctx, trial.Options{
		Repo:    repo,
		Spec:    specPath,
		Confirm: trial.TaskDigest(specBytes),
		Out:     out,
	}, &stubBuilder{
		source: "codex",
		fn: func(_ context.Context, dir string, q workflow.Task, _ string) error {
			return os.WriteFile(filepath.Join(dir, q.EditPath), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if run.Stage != workflow.Complete || run.Candidate == "" {
		t.Fatalf("expected completed v2 trial run, got %+v", run)
	}

	svc := NewService(nil)
	view, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if view.SchemaVersion != 2 || view.Mode != "trial" || !view.ReadOnly || view.Repo == "" {
		t.Fatalf("unexpected v2 inspect view: %+v", view)
	}
	diff, err := svc.ReadCandidateDiff(ctx, DiffRequest{RunDir: out})
	if err != nil {
		t.Fatal(err)
	}
	if diff.Attempt != 1 || diff.Against != "base" || diff.FromSHA != task.BaseSHA || diff.ToSHA != run.Candidate {
		t.Fatalf("unexpected v2 diff header: %+v", diff)
	}
	if len(diff.Files) != 1 || diff.Files[0].Path != "p.go" || diff.Files[0].Status != "M" ||
		!strings.Contains(diff.Patch, "+func F() int { return 2 }") {
		t.Fatalf("unexpected v2 diff content: %+v\n%s", diff.Files, diff.Patch)
	}
}
