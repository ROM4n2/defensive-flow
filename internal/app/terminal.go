package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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

// OpenTerminalRequest 请求在目标运行的工作树、关联源仓库或直接指定的项目仓库中打开终端。
type OpenTerminalRequest struct {
	RunDir string `json:"run_dir,omitempty"`
	Repo   string `json:"repo,omitempty"`
	Target string `json:"target,omitempty"` // "worktree"（默认）| "repo"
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

// OpenWorktreeTerminal 严格校验运行目录（或项目仓库）与目标路径后，通过 TerminalPort 打开外部终端。
func (s *Service) OpenWorktreeTerminal(ctx context.Context, req OpenTerminalRequest) (TerminalLaunchResult, error) {
	if strings.TrimSpace(req.RunDir) == "" && strings.TrimSpace(req.Repo) != "" {
		repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
		if err != nil {
			return TerminalLaunchResult{}, appErr("git", "项目仓库不可访问", err.Error(), req.Repo, false)
		}
		canonDir, err := canonicalPath(repoInfo.Root)
		if err != nil {
			return TerminalLaunchResult{}, appErr("input", "目标目录不可访问", err.Error(), repoInfo.Root, false)
		}
		return s.terminal.OpenWorktree(ctx, canonDir)
	}
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return TerminalLaunchResult{}, err
	}
	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return TerminalLaunchResult{}, err
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		target = "worktree"
	}
	var rawDir string
	switch target {
	case "repo":
		rawDir = loaded.snap.Repo
		if strings.TrimSpace(rawDir) == "" {
			return TerminalLaunchResult{}, appErr("input", "当前运行未记录源仓库路径", "", resolvedDir, false)
		}
	case "worktree":
		wsPath := filepath.Join(resolvedDir, "workspace.local.json")
		data, rerr := readRegularFile(wsPath)
		if rerr != nil {
			if errors.Is(rerr, os.ErrNotExist) {
				return TerminalLaunchResult{}, appErr("input", "当前运行尚未创建隔离工作树，请先执行一次实现步骤或选择打开源仓库", wsPath, "", false)
			}
			return TerminalLaunchResult{}, appErr("evidence", "读取工作树元数据失败", rerr.Error(), wsPath, false)
		}
		var meta struct {
			Builder string `json:"Builder"`
		}
		if jerr := json.Unmarshal(data, &meta); jerr != nil || strings.TrimSpace(meta.Builder) == "" {
			return TerminalLaunchResult{}, appErr("evidence", "工作树元数据缺少 Builder 目录", "", wsPath, false)
		}
		rawDir = meta.Builder
	default:
		return TerminalLaunchResult{}, appErr("input", "非法的终端打开目标（仅支持 worktree 或 repo）", target, "", false)
	}

	canonDir, err := canonicalPath(rawDir)
	if err != nil {
		return TerminalLaunchResult{}, appErr("input", "目标目录不可访问", err.Error(), rawDir, false)
	}
	info, err := os.Stat(canonDir)
	if err != nil || !info.IsDir() {
		return TerminalLaunchResult{}, appErr("input", "目标路径不是有效目录", canonDir, "", false)
	}
	return s.terminal.OpenWorktree(ctx, canonDir)
}
