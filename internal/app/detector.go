package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// RepoProfile 描述由 RepoDetector 探测出的仓库技术栈、标志文件与推荐独立验证命令。
type RepoProfile struct {
	Stack             string     `json:"stack"`
	PackageManager    string     `json:"package_manager,omitempty"`
	SuggestedVerify   []string   `json:"suggested_verify,omitempty"`
	CandidateCommands [][]string `json:"candidate_commands,omitempty"`
	Confidence        string     `json:"confidence"`
	Signals           []string   `json:"signals,omitempty"`
}

// RepoDetector 是可扩展的仓库技术栈与验证命令探测器插槽。
type RepoDetector interface {
	ID() string
	Detect(repoRoot string) (RepoProfile, bool)
}

// DefaultRepoDetectors 返回内置的 DFS CLI / Go / Node / Rust / Python 技术栈探测器列表。
func DefaultRepoDetectors() []RepoDetector {
	return []RepoDetector{
		DFSCLIDetector{},
		GoDetector{},
		RustDetector{},
		NodeDetector{},
		PythonDetector{},
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// GoDetector 探测 Go 模块仓库并推荐 go test ./...。
type GoDetector struct{}

func (GoDetector) ID() string { return "go" }

func (GoDetector) Detect(repoRoot string) (RepoProfile, bool) {
	if !fileExists(filepath.Join(repoRoot, "go.mod")) {
		return RepoProfile{}, false
	}
	return RepoProfile{
		Stack:             "go",
		PackageManager:    "go",
		SuggestedVerify:   []string{"go", "test", "./..."},
		CandidateCommands: [][]string{{"go", "test", "./..."}, {"go", "vet", "./..."}},
		Confidence:        "high",
		Signals:           []string{"go.mod"},
	}, true
}

// RustDetector 探测 Cargo/Rust 仓库并推荐 cargo test。
type RustDetector struct{}

func (RustDetector) ID() string { return "rust" }

func (RustDetector) Detect(repoRoot string) (RepoProfile, bool) {
	if !fileExists(filepath.Join(repoRoot, "Cargo.toml")) {
		return RepoProfile{}, false
	}
	return RepoProfile{
		Stack:             "rust",
		PackageManager:    "cargo",
		SuggestedVerify:   []string{"cargo", "test"},
		CandidateCommands: [][]string{{"cargo", "test"}, {"cargo", "check"}},
		Confidence:        "high",
		Signals:           []string{"Cargo.toml"},
	}, true
}

// NodeDetector 探测 Node.js/前端仓库，识别包管理器并读取 package.json 的 test 脚本。
type NodeDetector struct{}

func (NodeDetector) ID() string { return "node" }

func (NodeDetector) Detect(repoRoot string) (RepoProfile, bool) {
	pkgPath := filepath.Join(repoRoot, "package.json")
	if !fileExists(pkgPath) {
		return RepoProfile{}, false
	}
	signals := []string{"package.json"}
	pm := "npm"
	switch {
	case fileExists(filepath.Join(repoRoot, "pnpm-lock.yaml")):
		pm = "pnpm"
		signals = append(signals, "pnpm-lock.yaml")
	case fileExists(filepath.Join(repoRoot, "bun.lockb")) || fileExists(filepath.Join(repoRoot, "bun.lock")):
		pm = "bun"
		signals = append(signals, "bun.lock")
	case fileExists(filepath.Join(repoRoot, "yarn.lock")):
		pm = "yarn"
		signals = append(signals, "yarn.lock")
	}

	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if data, err := os.ReadFile(pkgPath); err == nil {
		_ = json.Unmarshal(data, &pkg)
	}
	var suggested []string
	var candidates [][]string
	confidence := "medium"
	if script, ok := pkg.Scripts["test"]; ok && strings.TrimSpace(script) != "" && !strings.Contains(script, "no test specified") {
		suggested = []string{pm, "test"}
		candidates = append(candidates, suggested)
		confidence = "high"
	}
	if script, ok := pkg.Scripts["build"]; ok && strings.TrimSpace(script) != "" {
		cmd := []string{pm, "run", "build"}
		candidates = append(candidates, cmd)
		if len(suggested) == 0 {
			suggested = cmd
		}
	}
	if len(suggested) == 0 {
		suggested = []string{pm, "test"}
		candidates = append(candidates, suggested)
	}
	return RepoProfile{
		Stack:             "node",
		PackageManager:    pm,
		SuggestedVerify:   suggested,
		CandidateCommands: candidates,
		Confidence:        confidence,
		Signals:           signals,
	}, true
}

// PythonDetector 探测 Python 项目并推荐 uv run pytest 或 pytest。
type PythonDetector struct{}

func (PythonDetector) ID() string { return "python" }

func (PythonDetector) Detect(repoRoot string) (RepoProfile, bool) {
	var signals []string
	for _, name := range []string{"pyproject.toml", "pytest.ini", "requirements.txt", "setup.py"} {
		if fileExists(filepath.Join(repoRoot, name)) {
			signals = append(signals, name)
		}
	}
	if len(signals) == 0 {
		return RepoProfile{}, false
	}
	pm := "pip"
	suggested := []string{"pytest"}
	if fileExists(filepath.Join(repoRoot, "uv.lock")) {
		pm = "uv"
		signals = append(signals, "uv.lock")
		suggested = []string{"uv", "run", "pytest"}
	}
	return RepoProfile{
		Stack:             "python",
		PackageManager:    pm,
		SuggestedVerify:   suggested,
		CandidateCommands: [][]string{suggested, {"pytest"}},
		Confidence:        "medium",
		Signals:           signals,
	}, true
}

// DetectRepoProfile 按注册顺序探测仓库技术栈与建议验收命令；未命中时返回 unknown。
func (s *Service) DetectRepoProfile(repoRoot string) RepoProfile {
	if strings.TrimSpace(repoRoot) == "" {
		return RepoProfile{Stack: "unknown", Confidence: "low"}
	}
	for _, d := range s.detectors {
		if d == nil {
			continue
		}
		if prof, ok := d.Detect(repoRoot); ok {
			return prof
		}
	}
	return RepoProfile{Stack: "unknown", Confidence: "low"}
}
