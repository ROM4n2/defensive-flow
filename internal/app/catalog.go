package app

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// RunIndexSchemaVersion 标识本地运行索引文件（workbench-index.json）的 schema 版本。
	RunIndexSchemaVersion = 1
	// MaxRecentRuns 限制非置顶最近运行索引的最大保留条数。
	MaxRecentRuns = 100
	// MaxScanDepth 限制目录扫描发现的最大深度（相对扫描根目录）。
	MaxScanDepth = 2
	// MaxScanDirsPerRoot 限制单个扫描根目录单次遍历的目录数上限，防止大目录卡顿。
	MaxScanDirsPerRoot = 200

	runIndexFileName = "workbench-index.json"
)

// StatusBucket 是由服务端统一计算的运行列表状态分桶，前端只读消费。
type StatusBucket string

const (
	BucketNeedsAttention StatusBucket = "needs_attention"
	BucketRunning        StatusBucket = "running"
	BucketCompleted      StatusBucket = "completed"
	BucketStopped        StatusBucket = "stopped"
	BucketMissing        StatusBucket = "missing"
)

// RecentEntry 描述本地索引中的一条最近创建或打开的运行记录。
type RecentEntry struct {
	RunDir       string    `json:"run_dir"`
	Repo         string    `json:"repo,omitempty"`
	LastOpenedAt time.Time `json:"last_opened_at"`
	Pinned       bool      `json:"pinned,omitempty"`
}

// RunIndex 描述本地版本化工作台索引、已注册项目与用户目录偏好。
const (
	// BranchDispatchAuto 表示协调者产出结构化派工块后，后台自动并发拉起并行支流。
	BranchDispatchAuto = "auto"
	// BranchDispatchConfirm 表示在协调者回复下方展示拟派支流确认卡，用户点击后再启动。
	BranchDispatchConfirm = "confirm"
)

type RunIndex struct {
	SchemaVersion      int            `json:"schema_version"`
	DefaultRunsDir     string         `json:"default_runs_dir,omitempty"`
	ScanRoots          []string       `json:"scan_roots,omitempty"`
	BranchDispatchMode string         `json:"branch_dispatch_mode,omitempty"`
	Projects           []ProjectEntry `json:"projects,omitempty"`
	HiddenRuns         []string       `json:"hidden_runs,omitempty"`
	Entries            []RecentEntry  `json:"entries,omitempty"`
}

// WorkbenchSettings 返回给前端与 CLI 的工作台目录与支流派发偏好视图。
type WorkbenchSettings struct {
	DefaultRunsDir          string   `json:"default_runs_dir"`
	EffectiveDefaultRunsDir string   `json:"effective_default_runs_dir"`
	ScanRoots               []string `json:"scan_roots,omitempty"`
	BranchDispatchMode      string   `json:"branch_dispatch_mode"`
	IndexPath               string   `json:"index_path,omitempty"`
}

// UpdateSettingsRequest 更新默认输出目录、额外扫描根目录与支流派发模式（指针 nil 表示不修改）。
type UpdateSettingsRequest struct {
	DefaultRunsDir     *string   `json:"default_runs_dir,omitempty"`
	ScanRoots          *[]string `json:"scan_roots,omitempty"`
	BranchDispatchMode *string   `json:"branch_dispatch_mode,omitempty"`
}

