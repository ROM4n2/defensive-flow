package verifier

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// DefaultIdleTimeout 是 go test 验收器默认无输出空闲超时。
	DefaultIdleTimeout = 60 * time.Second
	// DefaultCeilingTimeout 是 go test 验收器默认绝对运行时上限。
	DefaultCeilingTimeout = 120 * time.Second
)

// GoTestVerifier 基于 proc.Runner 与 internal/evidence 实现 Go 测试独立验收器。
type GoTestVerifier struct {
	runner         proc.Runner
	idleTimeout    time.Duration
	ceilingTimeout time.Duration
}

// NewGoTestVerifier 使用默认空闲/绝对上限创建 GoTestVerifier。
func NewGoTestVerifier(runner proc.Runner) *GoTestVerifier {
	return NewGoTestVerifierWithTimeouts(runner, DefaultIdleTimeout, DefaultCeilingTimeout)
}

// NewGoTestVerifierWithTimeouts 创建指定空闲超时与绝对上限的 GoTestVerifier。
func NewGoTestVerifierWithTimeouts(runner proc.Runner, idle, ceiling time.Duration) *GoTestVerifier {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &GoTestVerifier{
		runner:         runner,
		idleTimeout:    idle,
		ceilingTimeout: ceiling,
	}
}

func (*GoTestVerifier) Name() string { return "gotest" }

func (v *GoTestVerifier) runTests(ctx context.Context, dir string, stdout, stderr *os.File) (*int, string, error) {
	argv := evidence.GoTestArgv()
	bin := argv[0]
	if resolved, err := proc.CachedLookPath(bin); err == nil {
		bin = resolved
	}
	env := append(proc.StripCredentialEnv(os.Environ(), nil),
		"GOWORK=off",
		"GOFLAGS=",
		"GOENV=off",
		"GOTOOLCHAIN=local",
		"GOPROXY=off",
	)
	res, err := v.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           argv[1:],
		Dir:            dir,
		Env:            env,
		Stdout:         stdout,
		Stderr:         stderr,
		IdleTimeout:    v.idleTimeout,
		CeilingTimeout: v.ceilingTimeout,
	})
	switch res.Fault {
	case proc.FaultCancelled:
		return nil, "cancelled", err
	case proc.FaultIdleTimeout:
		return nil, "idle_timeout", nil
	case proc.FaultCeilingTimeout:
		return nil, "ceiling_timeout", nil
	case proc.FaultProcess:
		return nil, "process", nil
	}
	if !res.Exited {
		return nil, "process", nil
	}
	code := res.ExitCode
	if err != nil && code != 1 {
		return &code, "process", nil
	}
	return &code, "", nil
}

func (v *GoTestVerifier) Verify(ctx context.Context, req Request) (Outcome, error) {
	if req.CheckClean != nil {
		if err := req.CheckClean(ctx, req.WorktreeDir, req.Key.Candidate); err != nil {
			return Outcome{}, fmt.Errorf("verifier: worktree dirty before verification: %w", err)
		}
	}
	relPath := fmt.Sprintf("attempts/%d/result.json", req.Key.Attempt)
	dir := filepath.Dir(filepath.Join(req.OutDir, relPath))
	if err := os.MkdirAll(filepath.Join(req.OutDir, "attempts"), 0o700); err != nil {
		return Outcome{}, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return Outcome{}, err
	}

	r := evidence.Result{
		Key:         req.Key,
		Kind:        workflow.VerifyKindGoTest,
		Package:     req.Task.Verify.Package,
		Test:        req.Task.Verify.Test,
		Argv:        evidence.GoTestArgv(),
		Tree:        filepath.Base(req.WorktreeDir),
		Before:      req.Key.Candidate,
		CleanBefore: true,
		Stdout:      "stdout.log",
		Stderr:      "stderr.log",
	}

	stdout, err := evidence.CreateExclusive(filepath.Join(dir, r.Stdout))
	if err != nil {
		return Outcome{}, err
	}
	stderr, err := evidence.CreateExclusive(filepath.Join(dir, r.Stderr))
	if err != nil {
		return Outcome{}, errors.Join(err, stdout.Close())
	}

	r.Start = time.Now().UTC()
	var cancelErr error
	r.Code, r.Fault, cancelErr = v.runTests(ctx, req.WorktreeDir, stdout, stderr)
	r.End = time.Now().UTC()
	if syncErr := errors.Join(stdout.Sync(), stderr.Sync(), stdout.Close(), stderr.Close()); syncErr != nil {
		return Outcome{}, errors.Join(syncErr, cancelErr)
	}
	if cancelErr != nil {
		return Outcome{}, cancelErr
	}

	if req.CheckClean != nil && req.CheckClean(ctx, req.WorktreeDir, req.Key.Candidate) == nil {
		r.After = req.Key.Candidate
		r.CleanAfter = true
	} else {
		r.CleanAfter = false
		if r.Fault == "" {
			r.Fault = "drift"
		}
	}

	out, err := evidence.ReadRegular(dir, r.Stdout)
	if err != nil {
		return Outcome{}, err
	}
	errout, err := evidence.ReadRegular(dir, r.Stderr)
	if err != nil {
		return Outcome{}, err
	}
	r.OutHash = evidence.Sum(out)
	r.ErrHash = evidence.Sum(errout)
	r.Assessment = r.Assess(out)
	if err := evidence.WriteCanonicalJSON(filepath.Join(dir, "result.json"), r); err != nil {
		return Outcome{}, err
	}

	detail, hash, err := evidence.ReadResultDetailForVerify(req.OutDir, req.Key, req.Task.Verify)
	if err != nil {
		return Outcome{}, err
	}
	return Outcome{Report: detail.Report, ResultHash: hash}, nil
}
