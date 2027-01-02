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
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

const defaultExecutorCeiling = 10 * time.Minute

// Claude 是角色感知的 Claude Code CLI 适配器，支持 Planner/Builder/Reviewer、探测缓存与会话 resume。
type Claude struct {
	runner     proc.Runner
	probeMu    sync.Mutex
	probeCache map[string]cachedProbe
}

// NewClaude 创建基于指定 proc.Runner 的 Claude 适配器。
func NewClaude(runner proc.Runner) *Claude {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &Claude{runner: runner, probeCache: make(map[string]cachedProbe)}
}

func (c *Claude) getCachedProbe(bin string) (string, bool) {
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

func (c *Claude) setCachedProbe(bin, version string) {
	c.probeMu.Lock()
	defer c.probeMu.Unlock()
	if c.probeCache == nil {
		c.probeCache = make(map[string]cachedProbe)
	}
	c.probeCache[bin] = cachedProbe{version: version, expiresAt: time.Now().Add(cliProbeCacheTTL)}
}

func (c *Claude) invalidateProbe(bin string) {
	c.probeMu.Lock()
	defer c.probeMu.Unlock()
	delete(c.probeCache, bin)
}

func isValidClaudeVersion(version string) bool {
	return strings.HasSuffix(version, " (Claude Code)") && len(version) <= 120 && !strings.ContainsAny(version, "\r\n")
}

func claudeBinary(cmd string) (string, error) {
	if cmd != "" && cmd != "claude" {
		return resolveCommandPath(cmd)
	}
	if runtime.GOOS != "windows" {
		return proc.CachedLookPath("claude")
	}
	if path, err := proc.CachedLookPath("claude.exe"); err == nil {
		return path, nil
	}
	path, err := proc.CachedLookPath("claude")
	if err == nil {
		return path, nil
	}
	var fallbacks []string
	if dir, derr := os.UserConfigDir(); derr == nil && filepath.IsAbs(dir) {
		fallbacks = append(fallbacks,
			filepath.Join(dir, "npm", "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe"),
			filepath.Join(dir, "npm", "claude.cmd"),
		)
	}
	if home, herr := os.UserHomeDir(); herr == nil && filepath.IsAbs(home) {
		fallbacks = append(fallbacks, filepath.Join(home, ".local", "bin", "claude.exe"))
	}
	for _, candidate := range fallbacks {
		if info, serr := os.Stat(candidate); serr == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", err
}

func claudeRoleArgs(req InvokeRequest) []string {
	args := []string{"-p"}
	if req.PersistSession {
		if strings.TrimSpace(req.SessionID) != "" {
			args = append(args, "--resume", strings.TrimSpace(req.SessionID))
		}
	} else {
		args = append(args, "--no-session-persistence")
	}
	args = append(args, "--strict-mcp-config", "--disable-slash-commands")
	if req.effectivePermission() == PermWorktreeWrite {
		args = append(args, "--permission-mode", "acceptEdits", "--tools", "Read,Edit,Write,Grep,Glob")
	} else {
		args = append(args, "--permission-mode", "dontAsk", "--tools", "Read,Grep,Glob")
	}
	if req.Profile.Model != "" {
		args = append(args, "--model", req.Profile.Model)
	}
	if req.OnEvent != nil || req.PersistSession {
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
			return InvokeResult{}, fmtExecErr("claude version", res, err)
		}
		version = strings.TrimSpace(versionOut.String())
		if !isValidClaudeVersion(version) {
			return InvokeResult{}, fmt.Errorf("unexpected Claude Code version: %q", version)
		}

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
			return InvokeResult{Version: version}, fmtExecErr("claude auth status", res, err)
		}
		var auth struct {
			LoggedIn bool `json:"loggedIn"`
		}
		if json.Unmarshal(authOut.Bytes(), &auth) != nil || !auth.LoggedIn {
			return InvokeResult{Version: version}, fmt.Errorf("claude auth: not logged in or invalid status")
		}
		if req.PersistSession {
			c.setCachedProbe(bin, version)
		}
	}
	out := InvokeResult{Version: version}

	var (
		outBuf bytes.Buffer
		stdout io.Writer = &outBuf
		sw     *lineStreamWriter
	)
	if req.OnEvent != nil || req.PersistSession {
		sw = newClaudeStreamWriter(req)
		stdout = sw
	} else if req.DiagnosticLog != nil {
		stdout = io.MultiWriter(&outBuf, req.DiagnosticLog)
	}
	res, err := c.runner.Run(ctx, proc.Spec{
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
		out.SessionID = sw.SessionID()
	} else {
		out.Text = outBuf.String()
	}
	if err != nil {
		if res.Fault == proc.FaultCancelled || res.Fault == proc.FaultIdleTimeout || res.Fault == proc.FaultCeilingTimeout {
			return out, err
		}
		c.invalidateProbe(bin)
		return out, fmt.Errorf("claude invoke: %w", err)
	}
	if sw != nil {
		if lastErr := sw.LastError(); lastErr != "" {
			c.invalidateProbe(bin)
			return out, fmt.Errorf("claude invoke: %w: %s", ErrStreamReportedFailure, lastErr)
		}
	}
	if req.effectivePermission() == PermReadOnly {
		out.Containment = &RuntimeContainmentInfo{
			Mode:            "read-only",
			Sandbox:         "claude-tools-allowlist",
			ResumeSupported: true,
		}
	} else {
		out.Containment = &RuntimeContainmentInfo{
			Mode:            "worktree-write",
			Sandbox:         "claude-accept-edits",
			ResumeSupported: true,
		}
	}
	return out, nil
}