// RunSummary 是面向运行列表侧栏的轻量只读摘要（不重放证据文件或计算 Diff）。
type RunSummary struct {
	RunDir         string                `json:"run_dir"`
	Repo           string                `json:"repo,omitempty"`
	RepoName       string                `json:"repo_name,omitempty"`
	RunID          string                `json:"run_id,omitempty"`
	Brief          string                `json:"brief,omitempty"`
	Stage          workflow.Stage        `json:"stage,omitempty"`
	Gate           workflow.Gate         `json:"gate,omitempty"`
	StopReason     string                `json:"stop_reason,omitempty"`
	Roles          workflow.RoleBindings `json:"roles"`
	PlanRevision   int                   `json:"plan_revision"`
	AttemptCount   int                   `json:"attempt_count"`
	AttemptLimit   int                   `json:"attempt_limit"`
	FailedAttempts int                   `json:"failed_attempts"`
	StatusBucket   StatusBucket          `json:"status_bucket"`
	Lock           LockInfo              `json:"lock"`
	UpdatedAt      time.Time             `json:"updated_at,omitzero"`
	LastOpenedAt   time.Time             `json:"last_opened_at,omitzero"`
	Source         string                `json:"source"`
	Pinned         bool                  `json:"pinned,omitempty"`
	Missing        bool                  `json:"missing,omitempty"`
	Error          *AppError             `json:"error,omitempty"`
}

// ProjectGroup 按源仓库路径聚合运行摘要，直接支撑左侧栏 Project -> Run 树状视图（含空注册项目）。
type ProjectGroup struct {
	Repo           string       `json:"repo"`
	RepoName       string       `json:"repo_name"`
	Runs           []RunSummary `json:"runs"`
	NeedsAttention int          `json:"needs_attention"`
	Running        int          `json:"running"`
	Completed      int          `json:"completed"`
	Registered     bool         `json:"registered,omitempty"`
	Profile        *RepoProfile `json:"profile,omitempty"`
	LatestActivity time.Time    `json:"latest_activity,omitzero"`
}

// ListRunsRequest 定义查询运行列表的可选过滤与临时扫描参数。
type ListRunsRequest struct {
	Repo           string   `json:"repo,omitempty"`
	ScanDirs       []string `json:"scan_dirs,omitempty"`
	IncludeMissing bool     `json:"include_missing,omitempty"`
}

// ListRunsResult 返回去重后的运行列表、仓库分组与当前目录偏好。
type ListRunsResult struct {
	Runs     []RunSummary      `json:"runs"`
	Projects []ProjectGroup    `json:"projects"`
	Settings WorkbenchSettings `json:"settings"`
}

// SuggestRunDirRequest 请求为指定仓库生成一个不重叠、尚不存在的建议运行目录。
type SuggestRunDirRequest struct {
	Repo      string `json:"repo"`
	ParentDir string `json:"parent_dir,omitempty"`
}

// SuggestRunDirResult 返回建议运行目录及解析后的父目录与仓库信息。
type SuggestRunDirResult struct {
	RunDir    string `json:"run_dir"`
	ParentDir string `json:"parent_dir"`
	RepoRoot  string `json:"repo_root"`
	RepoName  string `json:"repo_name"`
}

// RunIndexStore 抽象本地运行索引持久化接口，便于单测注入隔离存储。
type RunIndexStore interface {
	Path() string
	Load() (RunIndex, error)
	Save(RunIndex) error
}

// DiscoveredRun 表示某个 RunSource 发现的单条运行目录候选。
type DiscoveredRun struct {
	RunDir       string
	Repo         string
	LastOpenedAt time.Time
	Pinned       bool
	Source       string
}

// RunSource 是可扩展的运行发现插槽接口（内置最近索引与有界目录扫描）。
type RunSource interface {
	Name() string
	Discover(ctx context.Context, req ListRunsRequest) ([]DiscoveredRun, error)
}

// FileRunIndexStore 是基于本地 JSON 文件的 RunIndexStore 默认实现。
type FileRunIndexStore struct {
	path string
}

// NewFileRunIndexStore 创建指定路径的索引存储；空路径按 DFS_FLOW_CONFIG_DIR 或系统配置目录解析。
func NewFileRunIndexStore(path string) *FileRunIndexStore {
	return &FileRunIndexStore{path: strings.TrimSpace(path)}
}

func defaultIndexFilePath() string {
	if custom := strings.TrimSpace(os.Getenv("DFS_FLOW_CONFIG_DIR")); custom != "" {
		return filepath.Join(custom, runIndexFileName)
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return filepath.Join(cfgDir, "dfs-flow", runIndexFileName)
	}
	return ""
}

