package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

const defaultExecutorCeiling = 10 * time.Minute

// Claude 是角色感知的无状态 Claude Code CLI 适配器，支持 Planner/Builder/Reviewer。
type Claude struct {
	runner proc.Runner
}

// NewClaude 创建基于指定 proc.Runner 的 Claude 适配器。
func NewClaude(runner proc.Runner) *Claude {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &Claude{runner: runner}
}

func claudeBinary(cmd string) (string, error) {
	if cmd != "" && cmd != "claude" {
		return resolveCommandPath(cmd)
	}
	if runtime.GOOS != "windows" {
		return proc.CachedLookPath("claude")
	}
	path, err := proc.CachedLookPath("claude.exe")
	if err == nil {
		return path, nil
	}
	dir, derr := os.UserConfigDir()
	if derr != nil || !filepath.IsAbs(dir) {
		return "", err
	}
	return proc.CachedLookPath(filepath.Join(dir, "npm", "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe"))
}

func claudeRoleArgs(req InvokeRequest) []string {
	args := []string{
		"-p", "--no-session-persistence", "--strict-mcp-config", "--disable-slash-commands",
	}
	if req.effectivePermission() == PermWorktreeWrite {
		args = append(args, "--permission-mode", "acceptEdits", "--tools", "Read,Edit,Write,Grep,Glob")
	} else {
		args = append(args, "--permission-mode", "dontAsk", "--tools", "Read,Grep,Glob")
	}
	if req.Profile.Model != "" {
		args = append(args, "--model", req.Profile.Model)
	}
	if req.OnEvent != nil {
		args = append(args, "--output-format", "stream-json", "--verbose")
	}
	return args
}

func (c *Claude) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	bin, err := claudeBinary(req.Profile.Command)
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
		return InvokeResult{}, fmtExecErr("claude version", res, err)
	}
	version := strings.TrimSpace(versionOut.String())
	if !strings.HasSuffix(version, " (Claude Code)") || len(version) > 120 || strings.ContainsAny(version, "\r\n") {
		return InvokeResult{}, fmt.Errorf("unexpected Claude Code version: %q", version)
	}
	out := InvokeResult{Version: version}

	var authOut bytes.Buffer
	res, err = c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           []string{"auth", "status"},
		Dir:            req.WorkDir,
		Env:            mergeProfileEnv(req.Profile.Env),
		Stdout:         &authOut,
		CeilingTimeout: ceiling,
		GracePeriod:    2 * time.Second,
	})
	if err != nil || res.ExitCode != 0 {
		return out, fmtExecErr("claude auth status", res, err)
	}
	var auth struct {
		LoggedIn bool `json:"loggedIn"`
	}
	if json.Unmarshal(authOut.Bytes(), &auth) != nil || !auth.LoggedIn {
		return out, fmt.Errorf("claude auth: not logged in or invalid status")
	}

	var (
		outBuf bytes.Buffer
		stdout io.Writer = &outBuf
		sw     *lineStreamWriter
	)
	if req.OnEvent != nil {
		sw = newClaudeStreamWriter(req)
		stdout = sw
	} else if req.DiagnosticLog != nil {
		stdout = io.MultiWriter(&outBuf, req.DiagnosticLog)
	}
	res, err = c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           claudeRoleArgs(req),
		Dir:            req.WorkDir,
		Env:            mergeProfileEnv(req.Profile.Env),
		Stdin:          strings.NewReader(req.Prompt),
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
		return out, fmt.Errorf("claude invoke: %w", err)
	}
	return out, nil
}
