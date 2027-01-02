package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// AgentConfigSchemaVersion 标识本地 Agent 配置文件（agents.json）的 schema 版本。
	AgentConfigSchemaVersion = 1
	agentConfigFileName      = "agents.json"
)

// DefaultRoleBindings 返回默认角色绑定的初始值。
func DefaultRoleBindings() workflow.RoleBindings {
	return workflow.RoleBindings{
		Planner:  "claude-cli",
		Builder:  "codex-cli",
		Reviewer: "claude-cli",
	}
}

// AgentConfig 描述本地持久化的默认角色绑定与自定义 Agent 配置。
type AgentConfig struct {
	SchemaVersion int                   `json:"schema_version"`
	DefaultRoles  workflow.RoleBindings `json:"default_roles"`
	CustomAgents  []AgentProfile        `json:"custom_agents,omitempty"`
}

// AgentEntry 聚合单个 AgentProfile 的内置标记与本机连通性探测结果。
type AgentEntry struct {
	Profile      AgentProfile     `json:"profile"`
	Builtin      bool             `json:"builtin"`
	Available    bool             `json:"available"`
	ResolvedPath string           `json:"resolved_path,omitempty"`
	Error        string           `json:"error,omitempty"`
	Diagnostic   *AgentDiagnostic `json:"diagnostic,omitempty"`
}

// AgentsCatalogResult 返回全部已注册 Agent（内置 + 自定义）、默认角色绑定与配置文件路径。
type AgentsCatalogResult struct {
	Agents            []AgentEntry          `json:"agents"`
	DefaultRoles      workflow.RoleBindings `json:"default_roles"`
	AutoDetectedRoles bool                  `json:"auto_detected_roles,omitempty"`
	AutoDetectedACP   bool                  `json:"auto_detected_acp,omitempty"`
	ConfigPath        string                `json:"config_path,omitempty"`
}

// BuiltinInstallHint 转发内置 Agent 的静态只读安装提示与文档地址，供桌面端复用。
func BuiltinInstallHint(profileID string) (cmdHint, docsURL string) {
	return executor.BuiltinInstallHint(profileID)
}

// AgentConfigStore 抽象本地 Agent 配置持久化接口，便于测试注入隔离存储。
type AgentConfigStore interface {
	Path() string
	Load() (AgentConfig, error)
	Save(AgentConfig) error
}

// FileAgentConfigStore 是基于本地 agents.json 的 AgentConfigStore 默认实现。
type FileAgentConfigStore struct {
	path string
}

// NewFileAgentConfigStore 创建指定路径的 Agent 配置存储；空路径按 DFS_FLOW_CONFIG_DIR 或系统配置目录解析。
func NewFileAgentConfigStore(path string) *FileAgentConfigStore {
	return &FileAgentConfigStore{path: strings.TrimSpace(path)}
}

func defaultAgentConfigFilePath() string {
	if custom := strings.TrimSpace(os.Getenv("DFS_FLOW_CONFIG_DIR")); custom != "" {
		return filepath.Join(custom, agentConfigFileName)
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return filepath.Join(cfgDir, "dfs-flow", agentConfigFileName)
	}
	return ""
}

func (f *FileAgentConfigStore) Path() string {
	if f != nil && f.path != "" {
		return f.path
	}
	return defaultAgentConfigFilePath()
}

func (f *FileAgentConfigStore) Load() (AgentConfig, error) {
	defaultCfg := AgentConfig{
		SchemaVersion: AgentConfigSchemaVersion,
		DefaultRoles:  DefaultRoleBindings(),
	}
	path := f.Path()
	if path == "" {
		return defaultCfg, nil
	}
	data, err := readRegularFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return defaultCfg, nil
		}
		return AgentConfig{}, fmt.Errorf("read agents config %s: %w", path, err)
	}
	var cfg AgentConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return AgentConfig{}, fmt.Errorf("parse agents config %s: %w", path, err)
	}
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = AgentConfigSchemaVersion
	}
	if strings.TrimSpace(cfg.DefaultRoles.Planner) == "" {
		cfg.DefaultRoles.Planner = DefaultRoleBindings().Planner
	}
	if strings.TrimSpace(cfg.DefaultRoles.Builder) == "" {
		cfg.DefaultRoles.Builder = DefaultRoleBindings().Builder
	}
	if cfg.SchemaVersion != AgentConfigSchemaVersion {
		return AgentConfig{}, fmt.Errorf("unsupported agents config schema_version=%d in %s", cfg.SchemaVersion, path)
	}
	return cfg, nil
}