func defaultLocalRunsRoot() string {
	if custom := strings.TrimSpace(os.Getenv("DFS_FLOW_RUNS_DIR")); custom != "" {
		return custom
	}
	switch runtime.GOOS {
	case "windows":
		if cacheDir, err := os.UserCacheDir(); err == nil && strings.TrimSpace(cacheDir) != "" {
			return filepath.Join(cacheDir, "dfs-flow", "runs")
		}
	case "darwin":
		if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
			return filepath.Join(cfgDir, "dfs-flow", "runs")
		}
	default:
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			return filepath.Join(xdg, "dfs-flow", "runs")
		}
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			return filepath.Join(home, ".local", "share", "dfs-flow", "runs")
		}
	}
	return ""
}

func (f *FileRunIndexStore) Path() string {
	if f != nil && f.path != "" {
		return f.path
	}
	return defaultIndexFilePath()
}

func (f *FileRunIndexStore) Load() (RunIndex, error) {
	path := f.Path()
	if path == "" {
		return RunIndex{SchemaVersion: RunIndexSchemaVersion}, nil
	}
	data, err := readRegularFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return RunIndex{SchemaVersion: RunIndexSchemaVersion}, nil
		}
		return RunIndex{}, appErr("evidence", "读取运行索引失败", err.Error(), path, false)
	}
	var idx RunIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return RunIndex{}, appErr("evidence", "运行索引 JSON 损坏，已拒绝覆盖", err.Error(), path, false)
	}
	if idx.SchemaVersion == 0 {
		idx.SchemaVersion = RunIndexSchemaVersion
	}
	if idx.SchemaVersion != RunIndexSchemaVersion {
		return RunIndex{}, appErr("evidence", "不支持的运行索引版本", fmt.Sprintf("schema=%d", idx.SchemaVersion), path, false)
	}
	return idx, nil
}

func (f *FileRunIndexStore) Save(idx RunIndex) error {
	path := f.Path()
	if path == "" {
		return appErr("input", "无法确定运行索引存储路径", "", "", false)
	}
	if idx.SchemaVersion == 0 {
		idx.SchemaVersion = RunIndexSchemaVersion
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return appErr("evidence", "创建索引目录失败", err.Error(), path, false)
	}
	if err := writeAtomicJSON(path, idx); err != nil {
		return appErr("evidence", "写入运行索引失败", err.Error(), path, false)
	}
	return nil
}

// RecentIndexSource 从 RunIndexStore 发现最近创建或打开的运行记录。
type RecentIndexSource struct {
	Store RunIndexStore
}

func (r RecentIndexSource) Name() string { return "recent" }

func (r RecentIndexSource) Discover(_ context.Context, _ ListRunsRequest) ([]DiscoveredRun, error) {
	if r.Store == nil {
		return nil, nil
	}
	idx, err := r.Store.Load()
	if err != nil {
		return nil, err
	}
	out := make([]DiscoveredRun, 0, len(idx.Entries))
	for _, entry := range idx.Entries {
		if strings.TrimSpace(entry.RunDir) == "" {
			continue
		}
		out = append(out, DiscoveredRun{
			RunDir:       entry.RunDir,
			Repo:         entry.Repo,
			LastOpenedAt: entry.LastOpenedAt,
			Pinned:       entry.Pinned,
			Source:       "recent",
		})
	}
	return out, nil
}

// DirScanSource 对指定根目录执行浅层有界扫描，命中 run.json 后停止向内递归。
type DirScanSource struct {
	RootsFn func(req ListRunsRequest) []string
}

func (d DirScanSource) Name() string { return "scan" }

