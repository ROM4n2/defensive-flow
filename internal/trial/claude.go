package trial

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// Claude 表示 Claude Code 客户端，不推断其背后的模型。
type Claude struct {
	binary     string
	Version    string
	diagnostic io.Writer
}

func (*Claude) Source() string              { return "claude" }
func (c *Claude) setDiagnostic(w io.Writer) { c.diagnostic = w }
func (c *Claude) version() string           { return c.Version }

func claudeBinary() (string, error) {
	if runtime.GOOS != "windows" {
		return exec.LookPath("claude")
	}
	path, e := exec.LookPath("claude.exe")
	if e == nil {
		return path, nil
	}
	// Windows npm 的 PATH 入口通常是脚本；直接启动安装目录中的原生程序。
	dir, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(dir) {
		return "", e
	}
	return exec.LookPath(filepath.Join(dir, "npm", "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe"))
}

// 权限表达式只能包含普通的相对文件名，不能插入通配符或其他规则。
var permissionPath = regexp.MustCompile(`^([a-zA-Z0-9_][a-zA-Z0-9_.-]*/)*[a-zA-Z0-9_][a-zA-Z0-9_.-]*\.go$`)

func claudeArgs(path string) ([]string, error) {
	if !permissionPath.MatchString(path) || strings.HasSuffix(path, "_test.go") {
		return nil, fmt.Errorf("unsupported Claude edit path")
	}
	test := strings.TrimSuffix(path, ".go") + "_test.go"
	return []string{"-p", "--no-session-persistence", "--strict-mcp-config", "--disable-slash-commands", "--permission-mode", "dontAsk", "--tools", "Read,Edit", "--allowedTools", "Read(./" + path + ")", "Read(./" + test + ")", "Edit(./" + path + ")"}, nil
}

func (c *Claude) Edit(ctx context.Context, dir string, q workflow.Task, feedback string) error {
	c.Version = ""
	args, e := claudeArgs(q.EditPath)
	if e != nil {
		return e
	}
	bin := c.binary
	if bin == "" {
		bin, e = claudeBinary()
		if e != nil {
			return e
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = dir
		cmd.WaitDelay = 2 * time.Second
		return cmd
	}
	raw, e := command("--version").Output()
	if e != nil {
		return fmt.Errorf("claude version: %w", e)
	}
	version := strings.TrimSpace(string(raw))
	if !strings.HasSuffix(version, " (Claude Code)") || len(version) > 120 || strings.ContainsAny(version, "\r\n") {
		return fmt.Errorf("unexpected Claude Code version")
	}
	c.Version = version
	raw, e = command("auth", "status").Output()
	if e != nil {
		return fmt.Errorf("claude auth status: %w", e)
	}
	var auth struct {
		LoggedIn bool `json:"loggedIn"`
	}
	if json.Unmarshal(raw, &auth) != nil || !auth.LoggedIn {
		return fmt.Errorf("claude auth: not logged in or invalid status")
	}
	data, e := json.Marshal(q)
	if e != nil {
		return e
	}
	cmd := command(args...)
	cmd.Stdout = c.diagnostic
	cmd.Stderr = c.diagnostic
	cmd.Stdin = strings.NewReader(fmt.Sprintf("请读取 %s 及同名 _test.go（若存在），直接用 Edit 修改 %s。不得访问其他文件、执行命令、运行测试或提交。独立验收器负责测试。如有工具故障请简述原因，不输出凭据。以下为已确认任务与失败摘要：\n%s\n%s\n", q.EditPath, q.EditPath, data, feedback))
	if e = cmd.Run(); e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("claude edit: %w", e)
	}
	return nil
}