func (f *FileAgentConfigStore) Save(cfg AgentConfig) error {
	path := f.Path()
	if path == "" {
		return nil
	}
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = AgentConfigSchemaVersion
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return writeAtomicJSON(path, cfg)
}

func (s *Service) hydrateCustomAgents() {
	if s.agentStore == nil || s.profiles == nil {
		return
	}
	cfg, err := s.agentStore.Load()
	if err != nil {
		return
	}
	for _, p := range cfg.CustomAgents {
		if s.profiles.IsBuiltin(p.ID) {
			continue
		}
		if err := executor.ValidateProfile(p); err != nil {
			continue
		}
		_ = s.profiles.Upsert(p)
	}
}

func (s *Service) loadAgentConfig() (AgentConfig, error) {
	if s.agentStore == nil {
		return AgentConfig{
			SchemaVersion: AgentConfigSchemaVersion,
			DefaultRoles:  DefaultRoleBindings(),
		}, nil
	}
	cfg, err := s.agentStore.Load()
	if err != nil {
		return AgentConfig{}, appErr("evidence", "读取 Agent 配置文件失败，已拒绝覆盖", err.Error(), s.agentStore.Path(), false)
	}
	return cfg, nil
}

func (s *Service) saveAgentConfig(cfg AgentConfig) error {
	if s.agentStore == nil {
		return nil
	}
	if err := s.agentStore.Save(cfg); err != nil {
		return appErr("evidence", "保存 Agent 配置文件失败", err.Error(), s.agentStore.Path(), false)
	}
	return nil
}

func (s *Service) syncCustomAgentsIntoRegistry(cfg AgentConfig) {
	for _, p := range cfg.CustomAgents {
		if s.profiles.IsBuiltin(p.ID) {
			continue
		}
		if err := executor.ValidateProfile(p); err != nil {
			continue
		}
		_ = s.profiles.Upsert(p)
	}
}

// ListAgents 返回全部内置与自定义 Agent（含本机探测状态与缓存诊断）及默认角色绑定。
func (s *Service) ListAgents(ctx context.Context) (AgentsCatalogResult, error) {
	return s.listAgents(ctx, false)
}

// RefreshAgents 失效探测缓存并强制重新执行有界只读探测（并发上限 2）。
func (s *Service) RefreshAgents(ctx context.Context) (AgentsCatalogResult, error) {
	s.profiles.InvalidateProbeCache()
	return s.listAgents(ctx, true)
}

func (s *Service) listAgents(ctx context.Context, forceRefresh bool) (AgentsCatalogResult, error) {
	cfg, err := s.loadAgentConfig()
	if err != nil {
		return AgentsCatalogResult{}, err
	}
	s.syncCustomAgentsIntoRegistry(cfg)
	var cfgPath string
	if s.agentStore != nil {
		cfgPath = s.agentStore.Path()
	}
	probed := s.profiles.ProbeDetailed(ctx, executor.ProbeOptions{
		Runner:       s.proc,
		ForceRefresh: forceRefresh,
		ConfigPath:   cfgPath,
		Now:          s.now,
	})
	entries := make([]AgentEntry, 0, len(probed))
	for _, item := range probed {
		entries = append(entries, AgentEntry{
			Profile:      item.Profile,
			Builtin:      s.profiles.IsBuiltin(item.Profile.ID),
			Available:    item.Available,
			ResolvedPath: item.ResolvedPath,
			Error:        item.Error,
			Diagnostic:   item.Diagnostic,
		})
	}
	sortPreferredAgents(entries)
	roles := cfg.DefaultRoles
	autoDetected := false
	autoDetectedACP := false
	if !s.hasExplicitAgentConfig() {
		roles = selectSmartDefaultRoles(probed)
		autoDetected = true
		autoDetectedACP = hasSelectedAvailableACP(entries, roles)
	}
	return AgentsCatalogResult{
		Agents:            entries,
		DefaultRoles:      roles,
		AutoDetectedRoles: autoDetected,
		AutoDetectedACP:   autoDetectedACP,
		ConfigPath:        cfgPath,
	}, nil
}

