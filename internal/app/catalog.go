package app

import (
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
	// RunIndexSchemaVersion 标识本地工作台索引文件（workbench-index.json）的 schema 版本。
	RunIndexSchemaVersion = 1

	// BranchDispatchAuto 表示协调者产出结构化派工块后，后台自动并发拉起并行支流。
	BranchDispatchAuto = "auto"
	// BranchDispatchConfirm 表示在协调者回复下方展示拟派支流确认卡，用户点击后再启动。
	BranchDispatchConfirm = "confirm"

	// ThemeSystem / ThemeLight / ThemeDark 标识工作台外观主题模式。
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"

	runIndexFileName = "workbench-index.json"
)

// RunIndex 描述本地版本化工作台索引、已注册项目与用户偏好（忽略已退役的 entries/hidden_runs 等遗留字段）。
type RunIndex struct {
	SchemaVersion            int                          `json:"schema_version"`
	DefaultRunsDir           string                       `json:"default_runs_dir,omitempty"`
	ScanRoots                []string                     `json:"scan_roots,omitempty"`
	BranchDispatchMode       string                       `json:"branch_dispatch_mode,omitempty"`
	ThemeMode                string                       `json:"theme_mode,omitempty"`
	ExperimentalMainReadOnly bool                         `json:"experimental_main_read_only,omitempty"`
	CoordinatorMCPEnabled    bool                         `json:"coordinator_mcp_enabled,omitempty"`
	ExternalMCPServers       []workflow.ExternalMCPServer `json:"external_mcp_servers,omitempty"`
	Speech                   workflow.SpeechConfig        `json:"speech,omitempty"`
	FavoriteModels           []string                     `json:"favorite_models,omitempty"`
	WindowLayout             workflow.WindowLayoutConfig  `json:"window_layout,omitempty"`
	SidebarExternalSessions  bool                         `json:"sidebar_external_sessions,omitempty"`
	HideSubscriptionQuotas   bool                         `json:"hide_subscription_quotas,omitempty"`
	EnableCLIQuotaProbe      bool                         `json:"enable_cli_quota_probe,omitempty"`
	Projects                 []ProjectEntry               `json:"projects,omitempty"`
	ArchivedProjects         []ArchivedProjectEntry       `json:"archived_projects,omitempty"`
}

// WorkbenchSettings 返回给前端与 CLI 的工作台偏好视图。
type WorkbenchSettings struct {
	BranchDispatchMode       string                       `json:"branch_dispatch_mode"`
	ThemeMode                string                       `json:"theme_mode"`
	ExperimentalMainReadOnly bool                         `json:"experimental_main_read_only,omitempty"`
	CoordinatorMCPEnabled    bool                         `json:"coordinator_mcp_enabled,omitempty"`
	ExternalMCPServers       []workflow.ExternalMCPServer `json:"external_mcp_servers,omitempty"`
	Speech                   workflow.SpeechConfig        `json:"speech,omitempty"`
	FavoriteModels           []string                     `json:"favorite_models,omitempty"`
	WindowLayout             workflow.WindowLayoutConfig  `json:"window_layout,omitempty"`
	SidebarExternalSessions  bool                         `json:"sidebar_external_sessions,omitempty"`
	HideSubscriptionQuotas   bool                         `json:"hide_subscription_quotas,omitempty"`
	EnableCLIQuotaProbe      bool                         `json:"enable_cli_quota_probe,omitempty"`
	IndexPath                string                       `json:"index_path,omitempty"`
}

// UpdateSettingsRequest 更新工作台偏好设置（指针 nil 表示不修改）。
type UpdateSettingsRequest struct {
	BranchDispatchMode       *string                       `json:"branch_dispatch_mode,omitempty"`
	ThemeMode                *string                       `json:"theme_mode,omitempty"`
	ExperimentalMainReadOnly *bool                         `json:"experimental_main_read_only,omitempty"`
	CoordinatorMCPEnabled    *bool                         `json:"coordinator_mcp_enabled,omitempty"`
	ExternalMCPServers       *[]workflow.ExternalMCPServer `json:"external_mcp_servers,omitempty"`
	Speech                   *workflow.SpeechConfig        `json:"speech,omitempty"`
	FavoriteModels           *[]string                     `json:"favorite_models,omitempty"`
	WindowLayout             *workflow.WindowLayoutConfig  `json:"window_layout,omitempty"`
	SidebarExternalSessions  *bool                         `json:"sidebar_external_sessions,omitempty"`
	HideSubscriptionQuotas   *bool                         `json:"hide_subscription_quotas,omitempty"`
	EnableCLIQuotaProbe      *bool                         `json:"enable_cli_quota_probe,omitempty"`
}

// ProjectGroup 按源仓库路径聚合项目元信息，直接支撑左侧栏 Project -> Session 树状视图。
type ProjectGroup struct {
	Repo           string       `json:"repo"`
	RepoName       string       `json:"repo_name"`
	Registered     bool         `json:"registered,omitempty"`
	Profile        *RepoProfile `json:"profile,omitempty"`
	LatestActivity time.Time    `json:"latest_activity,omitzero"`
}

