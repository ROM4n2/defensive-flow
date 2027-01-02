package executor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const cliProbeCacheTTL = 10 * time.Minute

type cachedProbe struct {
	version   string
	expiresAt time.Time
}

// Codex 是角色感知的 Codex CLI 适配器，支持 Planner/Builder/Reviewer、探测缓存与会话 resume。
type Codex struct {
	runner     proc.Runner
	probeMu    sync.Mutex
	probeCache map[string]cachedProbe
}

// NewCodex 创建基于指定 proc.Runner 的 Codex 适配器。
func NewCodex(runner proc.Runner) *Codex {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &Codex{runner: runner, probeCache: make(map[string]cachedProbe)}
}

func (c *Codex) getCachedProbe(bin string) (string, bool) {
	c.probeMu.Lock()
	defer c.probeMu.Unlock()
	if c.probeCache == nil {
		return "", false
	}
	entry, ok := c.probeCache[bin]
	if !ok || time.Now().After(entry.expiresAt) {
		return "", false
	}
	return entry.version, true
}

func (c *Codex) setCachedProbe(bin, version string) {
	c.probeMu.Lock()
	defer c.probeMu.Unlock()
	if c.probeCache == nil {
		c.probeCache = make(map[string]cachedProbe)
	}
	c.probeCache[bin] = cachedProbe{version: version, expiresAt: time.Now().Add(cliProbeCacheTTL)}
}

func (c *Codex) invalidateProbe(bin string) {
	c.probeMu.Lock()
	defer c.probeMu.Unlock()
	delete(c.probeCache, bin)
}

func isValidCodexVersion(version string) bool {
	return strings.HasPrefix(version, "codex-cli ") && len(version) <= 120 && !strings.ContainsAny(version, "\r\n")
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

	var version string
	cached := false
	if req.PersistSession {
		version, cached = c.getCachedProbe(bin)
	}
	if !cached {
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
		version = strings.TrimSpace(versionOut.String())
		if !isValidCodexVersion(version) {
			return InvokeResult{}, fmt.Errorf("unexpected codex version: %q", version)
		}
		if res, err = c.runner.Run(ctx, proc.Spec{
			Path:           bin,
			Args:           []string{"login", "status"},
			Dir:            req.WorkDir,
			Env:            mergeProfileEnv(req.Profile.Env),
			CeilingTimeout: ceiling,
			GracePeriod:    2 * time.Second,
		}); err != nil || res.ExitCode != 0 {
			return InvokeResult{Version: version}, fmtExecErr("codex login status", res, err)
		}
		if req.PersistSession {
			c.setCachedProbe(bin, version)
		}
	}
	out := InvokeResult{Version: version}

	args := codexRoleArgs(req)
	var (
		outBuf bytes.Buffer
		stdout io.Writer = &outBuf
		sw     *lineStreamWriter
	)
	if req.OnEvent != nil || req.PersistSession {
		sw = newCodexStreamWriter(req)
		stdout = sw
	} else if req.DiagnosticLog != nil {
		stdout = io.MultiWriter(&outBuf, req.DiagnosticLog)
	}
	var stdin io.Reader
	if args[len(args)-1] == "-" {
		stdin = strings.NewReader(req.Prompt)
	}
	res, err := c.runner.Run(ctx, proc.Spec{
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
		out.SessionID = sw.SessionID()
	} else {
		out.Text = outBuf.String()
	}
	if err != nil {
		if res.Fault == proc.FaultCancelled || res.Fault == proc.FaultIdleTimeout || res.Fault == proc.FaultCeilingTimeout {
			return out, err
		}
		c.invalidateProbe(bin)
		return out, fmt.Errorf("codex exec: %w", err)
	}
	if sw != nil {
		if lastErr := sw.LastError(); lastErr != "" {
			c.invalidateProbe(bin)
			return out, fmt.Errorf("codex exec: %w: %s", ErrStreamReportedFailure, lastErr)
		}
	}
	if req.effectivePermission() == PermReadOnly {
		out.Containment = &RuntimeContainmentInfo{
			Mode:            "read-only",
			Sandbox:         "codex-read-only",
			ResumeSupported: true,
		}
	} else {
		out.Containment = &RuntimeContainmentInfo{
			Mode:            "worktree-write",
			Sandbox:         "codex-workspace-write",
			ResumeSupported: true,
		}
	}
	return out, nil
}

func codexRoleArgs(req InvokeRequest) []string {
	if req.PersistSession && strings.TrimSpace(req.SessionID) != "" {
		args := []string{"exec", "resume"}
		if req.OnEvent != nil || req.PersistSession {
			args = append(args, "--json")
		}
		if req.Profile.Model != "" {
			args = append(args, "-m", req.Profile.Model)
		}
		return append(args, strings.TrimSpace(req.SessionID), "-")
	}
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
	args := []string{"exec"}
	if !req.PersistSession {
		args = append(args, "--ephemeral")
	}
	args = append(args, "--sandbox", sandbox, "-C", req.WorkDir)
	if sandbox == "read-only" {
		args = append(args, "--no-subagents")
	}
	if req.OnEvent != nil || req.PersistSession {
		args = append(args, "--json")
	}
	if req.Profile.Model != "" {
		args = append(args, "-m", req.Profile.Model)
	}
	return append(args, "-")
}
