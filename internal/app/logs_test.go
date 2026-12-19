package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func newLogTestRun(t *testing.T) (*Service, string) {
	t.Helper()
	repo, out, task := makeRepoFixture(t)
	task.Roles.Reviewer = ""
	ctx := context.Background()
	round := 0
	svc := newV4Service(scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
		if req.Role == workflow.RolePlanner {
			return executor.InvokeResult{Text: "# Plan\nEdit p.go."}, nil
		}
		round++
		if round == 1 {
			return executor.InvokeResult{Text: "round 1"}, os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\nfunc F() int { return 1 }\n"), 0o600)
		}
		return executor.InvokeResult{Text: "round 2"}, os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
	}})
	if _, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: out, Task: &task}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunPlan(ctx, PlanRequest{RunDir: out}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmPlan(ctx, ConfirmPlanRequest{RunDir: out}); err != nil {
		t.Fatal(err)
	}
	// 第 1 轮：返回 1 验收失败；第 2 轮：返回 2 通过。
	if _, err := svc.ExecuteStep(ctx, StepRequest{RunDir: out}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ExecuteStep(ctx, StepRequest{RunDir: out}, nil); err != nil {
		t.Fatal(err)
	}
	return svc, out
}

func TestReadLogStreamsTailAndBounds(t *testing.T) {
	svc, out := newLogTestRun(t)

	diagPath := filepath.Join(out, "opencode-acp-2.local.log")
	diagPayload := strings.Repeat("D", 80*1024-16) + "END-DIAG-MARKER!"
	if err := os.WriteFile(diagPath, []byte(diagPayload), 0o600); err != nil {
		t.Fatal(err)
	}

	stdoutChunk, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "stdout"})
	if err != nil {
		t.Fatalf("read stdout failed: %v", err)
	}
	if stdoutChunk.Path != filepath.Join(out, "attempts", "2", "stdout.log") || stdoutChunk.Total == 0 ||
		stdoutChunk.Offset != 0 || !stdoutChunk.EOF || stdoutChunk.Content == "" || stdoutChunk.Next != stdoutChunk.Total {
		t.Fatalf("unexpected stdout chunk: %+v", stdoutChunk)
	}

	stderrChunk, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "stderr"})
	if err != nil {
		t.Fatalf("read stderr failed: %v", err)
	}
	if stderrChunk.Path != filepath.Join(out, "attempts", "2", "stderr.log") || !stderrChunk.EOF {
		t.Fatalf("unexpected stderr chunk: %+v", stderrChunk)
	}

	first, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "diagnostic"})
	if err != nil {
		t.Fatalf("read diagnostic failed: %v", err)
	}
	if first.Path != diagPath || first.Total != int64(len(diagPayload)) || first.Offset != 0 ||
		first.Next != MaxLogChunkBytes || first.EOF || len(first.Content) != MaxLogChunkBytes {
		t.Fatalf("expected 64 KiB capped first diagnostic chunk, got %+v", first)
	}

	second, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "diagnostic", Offset: first.Next})
	if err != nil {
		t.Fatalf("read diagnostic second chunk failed: %v", err)
	}
	if second.Offset != MaxLogChunkBytes || len(second.Content) != 16*1024 || !second.EOF || !strings.HasSuffix(second.Content, "END-DIAG-MARKER!") {
		t.Fatalf("unexpected second diagnostic chunk: offset=%d len=%d eof=%v", second.Offset, len(second.Content), second.EOF)
	}

	tail, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "diagnostic", Tail: 16})
	if err != nil {
		t.Fatalf("tail diagnostic failed: %v", err)
	}
	if tail.Content != "END-DIAG-MARKER!" || !tail.EOF {
		t.Fatalf("unexpected tail chunk: %+v", tail)
	}

	latest, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 0, Stream: "diagnostic"})
	if err != nil || latest.Path != diagPath {
		t.Fatalf("Attempt=0 must resolve to latest attempt: %+v err=%v", latest, err)
	}

	for name, req := range map[string]LogRequest{
		"offset-and-tail":  {RunDir: out, Attempt: 2, Stream: "stdout", Offset: 1, Tail: 1},
		"negative-offset":  {RunDir: out, Attempt: 2, Stream: "stdout", Offset: -1},
		"negative-tail":    {RunDir: out, Attempt: 2, Stream: "stdout", Tail: -1},
		"negative-attempt": {RunDir: out, Attempt: -1, Stream: "stdout"},
		"unrecorded-third": {RunDir: out, Attempt: 3, Stream: "stdout"},
		"stream-traversal": {RunDir: out, Attempt: 2, Stream: "../task.json"},
		"unknown-stream":   {RunDir: out, Attempt: 2, Stream: "other"},
	} {
		_, err := svc.ReadLog(req)
		var appErrObj *AppError
		if !errors.As(err, &appErrObj) || appErrObj.Code != "input" {
			t.Fatalf("%s: expected input error, got %+v (%v)", name, appErrObj, err)
		}
	}

	// 空运行无法解析 Attempt=0 与 Attempt=1。
	repo, emptyOut, emptyTask := makeRepoFixture(t)
	emptySvc := NewService()
	if _, err := emptySvc.Init(context.Background(), InitRequest{Repo: repo, OutDir: emptyOut, Task: &emptyTask}); err != nil {
		t.Fatal(err)
	}
	for _, attempt := range []int{0, 1} {
		var appErrObj *AppError
		if _, err := emptySvc.ReadLog(LogRequest{RunDir: emptyOut, Attempt: attempt, Stream: "stdout"}); !errors.As(err, &appErrObj) || appErrObj.Code != "input" {
			t.Fatalf("empty run attempt=%d: expected input error, got %+v (%v)", attempt, appErrObj, err)
		}
	}

	// 符号链接或目录日志必须被拒绝。
	outside := filepath.Join(t.TempDir(), "outside.log")
	if err := os.WriteFile(outside, []byte("SECRET-OUTSIDE-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(diagPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, diagPath); err != nil {
		if mkErr := os.Mkdir(diagPath, 0o700); mkErr != nil {
			t.Fatalf("create symlink failed (%v) and fallback dir failed: %v", err, mkErr)
		}
	}
	chunk, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "diagnostic"})
	var appErrObj *AppError
	if err == nil || !errors.As(err, &appErrObj) || appErrObj.Code != "evidence" || strings.Contains(chunk.Content, "SECRET-OUTSIDE-CONTENT") {
		t.Fatalf("expected evidence error without leak, got chunk=%+v err=%v", chunk, err)
	}
}

