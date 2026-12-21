package app

import (
	"context"
	"os"
	"runtime"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

// TerminalCapabilities 描述当前终端适配器能力，供前端按单一真源渲染入口。
type TerminalCapabilities struct {
	Mode                      string `json:"mode"`
	SupportsInteractiveAttach bool   `json:"supports_interactive_attach"`
	Available                 bool   `json:"available"`
	Label                     string `json:"label"`
	PluginID                  string `json:"plugin_id,omitempty"`
}

// OpenTerminalRequest 请求在项目仓库或指定目录（如支流隔离 Worktree）中打开外部终端。
type OpenTerminalRequest struct {
	Repo string `json:"repo"`
}

// TerminalLaunchResult 描述一次外部终端启动结果。
type TerminalLaunchResult struct {
	Mode      string   `json:"mode"`
	TargetDir string   `json:"target_dir"`
	Launcher  string   `json:"launcher"`
	Args      []string `json:"args"`
}

// TerminalPort 是面向未来可扩展内置 PTY/TUI 插件的统一终端端口接口。
type TerminalPort interface {
	Capabilities() TerminalCapabilities
	OpenWorktree(ctx context.Context, dir string) (TerminalLaunchResult, error)
}

// InteractiveTerminalSession 为未来可选内置 PTY 插件预留的会话接口（V1 不提供内置实现）。
type InteractiveTerminalSession interface {
	Write(p []byte) (int, error)
	Resize(cols, rows uint16) error
	Close() error
}

// InteractiveTerminalPlugin 为未来可选内置 PTY/TUI 插件预留的注册接口。
type InteractiveTerminalPlugin interface {
	ID() string
	Label() string
	StartSession(ctx context.Context, dir string, onOutput func([]byte)) (InteractiveTerminalSession, error)
}

type terminalCandidate struct {
	name string
	args func(dir string) []string
}

// ExternalTerminal 通过显式 argv 拉起系统原生终端（零 shell 注入、零 ConPTY/xterm 依赖债）。
type ExternalTerminal struct {
	launcher proc.DetachedLauncher
	lookPath func(string) (string, error)
	goos     string
}

// NewExternalTerminal 创建默认外部系统终端适配器。
func NewExternalTerminal(launcher proc.DetachedLauncher) *ExternalTerminal {
	if launcher == nil {
		launcher = proc.NewOSDetachedLauncher()
	}
	return &ExternalTerminal{
		launcher: launcher,
		lookPath: proc.CachedLookPath,
		goos:     runtime.GOOS,
	}
}

func (t *ExternalTerminal) candidates() []terminalCandidate {
	switch t.goos {
	case "windows":
		return []terminalCandidate{
			{name: "wt.exe", args: func(dir string) []string { return []string{"-d", dir} }},
			{name: "pwsh.exe", args: func(dir string) []string { return []string{"-NoExit", "-WorkingDirectory", dir} }},
			{name: "cmd.exe", args: func(dir string) []string { return []string{"/k", "cd", "/d", dir} }},
		}
	case "darwin":
		return []terminalCandidate{
			{name: "open", args: func(dir string) []string { return []string{"-a", "Terminal", dir} }},
		}
	default:
		return []terminalCandidate{
			{name: "x-terminal-emulator", args: func(dir string) []string { return []string{"--working-directory", dir} }},
			{name: "gnome-terminal", args: func(dir string) []string { return []string{"--working-directory=" + dir} }},
			{name: "konsole", args: func(dir string) []string { return []string{"--workdir", dir} }},
			{name: "xterm", args: func(dir string) []string { return []string{"-e", "sh"} }},
		}
	}
}

func (t *ExternalTerminal) resolveLauncher() (terminalCandidate, string, bool) {
	for _, c := range t.candidates() {
		if path, err := t.lookPath(c.name); err == nil && path != "" {
			return c, path, true
		}
	}
	return terminalCandidate{}, "", false
}

func (t *ExternalTerminal) Capabilities() TerminalCapabilities {
	c, _, ok := t.resolveLauncher()
	label := "系统终端（外部）"
	if ok {
		label = "在 " + c.name + " 中打开"
	}
	return TerminalCapabilities{
		Mode:                      "external",
		SupportsInteractiveAttach: false,
		Available:                 ok,
		Label:                     label,
	}
}

func (t *ExternalTerminal) OpenWorktree(_ context.Context, dir string) (TerminalLaunchResult, error) {
	c, path, ok := t.resolveLauncher()
	if !ok {
		return TerminalLaunchResult{}, appErr("environment", "未找到可用的系统终端程序", t.goos, "", false)
	}
	args := c.args(dir)
	if err := t.launcher.LaunchDetached(proc.DetachedSpec{
		Path: path,
		Args: args,
		Dir:  dir,
	}); err != nil {
		return TerminalLaunchResult{}, appErr("environment", "启动系统终端失败", err.Error(), dir, true)
	}
	return TerminalLaunchResult{
		Mode:      "external",
		TargetDir: dir,
		Launcher:  c.name,
		Args:      args,
	}, nil
}

// GetTerminalCapabilities 返回当前生效终端适配器的能力描述。
func (s *Service) GetTerminalCapabilities() TerminalCapabilities {
	return s.terminal.Capabilities()
}

// OpenWorktreeTerminal 校验目标仓库或目录路径后，通过 TerminalPort 打开外部终端。
func (s *Service) OpenWorktreeTerminal(ctx context.Context, req OpenTerminalRequest) (TerminalLaunchResult, error) {
	if strings.TrimSpace(req.Repo) == "" {
		return TerminalLaunchResult{}, appErr("input", "必须提供仓库或工作树目录路径", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
	if err != nil {
		return TerminalLaunchResult{}, appErr("git", "目标仓库不可访问", err.Error(), req.Repo, false)
	}
	canonDir, err := canonicalPath(repoInfo.Root)
	if err != nil {
		return TerminalLaunchResult{}, appErr("input", "目标目录不可访问", err.Error(), repoInfo.Root, false)
	}
	info, err := os.Stat(canonDir)
	if err != nil || !info.IsDir() {
		return TerminalLaunchResult{}, appErr("input", "目标路径不是有效目录", canonDir, "", false)
	}
	return s.terminal.OpenWorktree(ctx, canonDir)
}
