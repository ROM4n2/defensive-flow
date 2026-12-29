package executor

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

const projectAdaptersRelDir = "tools/acp-adapters/node_modules"

// resolveACPInvocation 解析 ACP 适配器调用命令：优先命中仓库项目级依赖（零全局外扩），未命中再回退 PATH/绝对路径。
func resolveACPInvocation(p AgentProfile) (string, []string, error) {
	if bin, fullArgs, found, err := resolveProjectAdapterInvocation(p.Command, p.Args); err != nil {
		return "", nil, err
	} else if found {
		return bin, fullArgs, nil
	}
	bin, err := resolveCommandPath(p.Command)
	if err != nil {
		return "", nil, err
	}
	return bin, slices.Clone(p.Args), nil
}

func resolveProjectAdapterInvocation(command string, args []string) (string, []string, bool, error) {
	cmd := strings.TrimSpace(command)
	if cmd == "" || strings.ContainsAny(cmd, `/\`) || filepath.IsAbs(cmd) {
		return "", nil, false, nil
	}
	var roots []string
	if wd, err := os.Getwd(); err == nil && wd != "" {
		roots = append(roots, wd)
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		roots = append(roots, filepath.Dir(exe))
	}
	return resolveProjectAdapterFromRoots(cmd, args, roots)
}

func resolveProjectAdapterFromRoots(command string, args []string, roots []string) (string, []string, bool, error) {
	for _, root := range roots {
		dir := filepath.Clean(root)
		for range 6 {
			nmDir := filepath.Join(dir, filepath.FromSlash(projectAdaptersRelDir))
			if command == "codex-acp" {
				jsPath := filepath.Join(nmDir, "@agentclientprotocol", "codex-acp", "dist", "index.js")
				if info, err := os.Stat(jsPath); err == nil && !info.IsDir() {
					nodeBin, nErr := proc.CachedLookPath("node")
					if nErr != nil {
						return "", nil, true, nErr
					}
					full := make([]string, 0, len(args)+1)
					full = append(full, jsPath)
					full = append(full, args...)
					return nodeBin, full, true, nil
				}
			}
			binDir := filepath.Join(nmDir, ".bin")
			candidates := []string{command}
			if runtime.GOOS == "windows" {
				candidates = []string{command + ".exe", command + ".cmd", command}
			}
			for _, name := range candidates {
				cand := filepath.Join(binDir, name)
				if info, err := os.Stat(cand); err == nil && !info.IsDir() {
					if runtime.GOOS == "windows" {
						if ext := strings.ToLower(filepath.Ext(cand)); ext == ".cmd" || ext == ".bat" {
							comSpec := strings.TrimSpace(os.Getenv("ComSpec"))
							if comSpec == "" {
								var lErr error
								comSpec, lErr = proc.CachedLookPath("cmd.exe")
								if lErr != nil {
									return "", nil, true, lErr
								}
							}
							full := make([]string, 0, len(args)+4)
							full = append(full, "/d", "/s", "/c", cand)
							full = append(full, args...)
							return comSpec, full, true, nil
						}
					}
					return cand, slices.Clone(args), true, nil
				}
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", nil, false, nil
}