func hasSelectedAvailableACP(entries []AgentEntry, roles workflow.RoleBindings) bool {
	byID := make(map[string]AgentEntry, len(entries))
	for _, e := range entries {
		byID[e.Profile.ID] = e
	}
	for _, id := range []string{roles.Planner, roles.Builder, roles.Reviewer} {
		if id == "" {
			continue
		}
		if e, ok := byID[id]; ok && isAvailableACP(e) {
			return true
		}
	}
	return false
}

// TestAgentConnection 仅在用户主动点击时对单条 Agent 执行有界只读探测（硬超时 5s）并更新缓存。
func (s *Service) TestAgentConnection(ctx context.Context, profileID string) (AgentEntry, error) {
	id := strings.TrimSpace(profileID)
	if id == "" {
		return AgentEntry{}, appErr("input", "必须指定要测试的 Agent ID", "", "", false)
	}
	cfg, err := s.loadAgentConfig()
	if err != nil {
		return AgentEntry{}, err
	}
	s.syncCustomAgentsIntoRegistry(cfg)
	var cfgPath string
	if s.agentStore != nil {
		cfgPath = s.agentStore.Path()
	}
	item, err := s.profiles.TestConnection(ctx, id, executor.ProbeOptions{
		Runner:     s.proc,
		ConfigPath: cfgPath,
		Now:        s.now,
	})
	if err != nil {
		return AgentEntry{}, appErr("input", "测试 Agent 连接失败", err.Error(), id, false)
	}
	return AgentEntry{
		Profile:      item.Profile,
		Builtin:      s.profiles.IsBuiltin(item.Profile.ID),
		Available:    item.Available,
		ResolvedPath: item.ResolvedPath,
		Error:        item.Error,
		Diagnostic:   item.Diagnostic,
	}, nil
}

// SaveCustomAgent 新增或更新自定义 CLI/ACP Agent 配置并持久化到本地 agents.json。
func (s *Service) SaveCustomAgent(ctx context.Context, prof AgentProfile) (AgentsCatalogResult, error) {
	prof.ID = strings.TrimSpace(prof.ID)
	prof.Label = strings.TrimSpace(prof.Label)
	prof.Command = strings.TrimSpace(prof.Command)
	prof.Driver = strings.TrimSpace(prof.Driver)
	prof.Model = strings.TrimSpace(prof.Model)
	if prof.Label == "" {
		prof.Label = prof.ID
	}
	if err := executor.ValidateProfile(prof); err != nil {
		return AgentsCatalogResult{}, appErr("input", "自定义 Agent 配置无效", err.Error(), "", false)
	}
	if s.profiles.IsBuiltin(prof.ID) {
		return AgentsCatalogResult{}, appErr("input", "不能修改或覆盖内置 Agent", prof.ID, "", false)
	}
	cfg, err := s.loadAgentConfig()
	if err != nil {
		return AgentsCatalogResult{}, err
	}
	updated := false
	for i := range cfg.CustomAgents {
		if cfg.CustomAgents[i].ID == prof.ID {
			cfg.CustomAgents[i] = prof
			updated = true
			break
		}
	}
	if !updated {
		cfg.CustomAgents = append(cfg.CustomAgents, prof)
	}
	if err := s.saveAgentConfig(cfg); err != nil {
		return AgentsCatalogResult{}, err
	}
	if err := s.profiles.Upsert(prof); err != nil {
		return AgentsCatalogResult{}, appErr("input", "注册自定义 Agent 失败", err.Error(), "", false)
	}
	return s.ListAgents(ctx)
}

// DeleteCustomAgent 删除指定的自定义 Agent；内置 Agent 或仍被默认角色引用的 Agent 会被拒绝。
func (s *Service) DeleteCustomAgent(ctx context.Context, id string) (AgentsCatalogResult, error) {
	return s.DeleteCustomAgentWithFallback(ctx, id, "")
}