func (d DirScanSource) Discover(ctx context.Context, req ListRunsRequest) ([]DiscoveredRun, error) {
	var roots []string
	if d.RootsFn != nil {
		roots = d.RootsFn(req)
	}
	seenRoots := make(map[string]bool)
	seenRuns := make(map[string]bool)
	var out []DiscoveredRun

	for _, rawRoot := range roots {
		root := strings.TrimSpace(rawRoot)
		if root == "" {
			continue
		}
		rootKey := normalizeCatalogPath(root)
		if seenRoots[rootKey] {
			continue
		}
		seenRoots[rootKey] = true

		info, err := os.Lstat(root)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		visited := 0
		var walk func(dir string, depth int)
		walk = func(dir string, depth int) {
			if ctx.Err() != nil || visited >= MaxScanDirsPerRoot || depth > MaxScanDepth {
				return
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				return
			}
			for _, ent := range entries {
				if ctx.Err() != nil || visited >= MaxScanDirsPerRoot {
					return
				}
				name := ent.Name()
				if shouldSkipScanDir(name) {
					continue
				}
				if ent.Type()&os.ModeSymlink != 0 || !ent.IsDir() {
					continue
				}
				sub := filepath.Join(dir, name)
				visited++
				if hasRegularRunJSON(sub) {
					runKey := normalizeCatalogPath(sub)
					if !seenRuns[runKey] {
						seenRuns[runKey] = true
						out = append(out, DiscoveredRun{
							RunDir: sub,
							Source: "scan",
						})
					}
					// 命中运行目录后绝不向内递归，避免扫入 worktree/ 等仓库副本。
					continue
				}
				if depth < MaxScanDepth {
					walk(sub, depth+1)
				}
			}
		}
		walk(root, 1)
	}
	return out, nil
}

func shouldSkipScanDir(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "node_modules", "vendor", "worktree", "worktrees", "dist", "bin":
		return true
	default:
		return false
	}
}

func hasRegularRunJSON(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, "run.json"))
	return err == nil && info.Mode().IsRegular()
}

func normalizeCatalogPath(path string) string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return ""
	}
	if abs, err := filepath.Abs(trimmed); err == nil {
		trimmed = abs
	}
	if resolved, err := canonicalPath(trimmed); err == nil {
		trimmed = resolved
	} else {
		trimmed = filepath.Clean(trimmed)
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(trimmed)
	}
	return trimmed
}

