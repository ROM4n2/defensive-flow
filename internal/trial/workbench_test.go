package trial

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type loggedEdit struct {
	source string
	diag   io.Writer
	ver    string
	fn     func(context.Context, string, workflow.Task, string) error
}

func (l *loggedEdit) Source() string          { return l.source }
func (l *loggedEdit) setDiagnostic(w io.Writer) { l.diag = w }
func (l *loggedEdit) version() string { return l.ver }
func (l *loggedEdit) Edit(ctx context.Context, dir string, q workflow.Task, feedback string) error {
	if l.diag != nil {
		_, _ = l.diag.Write([]byte("builder started\n"))
	}
	return l.fn(ctx, dir, q, feedback)
}

func TestPrepareExistingOutAndOverlapRejection(t *testing.T) {
	repo, out, q := fixture(t)
	ctx := t.Context()

	// 预先在运行目录落盘 task.json。
	must(t, os.Mkdir(out, 0o700))
	taskBytes, err := json.MarshalIndent(q, "", "  ")
	must(t, err)
	put(t, out, "task.json", string(taskBytes))

	digest := TaskDigest(taskBytes)
	parsed, err := ParseTask(taskBytes, digest)
	must(t, err)
	if parsed != q {
		t.Fatalf("parsed task mismatch: %+v != %+v", parsed, q)
	}

	// 与源仓库重叠的输出路径必须被拒绝。
	if _, err := PrepareExistingOut(ctx, repo, repo, "wb-overlap", q); err == nil {
		t.Fatal("expected overlapping repo/out path to be rejected")
	}

	w, err := PrepareExistingOut(ctx, repo, out, "wb-exist-1", q)
	must(t, err)
	if w.Parent() != q.SeedSHA {
		t.Fatalf("expected parent %s, got %s", q.SeedSHA, w.Parent())
	}
	if _, err := os.Stat(filepath.Join(out, "workspace.local.json")); err != nil {
		t.Fatalf("expected workspace.local.json to be written: %v", err)
	}
	// 同一运行目录不能重复初始化工作树。
	if _, err := PrepareExistingOut(ctx, repo, out, "wb-exist-2", q); err == nil {
		t.Fatal("expected duplicate PrepareExistingOut to fail")
	}
}

func TestOpenWorkspaceRejectsDriftAndDirtyBuilder(t *testing.T) {
	repo, out, q := fixture(t)
	ctx := t.Context()
	must(t, os.Mkdir(out, 0o700))
	taskBytes, err := json.MarshalIndent(q, "", "  ")
	must(t, err)
	put(t, out, "task.json", string(taskBytes))

	w, err := PrepareExistingOut(ctx, repo, out, "wb-open-1", q)
	must(t, err)

	// 正常跨调用恢复。
	reopened, err := OpenWorkspace(ctx, out, q.SeedSHA, 1)
	must(t, err)
	if reopened.Parent() != q.SeedSHA || reopened.Builder != w.Builder {
		t.Fatalf("unexpected reopened workspace: %+v", reopened)
	}

	// Builder 工作树存在未提交脏文件时必须拒绝。
	put(t, w.Builder, "dirty.txt", "dirty")
	if _, err := OpenWorkspace(ctx, out, q.SeedSHA, 1); err == nil {
		t.Fatal("expected dirty builder worktree to be rejected")
	}
	must(t, os.Remove(filepath.Join(w.Builder, "dirty.txt")))

	// 源仓库发生漂移时必须拒绝。
	put(t, repo, "drift.txt", "drift")
	if _, err := OpenWorkspace(ctx, out, q.SeedSHA, 1); err == nil {
		t.Fatal("expected drifted source repo to be rejected")
	}
}

func TestExecuteAttemptTwoRoundsAndEvidenceDetail(t *testing.T) {
	repo, out, q := fixture(t)
	ctx := t.Context()
	must(t, os.Mkdir(out, 0o700))
	taskBytes, err := json.MarshalIndent(q, "", "  ")
	must(t, err)
	put(t, out, "task.json", string(taskBytes))
	digest := TaskDigest(taskBytes)

	w, err := PrepareExistingOut(ctx, repo, out, "wb-two-round", q)
	must(t, err)

	// 第 1 轮：执行 pre-seeded A（失败）。
	k1 := workflow.Key{RunID: w.RunID, SpecSHA256: digest, Attempt: 1, Candidate: q.SeedSHA}
	exec1, err := w.ExecuteAttempt(ctx, nil, k1, "seed", "")
	must(t, err)
	if exec1.Report.Outcome != "rejected" || exec1.Report.Reason != "test_failed" || exec1.Candidate != q.SeedSHA {
		t.Fatalf("unexpected round 1 execution: %+v", exec1)
	}
	fb, err := FailureSummary(out, exec1.Report)
	must(t, err)
	if !strings.Contains(fb, "TestF") {
		t.Fatalf("expected FailureSummary to mention TestF, got %q", fb)
	}

	// 跨调用通过 OpenWorkspace 续接第 2 轮，假 Builder 修复为 B。
	w2, err := OpenWorkspace(ctx, out, exec1.Candidate, 2)
	must(t, err)
	builder := &loggedEdit{
		source: "codex",
		ver:    "codex-cli 0.0.0-test",
		fn: func(_ context.Context, dir string, _ workflow.Task, gotFeedback string) error {
			if !strings.Contains(gotFeedback, "TestF") {
				t.Fatalf("expected feedback with TestF, got %q", gotFeedback)
			}
			put(t, dir, "p.go", fixed)
			return nil
		},
	}
	k2 := workflow.Key{RunID: w.RunID, SpecSHA256: digest, Attempt: 2}
	exec2, err := w2.ExecuteAttempt(ctx, builder, k2, "codex", fb)
	must(t, err)
	if exec2.Report.Outcome != "accepted" || exec2.Candidate == "" || exec2.Candidate == exec1.Candidate {
		t.Fatalf("unexpected round 2 execution: %+v", exec2)
	}

	// 核对第 1 轮与第 2 轮 EvidenceDetail。
	d1, h1, err := ReadEvidenceDetail(out, exec1.Key)
	must(t, err)
	if d1.Package != q.Package || d1.Test != q.Test || d1.ExitCode == nil || *d1.ExitCode != 1 || len(d1.Failures) == 0 || d1.StdoutBytes == 0 {
		t.Fatalf("unexpected round 1 detail: %+v", d1)
	}
	d2, h2, err := ReadEvidenceDetail(out, exec2.Key)
	must(t, err)
	if h2 == "" || h2 == h1 || d2.ExitCode == nil || *d2.ExitCode != 0 || len(d2.Failures) != 0 || d2.TargetStatus != "pass" {
		t.Fatalf("unexpected round 2 detail: %+v", d2)
	}

	// 篡改 result.json、stdout.log 或 stderr.log 后 ReadEvidenceDetail 必须失败。
	for _, target := range []string{"attempts/1/result.json", "attempts/1/stdout.log", "attempts/1/stderr.log"} {
		orig, err := os.ReadFile(filepath.Join(out, target))
		must(t, err)
		put(t, out, target, string(orig)+"\ntamper")
		if _, _, err := ReadEvidenceDetail(out, exec1.Key); err == nil {
			t.Fatalf("expected tampered %s to fail ReadEvidenceDetail", target)
		}
		must(t, os.WriteFile(filepath.Join(out, target), orig, 0o600))
	}
}