// RunIndexStore 抽象本地工作台索引持久化接口，便于单测注入隔离存储。
type RunIndexStore interface {
	Path() string
	Load() (RunIndex, error)
	Save(RunIndex) error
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
		return RunIndex{}, appErr("evidence", "读取工作台索引失败", err.Error(), path, false)
	}
	var idx RunIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		return RunIndex{}, appErr("evidence", "工作台索引 JSON 损坏，已拒绝覆盖", err.Error(), path, false)
	}
	if idx.SchemaVersion == 0 {
		idx.SchemaVersion = RunIndexSchemaVersion
	}
	if idx.SchemaVersion != RunIndexSchemaVersion {
		return RunIndex{}, appErr("evidence", "不支持的工作台索引版本", fmt.Sprintf("schema=%d", idx.SchemaVersion), path, false)
	}
	return idx, nil
}

func (f *FileRunIndexStore) Save(idx RunIndex) error {
	path := f.Path()
	if path == "" {
		return appErr("input", "无法确定工作台索引存储路径", "", "", false)
	}
	if idx.SchemaVersion == 0 {
		idx.SchemaVersion = RunIndexSchemaVersion
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return appErr("evidence", "创建索引目录失败", err.Error(), path, false)
	}
	if err := writeAtomicJSON(path, idx); err != nil {
		return appErr("evidence", "写入工作台索引失败", err.Error(), path, false)
	}
	return nil
}

func (s *Service) buildSettings(idx RunIndex) WorkbenchSettings {
	mode := idx.BranchDispatchMode
	if mode != BranchDispatchConfirm {
		mode = BranchDispatchAuto
	}
	themeMode := idx.ThemeMode
	if themeMode != ThemeLight && themeMode != ThemeDark {
		themeMode = ThemeSystem
	}
	return WorkbenchSettings{
		BranchDispatchMode:       mode,
		ThemeMode:                themeMode,
		ExperimentalMainReadOnly: idx.ExperimentalMainReadOnly,
		CoordinatorMCPEnabled:    idx.CoordinatorMCPEnabled,
		ExternalMCPServers:       workflow.CloneExternalMCPServers(idx.ExternalMCPServers),
		Speech:                   workflow.NormalizeSpeechConfig(idx.Speech),
		FavoriteModels:           slices.Clone(idx.FavoriteModels),
		WindowLayout:             workflow.NormalizeWindowLayout(idx.WindowLayout),
		SidebarExternalSessions:  idx.SidebarExternalSessions,
		HideSubscriptionQuotas:   idx.HideSubscriptionQuotas,
		EnableCLIQuotaProbe:      idx.EnableCLIQuotaProbe,
		IndexPath:                s.indexStore.Path(),
	}
}

// GetSettings 返回当前工作台偏好设置。
func (s *Service) GetSettings() (WorkbenchSettings, error) {
	idx, err := s.indexStore.Load()
	if err != nil {
		return WorkbenchSettings{}, err
	}
	return s.buildSettings(idx), nil
}

// UpdateSettings 原子更新工作台偏好设置。
func (s *Service) UpdateSettings(req UpdateSettingsRequest) (WorkbenchSettings, error) {
	idx, err := s.indexStore.Load()
	if err != nil {
		return WorkbenchSettings{}, err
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
	if req.ThemeMode != nil {
		tm := strings.TrimSpace(*req.ThemeMode)
		if tm == "" {
			tm = ThemeSystem
		}
		if tm != ThemeSystem && tm != ThemeLight && tm != ThemeDark {
			return WorkbenchSettings{}, appErr("input", "无效的主题模式（仅支持 system / light / dark）", tm, "", false)
		}
		idx.ThemeMode = tm
	}
	if req.ExperimentalMainReadOnly != nil {
		idx.ExperimentalMainReadOnly = *req.ExperimentalMainReadOnly
	}
	if req.CoordinatorMCPEnabled != nil {
		idx.CoordinatorMCPEnabled = *req.CoordinatorMCPEnabled
	}
	if req.ExternalMCPServers != nil {
		if err := validateExternalMCPServers(*req.ExternalMCPServers); err != nil {
			return WorkbenchSettings{}, err
		}
		idx.ExternalMCPServers = workflow.CloneExternalMCPServers(*req.ExternalMCPServers)
	}
	if req.Speech != nil {
		idx.Speech = workflow.NormalizeSpeechConfig(*req.Speech)
	}
	if req.FavoriteModels != nil {
		idx.FavoriteModels = slices.Clone(*req.FavoriteModels)
	}
	if req.WindowLayout != nil {
		idx.WindowLayout = workflow.NormalizeWindowLayout(*req.WindowLayout)
	}
	if req.SidebarExternalSessions != nil {
		idx.SidebarExternalSessions = *req.SidebarExternalSessions
	}
	if req.HideSubscriptionQuotas != nil {
		idx.HideSubscriptionQuotas = *req.HideSubscriptionQuotas
	}
	if req.EnableCLIQuotaProbe != nil {
		idx.EnableCLIQuotaProbe = *req.EnableCLIQuotaProbe
	}
	if err := s.indexStore.Save(idx); err != nil {
		return WorkbenchSettings{}, err
	}
	return s.buildSettings(idx), nil
}

func normalizeCatalogPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	cleaned := filepath.Clean(trimmed)
	if resolved, err := canonicalPath(cleaned); err == nil {
		cleaned = resolved
	}
	if runtime.GOOS == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

func repoDisplayName(repo string) string {
	trimmed := strings.TrimSpace(repo)
	if trimmed == "" {
		return ""
	}
	return filepath.Base(trimmed)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
