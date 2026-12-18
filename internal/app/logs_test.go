package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func newLogTestRun(t *testing.T) (*Service, string) {
	t.Helper()
	repo, out, task := makeRepoFixture(t, true)
	ctx := context.Background()
	svc := NewService(func(source string) (trial.Builder, error) {
		return &stubBuilder{
			source: source,
			fn: func(_ context.Context, dir string, q workflow.Task, _ string) error {
				return os.WriteFile(filepath.Join(dir, q.EditPath), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
			},
		}, nil
	})
	view, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: out, Builder: "claude", Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmTask(ctx, out, view.SpecSHA256); err != nil {
		t.Fatal(err)
	}
	// 第 1 轮：预置 seed A 失败；第 2 轮：claude 修复为 B 通过。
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

	// 诊断日志是本地运行时日志，不受证据哈希约束；写入 >64 KiB 以覆盖分块与 tail 上限。
	diagPath := filepath.Join(out, "claude-2.local.log")
	diagPayload := strings.Repeat("D", 80*1024-16) + "END-DIAG-MARKER!"
	if len(diagPayload) != 80*1024 {
		t.Fatalf("unexpected diag payload length: %d", len(diagPayload))
	}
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
		t.Fatalf("expected 64 KiB capped first diagnostic chunk, got path=%s offset=%d next=%d total=%d eof=%v len=%d",
			first.Path, first.Offset, first.Next, first.Total, first.EOF, len(first.Content))
	}

	second, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "diagnostic", Offset: first.Next})
	if err != nil {
		t.Fatalf("read diagnostic second chunk failed: %v", err)
	}
	if second.Offset != MaxLogChunkBytes || len(second.Content) != 16*1024 || !second.EOF || second.Next != first.Total ||
		!strings.HasSuffix(second.Content, "END-DIAG-MARKER!") {
		t.Fatalf("unexpected second diagnostic chunk: offset=%d next=%d eof=%v len=%d", second.Offset, second.Next, second.EOF, len(second.Content))
	}

	tail, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "diagnostic", Tail: 16})
	if err != nil {
		t.Fatalf("tail diagnostic failed: %v", err)
	}
	if tail.Offset != int64(len(diagPayload))-16 || tail.Content != "END-DIAG-MARKER!" || tail.Next != tail.Total || !tail.EOF {
		t.Fatalf("unexpected tail chunk: %+v", tail)
	}

	tailCapped, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "diagnostic", Tail: 100 * 1024})
	if err != nil {
		t.Fatalf("capped tail diagnostic failed: %v", err)
	}
	if tailCapped.Offset != int64(len(diagPayload))-MaxLogChunkBytes || len(tailCapped.Content) != MaxLogChunkBytes || !tailCapped.EOF {
		t.Fatalf("expected tail clamped to 64 KiB, got offset=%d len=%d eof=%v", tailCapped.Offset, len(tailCapped.Content), tailCapped.EOF)
	}

	// Attempt=0 取当前最新已记录轮次（第 2 轮）。
	latest, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 0, Stream: "diagnostic"})
	if err != nil {
		t.Fatalf("latest attempt diagnostic failed: %v", err)
	}
	if latest.Path != diagPath || latest.Total != int64(len(diagPayload)) {
		t.Fatalf("Attempt=0 must resolve to latest recorded attempt: %+v", latest)
	}

	// 第 1 轮来源是 seed，不存在诊断日志。
	if _, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 1, Stream: "diagnostic"}); err == nil {
		t.Fatal("expected diagnostic read for seed attempt to fail")
	}

	// 互斥参数、负偏移、未登记轮次与非法流名必须返回 input 错误。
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

	// 尚未记录任何轮次的运行无法解析 Attempt=0 与指定轮次。
	repo, emptyOut, emptyTask := makeRepoFixture(t, false)
	emptySvc := NewService(nil)
	if _, err := emptySvc.Init(context.Background(), InitRequest{Repo: repo, OutDir: emptyOut, Builder: "codex", Task: &emptyTask}); err != nil {
		t.Fatal(err)
	}
	for _, attempt := range []int{0, 1} {
		var appErrObj *AppError
		_, err := emptySvc.ReadLog(LogRequest{RunDir: emptyOut, Attempt: attempt, Stream: "stdout"})
		if !errors.As(err, &appErrObj) || appErrObj.Code != "input" {
			t.Fatalf("empty run attempt=%d: expected input error, got %+v (%v)", attempt, appErrObj, err)
		}
	}

	// 符号链接日志必须被拒绝，且不得泄漏链接目标内容。
	outside := filepath.Join(t.TempDir(), "outside.log")
	if err := os.WriteFile(outside, []byte("SECRET-OUTSIDE-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(diagPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, diagPath); err != nil {
		// 受限环境无法创建符号链接时，退化为验证非普通文件（目录）同样被拒绝。
		if mkErr := os.Mkdir(diagPath, 0o700); mkErr != nil {
			t.Fatalf("create symlink failed (%v) and fallback dir failed: %v", err, mkErr)
		}
	}
	chunk, err := svc.ReadLog(LogRequest{RunDir: out, Attempt: 2, Stream: "diagnostic"})
	if err == nil {
		t.Fatalf("symlink or non-regular diagnostic log must be rejected: %+v", chunk)
	}
	if strings.Contains(chunk.Content, "SECRET-OUTSIDE-CONTENT") {
		t.Fatalf("rejected read must not leak linked content: %+v", chunk)
	}
	var appErrObj *AppError
	if !errors.As(err, &appErrObj) || appErrObj.Code != "evidence" {
		t.Fatalf("expected evidence error for non-regular diagnostic log, got %+v (%v)", appErrObj, err)
	}
}
