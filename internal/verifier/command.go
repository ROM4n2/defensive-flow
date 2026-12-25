package verifier

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// CommandVerifier 在独立分离 Worktree 中执行 Task.Verify.Command 显式 argv（无暗箱 shell 拼接）。
type CommandVerifier struct {
	runner         proc.Runner
	idleTimeout    time.Duration
	ceilingTimeout time.Duration
}

// NewCommandVerifier 使用默认空闲/绝对上限创建 CommandVerifier。
func NewCommandVerifier(runner proc.Runner) *CommandVerifier {
	return NewCommandVerifierWithTimeouts(runner, DefaultIdleTimeout, DefaultCeilingTimeout)
}

// NewCommandVerifierWithTimeouts 创建指定空闲超时与绝对上限的 CommandVerifier。
func NewCommandVerifierWithTimeouts(runner proc.Runner, idle, ceiling time.Duration) *CommandVerifier {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &CommandVerifier{
		runner:         runner,
		idleTimeout:    idle,
		ceilingTimeout: ceiling,
	}
}

func (*CommandVerifier) Name() string { return "command" }

func (v *CommandVerifier) runCommand(ctx context.Context, dir string, argv []string, stdout, stderr *os.File) (*int, string, error) {
	bin := argv[0]
	if resolved, err := proc.CachedLookPath(bin); err == nil {
		bin = resolved
	}
	res, err := v.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           argv[1:],
		Dir:            dir,
		Env:            proc.StripCredentialEnv(os.Environ(), nil),
		Stdout:         stdout,
		Stderr:         stderr,
		IdleTimeout:    v.idleTimeout,
		CeilingTimeout: v.ceilingTimeout,
	})
	switch res.Fault {
	case proc.FaultCancelled:
		if err == nil {
			err = context.Canceled
		}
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
	return &code, "", nil
}

func (v *CommandVerifier) Verify(ctx context.Context, req Request) (Outcome, error) {
	argv := slices.Clone(req.Task.Verify.Command)
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return Outcome{}, errors.New("verifier: empty verify.command")
	}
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
		Kind:        workflow.VerifyKindCommand,
		Argv:        argv,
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
	r.Code, r.Fault, cancelErr = v.runCommand(ctx, req.WorktreeDir, argv, stdout, stderr)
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