func repoSlug(repoRoot string) string {
	base := filepath.Base(strings.TrimSpace(repoRoot))
	var b strings.Builder
	for i := 0; i < len(base); i++ {
		c := base[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else if c == ' ' || c == '.' {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-_")
	if slug == "" {
		return "repo"
	}
	if len(slug) > 48 {
		return slug[:48]
	}
	return slug
}

func (s *Service) effectiveDefaultRunsDir(idx RunIndex) string {
	if v := strings.TrimSpace(idx.DefaultRunsDir); v != "" {
		return v
	}
	if v := strings.TrimSpace(s.defaultRunsDir); v != "" {
		return v
	}
	return defaultLocalRunsRoot()
}

func (s *Service) buildSettings(idx RunIndex) WorkbenchSettings {
	mode := strings.TrimSpace(idx.BranchDispatchMode)
	if mode != BranchDispatchConfirm {
		mode = BranchDispatchAuto
	}
	return WorkbenchSettings{
		DefaultRunsDir:          strings.TrimSpace(idx.DefaultRunsDir),
		EffectiveDefaultRunsDir: s.effectiveDefaultRunsDir(idx),
		ScanRoots:               slices.Clone(idx.ScanRoots),
		BranchDispatchMode:      mode,
		IndexPath:               s.indexStore.Path(),
	}
}

func (s *Service) defaultScanRoots(req ListRunsRequest) []string {
	var roots []string
	roots = append(roots, req.ScanDirs...)
	if s.indexStore != nil {
		if idx, err := s.indexStore.Load(); err == nil {
			roots = append(roots, idx.ScanRoots...)
			if def := s.effectiveDefaultRunsDir(idx); def != "" {
				roots = append(roots, def)
			}
		}
	} else if def := s.effectiveDefaultRunsDir(RunIndex{}); def != "" {
		roots = append(roots, def)
	}
	return roots
}

// GetSettings 返回当前工作台目录偏好与生效默认根目录。
func (s *Service) GetSettings() (WorkbenchSettings, error) {
	idx, err := s.indexStore.Load()
	if err != nil {
		return WorkbenchSettings{}, err
	}
	return s.buildSettings(idx), nil
}

// UpdateSettings 原子更新工作台默认输出目录与额外扫描根目录。
func (s *Service) UpdateSettings(req UpdateSettingsRequest) (WorkbenchSettings, error) {
	idx, err := s.indexStore.Load()
	if err != nil {
		return WorkbenchSettings{}, err
	}
	if req.DefaultRunsDir != nil {
		val := strings.TrimSpace(*req.DefaultRunsDir)
		if val != "" && !filepath.IsAbs(val) {
			return WorkbenchSettings{}, appErr("input", "默认运行目录必须是绝对路径", val, "", false)
		}
		idx.DefaultRunsDir = val
	}
	if req.ScanRoots != nil {
		seen := make(map[string]bool)
		cleaned := make([]string, 0, len(*req.ScanRoots))
		for _, raw := range *req.ScanRoots {
			val := strings.TrimSpace(raw)
			if val == "" {
				continue
			}
			if !filepath.IsAbs(val) {
				return WorkbenchSettings{}, appErr("input", "扫描根目录必须是绝对路径", val, "", false)
			}
			key := normalizeCatalogPath(val)
			if seen[key] {
				continue
			}
			seen[key] = true
			cleaned = append(cleaned, filepath.Clean(val))
		}
		idx.ScanRoots = cleaned
	}
	if req.BranchDispatchMode != nil {
		mode := strings.TrimSpace(*req.BranchDispatchMode)
		if mode == "" {
			mode = BranchDispatchAuto
		}
		if mode != BranchDispatchAuto && mode != BranchDispatchConfirm {
			return WorkbenchSettings{}, appErr("input", "无效的支流派发模式（仅支持 auto / confirm）", mode, "", false)
		}
		idx.BranchDispatchMode = mode
	}
	if err := s.indexStore.Save(idx); err != nil {
		return WorkbenchSettings{}, err
	}
	return s.buildSettings(idx), nil
}

// SuggestRunDir 为指定 Git 仓库生成不重叠、尚不存在的建议输出目录。
func (s *Service) SuggestRunDir(ctx context.Context, req SuggestRunDirRequest) (SuggestRunDirResult, error) {
	if strings.TrimSpace(req.Repo) == "" {
		return SuggestRunDirResult{}, appErr("input", "必须指定源仓库路径", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
	if err != nil {
		return SuggestRunDirResult{}, appErr("git", "源仓库不可用", err.Error(), "", false)
	}
	outDir, parentDir, err := s.resolveInitOutDir(repoInfo.Root, req.ParentDir)
	if err != nil {
		return SuggestRunDirResult{}, err
	}
	return SuggestRunDirResult{
		RunDir:    outDir,
		ParentDir: parentDir,
		RepoRoot:  repoInfo.Root,
		RepoName:  filepath.Base(repoInfo.Root),
	}, nil
}

func (s *Service) resolveInitOutDir(repoRoot, explicitParent string) (string, string, error) {
	parent := strings.TrimSpace(explicitParent)
	if parent == "" {
		idx, err := s.indexStore.Load()
		if err != nil {
			return "", "", err
		}
		parent = s.effectiveDefaultRunsDir(idx)
	}
	if parent == "" {
		return "", "", appErr("input", "未能确定默认运行目录，请显式指定输出目录或默认父目录", "", "", false)
	}
	if !filepath.IsAbs(parent) {
		abs, err := filepath.Abs(parent)
		if err != nil {
			return "", "", appErr("input", "默认输出父目录路径无效", err.Error(), parent, false)
		}
		parent = abs
	}
	parent = filepath.Clean(parent)
	if resolved, err := canonicalPath(parent); err == nil {
		parent = resolved
	}

	slug := repoSlug(repoRoot)
	var suffixBytes [4]byte
	if _, err := rand.Read(suffixBytes[:]); err != nil {
		return "", "", appErr("input", "生成运行目录后缀失败", err.Error(), "", false)
	}
	leaf := fmt.Sprintf("%s-%s", s.now().UTC().Format("20060102-150405"), hex.EncodeToString(suffixBytes[:]))
	candidate := filepath.Join(parent, slug, leaf)
	if pathsOverlap(repoRoot, candidate) || pathsOverlap(repoRoot, parent) {
		return "", "", appErr("input", "输出目录不能与源仓库路径重叠", candidate, "", false)
	}
	return candidate, parent, nil
}

func (s *Service) recordRecentRun(runDir, repo string) {
	if s.indexStore == nil || strings.TrimSpace(runDir) == "" {
		return
	}
	idx, err := s.indexStore.Load()
	if err != nil {
		// 索引损坏时绝不静默覆盖，也不破坏主运行操作。
		return
	}
	key := normalizeCatalogPath(runDir)
	now := s.now()
	found := false
	for i := range idx.Entries {
		if normalizeCatalogPath(idx.Entries[i].RunDir) == key {
			idx.Entries[i].RunDir = runDir
			if repo != "" {
				idx.Entries[i].Repo = repo
			}
			idx.Entries[i].LastOpenedAt = now
			found = true
			break
		}
	}
	if !found {
		idx.Entries = append(idx.Entries, RecentEntry{
			RunDir:       runDir,
			Repo:         repo,
			LastOpenedAt: now,
		})
	}
	idx.Entries = pruneRecentEntries(idx.Entries)
	if len(idx.HiddenRuns) > 0 {
		filtered := make([]string, 0, len(idx.HiddenRuns))
		for _, h := range idx.HiddenRuns {
			if normalizeCatalogPath(h) != key {
				filtered = append(filtered, h)
			}
		}
		idx.HiddenRuns = filtered
	}
	_ = s.indexStore.Save(idx)
}

func pruneRecentEntries(entries []RecentEntry) []RecentEntry {
	slices.SortFunc(entries, func(a, b RecentEntry) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return b.LastOpenedAt.Compare(a.LastOpenedAt)
	})
	if len(entries) <= MaxRecentRuns {
		return entries
	}
	kept := make([]RecentEntry, 0, MaxRecentRuns)
	for _, e := range entries {
		if e.Pinned || len(kept) < MaxRecentRuns {
			kept = append(kept, e)
		}
	}
	return kept
}

// ForgetRun 仅将指定运行目录从本地最近索引中移除，不删除磁盘上的运行目录或证据文件。
func (s *Service) ForgetRun(runDir string) (WorkbenchSettings, error) {
	if strings.TrimSpace(runDir) == "" {
		return WorkbenchSettings{}, appErr("input", "必须指定要移出列表的运行目录", "", "", false)
	}
	idx, err := s.indexStore.Load()
	if err != nil {
		return WorkbenchSettings{}, err
	}
	target := normalizeCatalogPath(runDir)
	next := make([]RecentEntry, 0, len(idx.Entries))
	for _, e := range idx.Entries {
		if normalizeCatalogPath(e.RunDir) == target {
			continue
		}
		next = append(next, e)
	}
	idx.Entries = next
	if !slices.ContainsFunc(idx.HiddenRuns, func(h string) bool { return normalizeCatalogPath(h) == target }) {
		idx.HiddenRuns = append(idx.HiddenRuns, filepath.Clean(runDir))
	}
	if err := s.indexStore.Save(idx); err != nil {
		return WorkbenchSettings{}, err
	}
	return s.buildSettings(idx), nil
}

// ListRuns 合并最近索引与浅层扫描发现的运行目录，按规范化路径去重并返回轻量摘要与仓库分组。
func (s *Service) ListRuns(ctx context.Context, req ListRunsRequest) (ListRunsResult, error) {
	idx, err := s.indexStore.Load()
	if err != nil {
		return ListRunsResult{}, err
	}
	type mergedCandidate struct {
		runDir       string
		repo         string
		lastOpenedAt time.Time
		pinned       bool
		fromRecent   bool
		fromScan     bool
	}
	merged := make(map[string]*mergedCandidate)
	order := make([]string, 0)

	for _, src := range s.runSources {
		if src == nil {
			continue
		}
		items, err := src.Discover(ctx, req)
		if err != nil {
			if src.Name() == "recent" {
				return ListRunsResult{}, err
			}
			continue
		}
		for _, item := range items {
			key := normalizeCatalogPath(item.RunDir)
			if key == "" {
				continue
			}
			cur, exists := merged[key]
			if !exists {
				cur = &mergedCandidate{runDir: item.RunDir}
				merged[key] = cur
				order = append(order, key)
			}
			if item.Repo != "" && cur.repo == "" {
				cur.repo = item.Repo
			}
			if item.LastOpenedAt.After(cur.lastOpenedAt) {
				cur.lastOpenedAt = item.LastOpenedAt
			}
			if item.Pinned {
				cur.pinned = true
			}
			switch item.Source {
			case "recent":
				cur.fromRecent = true
			case "scan":
				cur.fromScan = true
			}
		}
	}

	hiddenSet := make(map[string]bool, len(idx.HiddenRuns))
	for _, h := range idx.HiddenRuns {
		if k := normalizeCatalogPath(h); k != "" {
			hiddenSet[k] = true
		}
	}
	repoFilter := normalizeCatalogPath(req.Repo)
	runs := make([]RunSummary, 0, len(order))
	for _, key := range order {
		if hiddenSet[key] {
			continue
		}
		c := merged[key]
		summary := s.summarizeRun(c.runDir, c.repo)
		summary.LastOpenedAt = c.lastOpenedAt
		summary.Pinned = c.pinned
		switch {
		case c.fromRecent && c.fromScan:
			summary.Source = "both"
		case c.fromRecent:
			summary.Source = "recent"
		default:
			summary.Source = "scan"
		}
		if summary.Missing && !req.IncludeMissing {
			continue
		}
		if repoFilter != "" && normalizeCatalogPath(summary.Repo) != repoFilter {
			continue
		}
		runs = append(runs, summary)
	}

	slices.SortFunc(runs, func(a, b RunSummary) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		ta := maxTime(a.UpdatedAt, a.LastOpenedAt)
		tb := maxTime(b.UpdatedAt, b.LastOpenedAt)
		if c := tb.Compare(ta); c != 0 {
			return c
		}
		return cmp.Compare(a.RunDir, b.RunDir)
	})

	return ListRunsResult{
		Runs:     runs,
		Projects: s.mergeRegisteredProjects(ctx, idx.Projects, groupRunsByProject(runs), req.Repo),
		Settings: s.buildSettings(idx),
	}, nil
}

func (s *Service) summarizeRun(runDir, fallbackRepo string) RunSummary {
	summary := RunSummary{
		RunDir:   runDir,
		Repo:     fallbackRepo,
		RepoName: repoDisplayName(fallbackRepo),
	}
	runFile := filepath.Join(runDir, "run.json")
	raw, err := readRegularFile(runFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			summary.Missing = true
			summary.StatusBucket = BucketMissing
			return summary
		}
		summary.StatusBucket = BucketMissing
		summary.Error = appErr("evidence", "读取运行记录失败", err.Error(), runFile, false)
		return summary
	}

	var snap workbenchSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		summary.StatusBucket = BucketStopped
		summary.Error = appErr("evidence", "运行记录 JSON 解析失败", err.Error(), runFile, false)
		return summary
	}
	if snap.SchemaVersion != workflow.RunSchemaVersion || snap.Mode != "workbench" {
		summary.StatusBucket = BucketStopped
		summary.Error = appErr("input", "不支持的运行记录版本或模式", fmt.Sprintf("schema=%d mode=%s", snap.SchemaVersion, snap.Mode), runFile, false)
		return summary
	}

	if strings.TrimSpace(snap.Repo) != "" {
		summary.Repo = snap.Repo
	}
	summary.RepoName = repoDisplayName(summary.Repo)
	summary.RunID = snap.RunID
	summary.Brief = snap.Brief
	summary.Stage = snap.Stage
	summary.Gate = snap.Gate
	summary.StopReason = snap.StopReason
	summary.Roles = snap.Roles
	summary.PlanRevision = len(snap.PlanRevisions)
	summary.AttemptCount = len(snap.Attempts)
	summary.AttemptLimit = snap.MaxAttempts
	summary.UpdatedAt = snap.UpdatedAt
	summary.Lock = s.inspectLockFile(runDir)

	if summary.Brief == "" {
		if taskRaw, terr := readRegularFile(filepath.Join(runDir, "task.json")); terr == nil {
			var taskHead struct {
				Brief string `json:"brief"`
			}
			if json.Unmarshal(taskRaw, &taskHead) == nil {
				summary.Brief = taskHead.Brief
			}
		}
	}

	failed := 0
	for i, att := range snap.Attempts {
		isLastActive := i == len(snap.Attempts)-1 && summary.Lock.Status == LockActive
		if att.Report != nil && att.Report.Outcome != "accepted" {
			failed++
			continue
		}
		if att.Review != nil && att.Review.Verdict != "approve" {
			failed++
			continue
		}
		if att.Report == nil && !isLastActive {
			failed++
		}
	}
	summary.FailedAttempts = failed
	summary.StatusBucket = deriveStatusBucket(summary.Stage, summary.Gate, summary.StopReason, summary.Lock)
	return summary
}

func deriveStatusBucket(stage workflow.Stage, gate workflow.Gate, stopReason string, lock LockInfo) StatusBucket {
	if lock.Status == LockActive {
		return BucketRunning
	}
	if lock.Status == LockStale || gate != workflow.GateNone {
		return BucketNeedsAttention
	}
	if stage == workflow.Complete {
		return BucketCompleted
	}
	if stopReason != "" {
		return BucketStopped
	}
	return BucketNeedsAttention
}

func groupRunsByProject(runs []RunSummary) []ProjectGroup {
	idxMap := make(map[string]int)
	groups := make([]ProjectGroup, 0)
	for _, r := range runs {
		key := normalizeCatalogPath(r.Repo)
		if key == "" {
			key = "__unknown__"
		}
		pos, ok := idxMap[key]
		if !ok {
			pos = len(groups)
			idxMap[key] = pos
			groups = append(groups, ProjectGroup{
				Repo:     r.Repo,
				RepoName: repoDisplayName(r.Repo),
			})
		}
		g := &groups[pos]
		g.Runs = append(g.Runs, r)
		switch r.StatusBucket {
		case BucketNeedsAttention:
			g.NeedsAttention++
		case BucketRunning:
			g.Running++
		case BucketCompleted:
			g.Completed++
		}
		act := maxTime(r.UpdatedAt, r.LastOpenedAt)
		if act.After(g.LatestActivity) {
			g.LatestActivity = act
		}
	}
	slices.SortFunc(groups, func(a, b ProjectGroup) int {
		if c := b.LatestActivity.Compare(a.LatestActivity); c != 0 {
			return c
		}
		return cmp.Compare(a.RepoName, b.RepoName)
	})
	return groups
}

func repoDisplayName(repo string) string {
	trimmed := strings.TrimSpace(repo)
	if trimmed == "" {
		return "未关联仓库"
	}
	return filepath.Base(trimmed)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