func TestExecuteAttemptCancelClosesLogAndRejectsPartial(t *testing.T) {
	repo, out, q := fixture(t)
	q.SeedSHA = ""
	must(t, os.Mkdir(out, 0o700))
	taskBytes, err := json.MarshalIndent(q, "", "  ")
	must(t, err)
	put(t, out, "task.json", string(taskBytes))
	digest := TaskDigest(taskBytes)

	w, err := PrepareExistingOut(t.Context(), repo, out, "wb-cancel", q)
	must(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	builder := &loggedEdit{
		source: "claude",
		fn: func(bctx context.Context, _ string, _ workflow.Task, _ string) error {
			cancel()
			<-bctx.Done()
			return bctx.Err()
		},
	}
	execRes, err := w.ExecuteAttempt(ctx, builder, workflow.Key{RunID: w.RunID, SpecSHA256: digest, Attempt: 1}, "claude", "")
	if !errors.Is(err, context.Canceled) || execRes.StopReason != "cancelled" {
		t.Fatalf("expected cancelled stop, got exec=%+v err=%v", execRes, err)
	}
	// 诊断日志必须已刷盘关闭（不再被测试进程占用，且包含已写内容）。
	if execRes.DiagnosticLog == "" {
		t.Fatal("expected diagnostic log path on cancelled attempt")
	}
	rawLog, readErr := os.ReadFile(execRes.DiagnosticLog)
	must(t, readErr)
	if !strings.Contains(string(rawLog), "builder started") {
		t.Fatalf("expected flushed diagnostic log, got %q", string(rawLog))
	}
	// Windows 下校验文件句柄已关闭：重命名或删除应立即成功。
	must(t, os.Remove(execRes.DiagnosticLog))

	// Verifier 执行期间取消同样不能返回 accepted/残缺通过。
	repo2, out2, q2 := fixture(t)
	must(t, os.Mkdir(out2, 0o700))
	tb2, err := json.MarshalIndent(q2, "", "  ")
	must(t, err)
	put(t, out2, "task.json", string(tb2))
	w2, err := PrepareExistingOut(t.Context(), repo2, out2, "wb-cancel-verify", q2)
	must(t, err)
	vctx, vcancel := context.WithCancel(t.Context())
	go func() {
		time.Sleep(50 * time.Millisecond)
		vcancel()
	}()
	execV, err := w2.ExecuteAttempt(vctx, nil, workflow.Key{RunID: w2.RunID, SpecSHA256: TaskDigest(tb2), Attempt: 1, Candidate: q2.SeedSHA}, "seed", "")
	if !errors.Is(err, context.Canceled) || execV.StopReason != "cancelled" || execV.Report.Outcome == "accepted" {
		t.Fatalf("expected cancelled verifier to reject partial evidence, got exec=%+v err=%v", execV, err)
	}
}

func TestInspectRepoHead(t *testing.T) {
	repo, _, q := fixture(t)
	ctx := t.Context()

	head, err := InspectRepoHead(ctx, repo)
	must(t, err)
	if !head.Clean || head.HeadSHA != q.BaseSHA || !slices.Equal(head.EditPaths, []string{"p.go"}) || !head.HasGoMod {
		t.Fatalf("unexpected clean repo head: %+v", head)
	}

	// 脏仓库清晰标记 Clean=false，仍只读返回当前 HEAD 与候选文件。
	put(t, repo, "untracked.txt", "dirty")
	dirtyHead, err := InspectRepoHead(ctx, repo)
	must(t, err)
	if dirtyHead.Clean || dirtyHead.HeadSHA != q.BaseSHA || !slices.Equal(dirtyHead.EditPaths, []string{"p.go"}) {
		t.Fatalf("unexpected dirty repo head: %+v", dirtyHead)
	}
}
