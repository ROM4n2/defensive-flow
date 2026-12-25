package verifier

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// MaxCriterionLogBytes 限制单条 command 条件 stdout/stderr 日志各自捕获的最大字节数。
const MaxCriterionLogBytes = 64 * 1024

type boundedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	original := len(p)
	remaining := b.limit - b.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = b.buf.Write(p[:remaining])
			b.truncated = true
		} else {
			_, _ = b.buf.Write(p)
		}
	} else if original > 0 {
		b.truncated = true
	}
	return original, nil
}

// CommandChecker 在独立检出中执行显式 argv，并在前后校验工作树洁净度与有界日志。
type CommandChecker struct {
	runner         proc.Runner
	idleTimeout    time.Duration
	ceilingTimeout time.Duration
	maxLogBytes    int
}

// NewCommandChecker 使用默认空闲/绝对上限创建 CommandChecker。
func NewCommandChecker(runner proc.Runner) *CommandChecker {
	return NewCommandCheckerWithTimeouts(runner, DefaultIdleTimeout, DefaultCeilingTimeout)
}

// NewCommandCheckerWithTimeouts 创建指定空闲超时与绝对上限的 CommandChecker。
func NewCommandCheckerWithTimeouts(runner proc.Runner, idle, ceiling time.Duration) *CommandChecker {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	if idle <= 0 {
		idle = DefaultIdleTimeout
	}
	if ceiling <= 0 {
		ceiling = DefaultCeilingTimeout
	}
	return &CommandChecker{
		runner:         runner,
		idleTimeout:    idle,
		ceilingTimeout: ceiling,
		maxLogBytes:    MaxCriterionLogBytes,
	}
}

func (*CommandChecker) Kind() workflow.CriterionKind { return workflow.CriterionKindCommand }

func (c *CommandChecker) Check(ctx context.Context, criterion workflow.CriterionSpec, eval CriterionContext) (workflow.CriterionEvidence, error) {
	ev := baseCriterionEvidence(criterion, eval)
	argv := slices.Clone(criterion.Command)
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return ev, fmt.Errorf("criterion %q: empty command argv", criterion.ID)
	}
	if ctx.Err() != nil {
		ev.Status = workflow.CriterionStatusBlocked
		ev.Summary = "cancelled"
		return ev, nil
	}
	if eval.CheckClean != nil {
		if err := eval.CheckClean(ctx, eval.WorktreeDir, eval.CandidateSHA); err != nil {
			if ctx.Err() != nil {
				ev.Status = workflow.CriterionStatusBlocked
				ev.Summary = "cancelled"
				return ev, nil
			}
			ev.Status = workflow.CriterionStatusBlocked
			ev.Summary = "worktree dirty before verification: " + err.Error()
			return ev, nil
		}
	}
	stdout := &boundedBuffer{limit: c.maxLogBytes}
	stderr := &boundedBuffer{limit: c.maxLogBytes}
	bin := argv[0]
	if resolved, err := proc.CachedLookPath(bin); err == nil {
		bin = resolved
	}
	res, runErr := c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           argv[1:],
		Dir:            eval.WorktreeDir,
		Env:            proc.StripCredentialEnv(os.Environ(), nil),
		Stdout:         stdout,
		Stderr:         stderr,
		IdleTimeout:    c.idleTimeout,
		CeilingTimeout: c.ceilingTimeout,
	})
	var (
		status   workflow.CriterionStatus
		summary  string
		exitCode *int
	)
	switch res.Fault {
	case proc.FaultCancelled:
		status, summary = workflow.CriterionStatusBlocked, "cancelled"
	case proc.FaultIdleTimeout:
		status, summary = workflow.CriterionStatusBlocked, "idle_timeout"
	case proc.FaultCeilingTimeout:
		status, summary = workflow.CriterionStatusBlocked, "ceiling_timeout"
	case proc.FaultProcess:
		status, summary = workflow.CriterionStatusBlocked, "process"
	default:
		if !res.Exited {
			status, summary = workflow.CriterionStatusBlocked, "process"
		} else {
			code := res.ExitCode
			exitCode = &code
			if code == 0 {
				status, summary = workflow.CriterionStatusPassed, "exit 0"
			} else {
				status, summary = workflow.CriterionStatusFailed, fmt.Sprintf("exit %d", code)
			}
		}
	}
	if runErr != nil && res.Fault == proc.FaultProcess && summary == "process" {
		summary = "process: " + runErr.Error()
	}
	if status != workflow.CriterionStatusBlocked && eval.CheckClean != nil && ctx.Err() == nil {
		if err := eval.CheckClean(ctx, eval.WorktreeDir, eval.CandidateSHA); err != nil {
			status = workflow.CriterionStatusBlocked
			summary = "drift: " + err.Error()
		}
	}
	if stdout.truncated || stderr.truncated {
		summary += " (logs truncated)"
	}
	redactor := proc.DefaultEnvRedactor()
	summary = redactor.Redact(summary)
	rec := evidence.CommandEvidenceRecord{
		CriterionID:  criterion.ID,
		CandidateSHA: eval.CandidateSHA,
		SpecVersion:  eval.SpecVersion,
		SpecSHA256:   eval.SpecSHA256,
		Argv:         argv,
		Status:       status,
		ExitCode:     exitCode,
		Summary:      summary,
		CheckedAt:    ev.CheckedAt,
	}
	ref, err := evidence.SaveCommandEvidence(eval.Root, rec, redactor.RedactBytes(stdout.buf.Bytes()), redactor.RedactBytes(stderr.buf.Bytes()))
	if err != nil {
		return ev, err
	}
	ev.Status = status
	ev.Summary = summary
	ev.EvidenceRef = ref
	return ev, nil
}
