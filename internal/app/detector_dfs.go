package app

import (
	"path/filepath"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

// DFSCLIDetector 是可选的 dfs-cli 仓库探测器（零硬依赖）：
// 仅当目标仓库存在 .dfs.toml 且本机 PATH 可找到 dfs-cli 时推荐 dfs-cli run 与 check --mode ci。
// 注意：dfs-cli 的本地 receipt 仅供观测参考，绝不替代 Flow 对候选 SHA 的独立检出验收（A1）。
type DFSCLIDetector struct {
	LookPath func(file string) (string, error)
}

func (DFSCLIDetector) ID() string { return "dfs-cli" }

func (d DFSCLIDetector) Detect(repoRoot string) (RepoProfile, bool) {
	if !fileExists(filepath.Join(repoRoot, ".dfs.toml")) {
		return RepoProfile{}, false
	}
	look := d.LookPath
	if look == nil {
		look = proc.CachedLookPath
	}
	if _, err := look("dfs-cli"); err != nil {
		return RepoProfile{}, false
	}
	return RepoProfile{
		Stack:           "dfs",
		PackageManager:  "dfs-cli",
		SuggestedVerify: []string{"dfs-cli", "run"},
		CandidateCommands: [][]string{
			{"dfs-cli", "run"},
			{"dfs-cli", "check", "--mode", "ci"},
		},
		Confidence: "high",
		Signals:    []string{".dfs.toml", "dfs-cli"},
	}, true
}
