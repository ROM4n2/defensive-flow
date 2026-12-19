package executor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

// CLITemplate 是通用无头 CLI 适配驱动：通过 stdin 传递单角色 Prompt，读取 stdout 作为文本结果。
type CLITemplate struct {
	runner proc.Runner
}

// NewCLITemplate 创建通用 CLI 模板适配器。
func NewCLITemplate(runner proc.Runner) *CLITemplate {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &CLITemplate{runner: runner}
}

func (c *CLITemplate) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	bin, err := resolveCommandPath(req.Profile.Command)
	if err != nil {
		return InvokeResult{}, fmt.Errorf("cli-template resolve %s: %w", req.Profile.Command, err)
	}
	args := slices.Clone(req.Profile.Args)
	var outBuf bytes.Buffer
	var stdout io.Writer = &outBuf
	if req.DiagnosticLog != nil {
		stdout = io.MultiWriter(&outBuf, req.DiagnosticLog)
	}
	ceiling := req.CeilingTimeout
	if ceiling <= 0 {
		ceiling = defaultExecutorCeiling
	}
	res, err := c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           args,
		Dir:            req.WorkDir,
		Env:            mergeProfileEnv(req.Profile.Env),
		Stdin:          strings.NewReader(req.Prompt),
		Stdout:         stdout,
		Stderr:         req.DiagnosticLog,
		IdleTimeout:    req.IdleTimeout,
		CeilingTimeout: ceiling,
		GracePeriod:    2 * time.Second,
	})
	invokeRes := InvokeResult{Text: outBuf.String()}
	if err != nil {
		if res.Fault == proc.FaultCancelled || res.Fault == proc.FaultIdleTimeout || res.Fault == proc.FaultCeilingTimeout {
			return invokeRes, err
		}
		return invokeRes, fmt.Errorf("cli-template %s: %w", req.Profile.ID, err)
	}
	if res.ExitCode != 0 {
		return invokeRes, fmt.Errorf("cli-template %s: exit %d", req.Profile.ID, res.ExitCode)
	}
	return invokeRes, nil
}