func TestReadPlanArtifactBoundsAndSymlink(t *testing.T) {
	svc, out := newLogTestRun(t)

	rev1, err := svc.ReadPlanArtifact(out, 1)
	if err != nil {
		t.Fatalf("ReadPlanArtifact(1) failed: %v", err)
	}
	if !rev1.EOF || !strings.Contains(rev1.Content, "# Plan") || rev1.Path != filepath.Join(out, "plan", "rev-1.md") {
		t.Fatalf("unexpected rev-1 chunk: %+v", rev1)
	}

	latest, err := svc.ReadPlanArtifact(out, 0)
	if err != nil || latest.Content != rev1.Content || latest.Path != rev1.Path {
		t.Fatalf("ReadPlanArtifact(0) must resolve latest revision: %+v err=%v", latest, err)
	}

	for _, rev := range []int{-1, 99} {
		var ae *AppError
		if _, err := svc.ReadPlanArtifact(out, rev); !errors.As(err, &ae) || ae.Code != "input" {
			t.Fatalf("revision=%d: expected input error, got %+v (%v)", rev, ae, err)
		}
	}

	// 空运行没有任何方案修订时，revision=0 与 revision=1 均返回 input 错误。
	repo, emptyOut, emptyTask := makeRepoFixture(t)
	emptySvc := NewService()
	if _, err := emptySvc.Init(context.Background(), InitRequest{Repo: repo, OutDir: emptyOut, Task: &emptyTask}); err != nil {
		t.Fatal(err)
	}
	for _, rev := range []int{0, 1} {
		var ae *AppError
		if _, err := emptySvc.ReadPlanArtifact(emptyOut, rev); !errors.As(err, &ae) || ae.Code != "input" {
			t.Fatalf("empty run revision=%d: expected input error, got %+v (%v)", rev, ae, err)
		}
	}

	// 符号链接或目录替换方案文件必须被拒绝且不泄漏外部内容。
	outside := filepath.Join(t.TempDir(), "outside-plan.md")
	if err := os.WriteFile(outside, []byte("SECRET-PLAN-OUTSIDE"), 0o600); err != nil {
		t.Fatal(err)
	}
	planFile := filepath.Join(out, "plan", "rev-1.md")
	if err := os.Remove(planFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, planFile); err != nil {
		if mkErr := os.Mkdir(planFile, 0o700); mkErr != nil {
			t.Fatalf("create symlink failed (%v) and fallback dir failed: %v", err, mkErr)
		}
	}
	chunk, err := svc.ReadPlanArtifact(out, 1)
	var ae *AppError
	if err == nil || !errors.As(err, &ae) || ae.Code != "evidence" || strings.Contains(chunk.Content, "SECRET-PLAN-OUTSIDE") {
		t.Fatalf("expected evidence error without leak, got chunk=%+v err=%v", chunk, err)
	}
}
