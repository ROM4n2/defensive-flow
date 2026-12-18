package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

const defaultExecutorCeiling = 10 * time.Minute

// Claude 是无状态 Claude Code 执行器适配器，可安全并发调用。
type Claude struct {
	binary string
	runner proc.Runner
}

// NewClaude 创建使用默认二进制解析与指定 proc.Runner 的 Claude 适配器。
func NewClaude(runner proc.Runner) *Claude {
	return NewClaudeWithBinary("", runner)
}

// NewClaudeWithBinary 创建指定可执行文件路径的 Claude 适配器（主要供测试使用）。
func NewClaudeWithBinary(binary string, runner proc.Runner) *Claude {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	return &Claude{binary: binary, runner: runner}
}

func (*Claude) Name() string { return "claude" }

func claudeBinary() (string, error) {
	if runtime.GOOS != "windows" {
		return proc.CachedLookPath("claude")
	}
	path, err := proc.CachedLookPath("claude.exe")
	if err == nil {
		return path, nil
	}
	// Windows npm 的 PATH 入口通常是脚本；直接启动安装目录中的原生程序。
	dir, derr := os.UserConfigDir()
	if derr != nil || !filepath.IsAbs(dir) {
		return "", err
	}
	return proc.CachedLookPath(filepath.Join(dir, "npm", "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe"))
}

// 权限表达式只能包含普通的相对文件名，不能插入通配符或其他规则。
var claudePermissionPath = regexp.MustCompile(`^([a-zA-Z0-9_][a-zA-Z0-9_.-]*/)*[a-zA-Z0-9_][a-zA-Z0-9_.-]*\.go$`)

func claudeArgs(path string) ([]string, error) {
	if !claudePermissionPath.MatchString(path) || strings.HasSuffix(path, "_test.go") {
		return nil, fmt.Errorf("unsupported Claude edit path")
	}
	test := strings.TrimSuffix(path, ".go") + "_test.go"
	return []string{
		"-p", "--no-session-persistence", "--strict-mcp-config", "--disable-slash-commands",
		"--permission-mode", "dontAsk",
		"--tools", "Read,Edit",
		"--allowedTools", "Read(./" + path + ")", "Read(./" + test + ")", "Edit(./" + path + ")",
	}, nil
}

func (c *Claude) Execute(ctx context.Context, req Request) (Outcome, error) {
	args, err := claudeArgs(req.Task.EditPath)
	if err != nil {
		return Outcome{}, err
	}
	bin := c.binary
	if bin == "" {
		bin, err = claudeBinary()
		if err != nil {
			return Outcome{}, err
		}
	}

	var versionOut bytes.Buffer
	res, err := c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           []string{"--version"},
		Dir:            req.WorkDir,
		Stdout:         &versionOut,
		CeilingTimeout: defaultExecutorCeiling,
		GracePeriod:    2 * time.Second,
	})
	if err != nil || res.ExitCode != 0 {
		return Outcome{}, fmtExecErr("claude version", res, err)
	}
	version := strings.TrimSpace(versionOut.String())
	if !strings.HasSuffix(version, " (Claude Code)") || len(version) > 120 || strings.ContainsAny(version, "\r\n") {
		return Outcome{}, fmt.Errorf("unexpected Claude Code version")
	}
	outcome := Outcome{Version: version}

	var authOut bytes.Buffer
	res, err = c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           []string{"auth", "status"},
		Dir:            req.WorkDir,
		Stdout:         &authOut,
		CeilingTimeout: defaultExecutorCeiling,
		GracePeriod:    2 * time.Second,
	})
	if err != nil || res.ExitCode != 0 {
		return outcome, fmtExecErr("claude auth status", res, err)
	}
	var auth struct {
		LoggedIn bool `json:"loggedIn"`
	}
	if json.Unmarshal(authOut.Bytes(), &auth) != nil || !auth.LoggedIn {
		return outcome, fmt.Errorf("claude auth: not logged in or invalid status")
	}

	data, err := json.Marshal(req.Task)
	if err != nil {
		return outcome, err
	}
	prompt := fmt.Sprintf("请读取 %s 及同名 _test.go（若存在），直接用 Edit 修改 %s。不得访问其他文件、执行命令、运行测试或提交。独立验收器负责测试。如有工具故障请简述原因，不输出凭据。以下为已确认任务与失败摘要：\n%s\n%s\n", req.Task.EditPath, req.Task.EditPath, data, req.Feedback)
	res, err = c.runner.Run(ctx, proc.Spec{
		Path:           bin,
		Args:           args,
		Dir:            req.WorkDir,
		Stdin:          strings.NewReader(prompt),
		Stdout:         req.DiagnosticLog,
		Stderr:         req.DiagnosticLog,
		CeilingTimeout: defaultExecutorCeiling,
		GracePeriod:    2 * time.Second,
	})
	if err != nil {
		if res.Fault == proc.FaultCancelled || res.Fault == proc.FaultIdleTimeout || res.Fault == proc.FaultCeilingTimeout {
			return outcome, err
		}
		return outcome, fmt.Errorf("claude edit: %w", err)
	}
	return outcome, nil
}
