package executor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// Codex 是角色感知的无状态 Codex CLI 适配器，支持 Planner/Builder/Reviewer。
type Codex struct {
	runner proc.Runner
}

// NewCodex 创建基于指定 proc.Runner 的 Codex 适配器。
func NewCodex(runner proc.Runner) *Codex {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &Codex{runner: runner}
}

func codexBinary(cmd string) (string, error) {
	if cmd != "" && cmd != "codex" {
		return resolveCommandPath(cmd)
	}
	name := "codex"
	if runtime.GOOS == "windows" {
		name = "codex.exe"
	}
	if p, err := proc.CachedLookPath(name); err == nil {
		return p, nil
	}
	return proc.CachedLookPath("codex")
}

func (c *Codex) resolveBinary(cmd string) (string, error) {
	return codexBinary(cmd)
}

func (c *Codex) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	bin, err := c.resolveBinary(req.Profile.Command)
	if err != nil {
		return InvokeResult{}, err
	}
	ceiling := req.CeilingTimeout
	if ceiling <= 0 {
		ceiling = defaultExecutorCeiling
	}

	var versionOut bytes.Buffer
	res, err := c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           []string{"--version"},
		Dir:            req.WorkDir,
		Env:            mergeProfileEnv(req.Profile.Env),
		Stdout:         &versionOut,
		CeilingTimeout: ceiling,
		GracePeriod:    2 * time.Second,
	})
	if err != nil || res.ExitCode != 0 {
		return InvokeResult{}, fmtExecErr("codex version", res, err)
	}
	version := strings.TrimSpace(versionOut.String())
	if !strings.HasPrefix(version, "codex-cli ") || len(version) > 120 || strings.ContainsAny(version, "\r\n") {
		return InvokeResult{}, fmt.Errorf("unexpected codex version: %q", version)
	}
	out := InvokeResult{Version: version}

	if res, err = c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           []string{"login", "status"},
		Dir:            req.WorkDir,
		Env:            mergeProfileEnv(req.Profile.Env),
		CeilingTimeout: ceiling,
		GracePeriod:    2 * time.Second,
	}); err != nil || res.ExitCode != 0 {
		return out, fmtExecErr("codex login status", res, err)
	}

	args := codexRoleArgs(req)
	var (
		outBuf bytes.Buffer
		stdout io.Writer = &outBuf
		sw     *lineStreamWriter
	)
	if req.OnEvent != nil {
		sw = newCodexStreamWriter(req)
		stdout = sw
	} else if req.DiagnosticLog != nil {
		stdout = io.MultiWriter(&outBuf, req.DiagnosticLog)
	}
	var stdin io.Reader
	if args[len(args)-1] == "-" {
		stdin = strings.NewReader(req.Prompt)
	}
	res, err = c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           args,
		Dir:            req.WorkDir,
		Env:            mergeProfileEnv(req.Profile.Env),
		Stdin:          stdin,
		Stdout:         stdout,
		Stderr:         req.DiagnosticLog,
		IdleTimeout:    req.IdleTimeout,
		CeilingTimeout: ceiling,
		GracePeriod:    2 * time.Second,
	})
	if sw != nil {
		sw.Flush()
		out.Text = sw.Text()
	} else {
		out.Text = outBuf.String()
	}
	if err != nil {
		if res.Fault == proc.FaultCancelled || res.Fault == proc.FaultIdleTimeout || res.Fault == proc.FaultCeilingTimeout {
			return out, err
		}
		return out, fmt.Errorf("codex exec: %w", err)
	}
	return out, nil
}

func codexRoleArgs(req InvokeRequest) []string {
	// codex exec review 在有自定义 prompt 时与 --commit/--base 存在参数互斥，
	// 因此仅在无自定义结构化 prompt 且指定 CandidateSHA 时走 review 子命令，
	// 其余审查与规划均使用严格只读沙箱 exec --sandbox read-only。
	if req.Role == workflow.RoleReviewer && req.CandidateSHA != "" && strings.TrimSpace(req.Prompt) == "" {
		args := []string{"exec", "review", "--ephemeral", "--commit", req.CandidateSHA}
		if req.Profile.Model != "" {
			args = append(args, "-m", req.Profile.Model)
		}
		return args
	}
	sandbox := "read-only"
	if req.effectivePermission() == PermWorktreeWrite {
		sandbox = "workspace-write"
	}
	args := []string{"exec", "--ephemeral", "--sandbox", sandbox, "-C", req.WorkDir}
	if req.OnEvent != nil {
		args = append(args, "--json")
	}
	if req.Profile.Model != "" {
		args = append(args, "-m", req.Profile.Model)
	}
	return append(args, "-")
}