// DeleteCustomAgentWithFallback 删除自定义 Agent；若目标正被默认角色引用且提供有效 fallbackID，
// 会先将受影响角色改绑至 fallbackID 并原子持久化，再删除目标条目。
func (s *Service) DeleteCustomAgentWithFallback(ctx context.Context, id, fallbackID string) (AgentsCatalogResult, error) {
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return AgentsCatalogResult{}, appErr("input", "必须指定要删除的 Agent ID", "", "", false)
	}
	if s.profiles.IsBuiltin(targetID) {
		return AgentsCatalogResult{}, appErr("input", "不能删除内置 Agent", targetID, "", false)
	}
	cfg, err := s.loadAgentConfig()
	if err != nil {
		return AgentsCatalogResult{}, err
	}
	s.syncCustomAgentsIntoRegistry(cfg)
	idx := slices.IndexFunc(cfg.CustomAgents, func(p AgentProfile) bool {
		return p.ID == targetID
	})
	if idx < 0 {
		return AgentsCatalogResult{}, appErr("input", "未找到指定的自定义 Agent", targetID, "", false)
	}
	boundPlanner := cfg.DefaultRoles.Planner == targetID
	boundBuilder := cfg.DefaultRoles.Builder == targetID
	boundReviewer := cfg.DefaultRoles.Reviewer == targetID
	if boundPlanner || boundBuilder || boundReviewer {
		fb := strings.TrimSpace(fallbackID)
		if fb == "" {
			return AgentsCatalogResult{}, appErr("input", "该 Agent 仍被默认角色绑定引用，请先切换默认角色后再删除", targetID, "", false)
		}
		if fb == targetID {
			return AgentsCatalogResult{}, appErr("input", "回退 Agent 不能与要删除的 Agent 相同", targetID, "", false)
		}
		if boundPlanner {
			if _, err := s.validateRoleProfile(fb, workflow.RolePlanner); err != nil {
				return AgentsCatalogResult{}, err
			}
			cfg.DefaultRoles.Planner = fb
		}
		if boundBuilder {
			if _, err := s.validateRoleProfile(fb, workflow.RoleBuilder); err != nil {
				return AgentsCatalogResult{}, err
			}
			cfg.DefaultRoles.Builder = fb
		}
		if boundReviewer {
			if _, err := s.validateRoleProfile(fb, workflow.RoleReviewer); err != nil {
				return AgentsCatalogResult{}, err
			}
			cfg.DefaultRoles.Reviewer = fb
		}
	}
	cfg.CustomAgents = slices.Delete(cfg.CustomAgents, idx, idx+1)
	if err := s.saveAgentConfig(cfg); err != nil {
		return AgentsCatalogResult{}, err
	}
	if err := s.profiles.Delete(targetID); err != nil {
		return AgentsCatalogResult{}, appErr("input", "移除自定义 Agent 失败", err.Error(), "", false)
	}
	return s.ListAgents(ctx)
}

// UpdateDefaultRoles 校验并持久化默认角色绑定（Planner 与 Builder 必填，Reviewer 可空表示默认跳过）。
func (s *Service) UpdateDefaultRoles(ctx context.Context, roles workflow.RoleBindings) (AgentsCatalogResult, error) {
	roles.Planner = strings.TrimSpace(roles.Planner)
	roles.Builder = strings.TrimSpace(roles.Builder)
	roles.Reviewer = strings.TrimSpace(roles.Reviewer)
	if roles.Planner == "" {
		return AgentsCatalogResult{}, appErr("input", "默认规划角色（Planner）不能为空", "", "", false)
	}
	if roles.Builder == "" {
		return AgentsCatalogResult{}, appErr("input", "默认实现角色（Builder）不能为空", "", "", false)
	}
	cfg, err := s.loadAgentConfig()
	if err != nil {
		return AgentsCatalogResult{}, err
	}
	s.syncCustomAgentsIntoRegistry(cfg)
	if _, err := s.validateRoleProfile(roles.Planner, workflow.RolePlanner); err != nil {
		return AgentsCatalogResult{}, err
	}
	if _, err := s.validateRoleProfile(roles.Builder, workflow.RoleBuilder); err != nil {
		return AgentsCatalogResult{}, err
	}
	if roles.Reviewer != "" {
		if _, err := s.validateRoleProfile(roles.Reviewer, workflow.RoleReviewer); err != nil {
			return AgentsCatalogResult{}, err
		}
	}
	cfg.DefaultRoles = roles
	if err := s.saveAgentConfig(cfg); err != nil {
		return AgentsCatalogResult{}, err
	}
	return s.ListAgents(ctx)
}
