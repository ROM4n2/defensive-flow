package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// Protocol 定义 Agent 执行通道协议类型。
type Protocol string

const (
	ProtocolACP Protocol = "acp"
	ProtocolCLI Protocol = "cli"
)

// PermissionMode 定义控制面赋予单次角色调用的协议层权限边界。
type PermissionMode string

const (
	PermReadOnly      PermissionMode = "read_only"
	PermNativeShell   PermissionMode = "native_shell"
	PermWorktreeWrite PermissionMode = "worktree_write"
)

// AgentProfile 描述一个可注册、可探测、可按角色调度的异构 Agent 配置项。
type AgentProfile struct {
	ID          string            `json:"id"`
	Label       string            `json:"label"`
	Protocol    Protocol          `json:"protocol"`
	Driver      string            `json:"driver"`
	Command     string            `json:"command"`
	Args        []string          `json:"args,omitempty"`
	Model       string            `json:"model,omitempty"`
	Roles       []workflow.Role   `json:"roles"`
	Env         map[string]string `json:"env,omitempty"`
	AuthEnvKeys []string          `json:"auth_env_keys,omitempty"`
}

// SupportsRole 检查 Profile 是否声明允许担任指定角色。
func (p AgentProfile) SupportsRole(role workflow.Role) bool {
	return slices.Contains(p.Roles, role)
}

// AgentAvailability 描述本机只读探测到的 Profile 可用性与脱敏诊断摘要。
type AgentAvailability struct {
	Profile      AgentProfile     `json:"profile"`
	Available    bool             `json:"available"`
	ResolvedPath string           `json:"resolved_path,omitempty"`
	Error        string           `json:"error,omitempty"`
	Diagnostic   *AgentDiagnostic `json:"diagnostic,omitempty"`
}

// InvokeRequest 描述一次角色感知的无状态 Agent 调用。
type InvokeRequest struct {
	Role           workflow.Role
	Profile        AgentProfile
	WorkDir        string
	Permission     PermissionMode
	Prompt             string
	Attachments        []workflow.PromptAttachment
	AllowedScope       []string
	DiagnosticLog  io.Writer
	OnEvent        StreamHandler
	IdleTimeout    time.Duration
	CeilingTimeout time.Duration
	BaseSHA        string
	CandidateSHA   string
	SessionID          string
	PersistSession     bool
	DenyWrites         bool
	Guard              *StrictGuardConfig
	PermissionPrompter PermissionPrompter
}

func (r InvokeRequest) effectivePermission() PermissionMode {
	if r.Permission != "" {
		return r.Permission
	}
	if r.Role == workflow.RoleBuilder {
		return PermWorktreeWrite
	}
	return PermReadOnly
}

// MCPServerEndpoint 描述按会话注入到 ACP 后端的临时或外部 MCP 端点（stdio / http / sse）。
type MCPServerEndpoint struct {
	Name      string            `json:"name"`
	Transport string            `json:"transport,omitempty"`
	URL       string            `json:"url,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
}

// RuntimeContainmentInfo 描述会话或单轮调用实际生效的只读隔离与能力协商状态。
type RuntimeContainmentInfo struct {
	Mode            string   `json:"mode,omitempty"`
	Sandbox         string   `json:"sandbox,omitempty"`
	ResumeSupported bool     `json:"resume_supported,omitempty"`
	MCPAttached     bool     `json:"mcp_attached,omitempty"`
	Warnings        []string `json:"warnings,omitempty"`
}

// InvokeResult 返回单次调用的文本产出与协议层观测统计。
type InvokeResult struct {
	Text           string
	ToolEvents     int
	DeniedRequests int
	Version        string
	SessionID      string
	Containment    *RuntimeContainmentInfo
	Compaction     *workflow.CompactionEvent
	StopReason     string
	GuardPaused    bool
	GuardStats     *GuardStats
}

// Invoker 抽象角色感知的统一执行器插槽。
type Invoker interface {
	Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error)
}

// DefaultProfiles 返回内置默认异构 AgentProfile 列表（含 ACP 与 CLI 双通道）。
func DefaultProfiles() []AgentProfile {
	allRoles := []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer}
	return []AgentProfile{
		{
			ID:       "agy-acp",
			Label:    "Antigravity (ACP)",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "agy",
			Args:     []string{"acp"},
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "opencode-acp",
			Label:    "OpenCode (ACP --pure)",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "opencode",
			Args:     []string{"acp", "--pure"},
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "codex-acp",
			Label:    "Codex (ACP)",
			Protocol: ProtocolACP,
			Driver:   "acp",
			Command:  "codex-acp",
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "codex-cli",
			Label:    "Codex CLI",
			Protocol: ProtocolCLI,
			Driver:   "codex",
			Command:  "codex",
			Roles:    slices.Clone(allRoles),
		},
		{
			ID:       "claude-cli",
			Label:    "Claude Code CLI",
			Protocol: ProtocolCLI,
			Driver:   "claude",
			Command:  "claude",
			Roles:    slices.Clone(allRoles),
		},
	}
}

// ProfileRegistry 管理已注册的 AgentProfile 配置，支持加载只读外部扩展与本机可用性探测。
type ProfileRegistry struct {
	mu         sync.RWMutex
	profiles   map[string]AgentProfile
	builtins   map[string]bool
	probeMu    sync.Mutex
	probeCache map[string]cachedAgentProbe
}

// NewProfileRegistry 创建并注册指定 Profile 集合。
func NewProfileRegistry(profiles ...AgentProfile) *ProfileRegistry {
	reg := &ProfileRegistry{
		profiles: make(map[string]AgentProfile, len(profiles)),
		builtins: make(map[string]bool),
	}
	for _, p := range profiles {
		_ = reg.Register(p)
	}
	return reg
}

// DefaultProfileRegistry 返回包含内置默认 Profile 的注册表。
func DefaultProfileRegistry() *ProfileRegistry {
	defaults := DefaultProfiles()
	reg := NewProfileRegistry(defaults...)
	reg.mu.Lock()
	for _, p := range defaults {
		reg.builtins[p.ID] = true
	}
	reg.mu.Unlock()
	return reg
}

// ValidateProfile 校验 AgentProfile 字段完整性。
func ValidateProfile(p AgentProfile) error {
	if !workflow.ValidProfileID(p.ID) {
		return fmt.Errorf("executor: invalid profile id %q", p.ID)
	}
	if p.Protocol != ProtocolACP && p.Protocol != ProtocolCLI {
		return fmt.Errorf("executor: invalid protocol %q for %s", p.Protocol, p.ID)
	}
	if strings.TrimSpace(p.Command) == "" {
		return fmt.Errorf("executor: empty command for profile %s", p.ID)
	}
	switch p.Driver {
	case "acp", "codex", "claude", "cli-template":
	default:
		return fmt.Errorf("executor: unsupported driver %q for profile %s", p.Driver, p.ID)
	}
	if len(p.Roles) == 0 {
		return fmt.Errorf("executor: profile %s must declare at least one role", p.ID)
	}
	for _, r := range p.Roles {
		if r != workflow.RolePlanner && r != workflow.RoleBuilder && r != workflow.RoleReviewer {
			return fmt.Errorf("executor: invalid role %q for profile %s", r, p.ID)
		}
	}
	return nil
}

// Register 注册一个新的 AgentProfile；非法或重名返回错误。
func (r *ProfileRegistry) Register(p AgentProfile) error {
	if err := ValidateProfile(p); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.profiles[p.ID]; exists {
		return fmt.Errorf("executor: profile %q already registered", p.ID)
	}
	r.profiles[p.ID] = cloneProfile(p)
	return nil
}

// IsBuiltin 判断指定 ID 是否为内置默认 Profile。
func (r *ProfileRegistry) IsBuiltin(id string) bool {
	r.mu.RLock()
	builtin := r.builtins[id]
	r.mu.RUnlock()
	return builtin
}

// Upsert 新增或覆盖更新一个 AgentProfile。
func (r *ProfileRegistry) Upsert(p AgentProfile) error {
	if err := ValidateProfile(p); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.profiles[p.ID] = cloneProfile(p)
	return nil
}

// Delete 删除指定的自定义 AgentProfile；拒绝删除内置或不存在的条目。
func (r *ProfileRegistry) Delete(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.builtins[id] {
		return fmt.Errorf("executor: cannot delete builtin profile %q", id)
	}
	if _, exists := r.profiles[id]; !exists {
		return fmt.Errorf("executor: unknown agent profile %q", id)
	}
	delete(r.profiles, id)
	return nil
}

func cloneProfile(p AgentProfile) AgentProfile {
	cp := p
	cp.Args = slices.Clone(p.Args)
	cp.Roles = slices.Clone(p.Roles)
	if p.Env != nil {
		cp.Env = make(map[string]string, len(p.Env))
		for k, v := range p.Env {
			cp.Env[k] = v
		}
	}
	return cp
}

// Get 按 ID 查询已注册 Profile。
func (r *ProfileRegistry) Get(id string) (AgentProfile, error) {
	r.mu.RLock()
	p, ok := r.profiles[id]
	r.mu.RUnlock()
	if !ok {
		return AgentProfile{}, fmt.Errorf("executor: unknown agent profile %q", id)
	}
	return p, nil
}

// List 返回按 ID 字典序排列的所有 Profile 副本。
func (r *ProfileRegistry) List() []AgentProfile {
	r.mu.RLock()
	ids := make([]string, 0, len(r.profiles))
	for id := range r.profiles {
		ids = append(ids, id)
	}
	out := make([]AgentProfile, 0, len(ids))
	slices.Sort(ids)
	for _, id := range ids {
		out = append(out, r.profiles[id])
	}
	r.mu.RUnlock()
	return out
}

// LoadExtraProfiles 从只读 JSON 文件追加用户自定义 Profile（如后续 CodeBuddy CLI/ACP）。
func (r *ProfileRegistry) LoadExtraProfiles(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var extras []AgentProfile
	if err := json.Unmarshal(data, &extras); err != nil {
		return fmt.Errorf("executor: parse extra profiles %s: %w", path, err)
	}
	for _, p := range extras {
		if err := r.Register(p); err != nil {
			return err
		}
	}
	return nil
}

// Probe 只读探测所有已注册 Profile 在本机（含驱动专属默认安装位置）的可用性与诊断摘要。
func (r *ProfileRegistry) Probe(ctx context.Context) []AgentAvailability {
	return r.ProbeDetailed(ctx, ProbeOptions{})
}

func resolveProfileCommand(p AgentProfile) (string, error) {
	if p.Protocol == ProtocolACP || p.Driver == "acp" {
		bin, _, err := resolveACPInvocation(p)
		return bin, err
	}
	switch p.Driver {
	case "claude":
		return claudeBinary(p.Command)
	case "codex":
		return codexBinary(p.Command)
	default:
		return resolveCommandPath(p.Command)
	}
}

func resolveCommandPath(command string) (string, error) {
	if filepath.IsAbs(command) {
		info, err := os.Stat(command)
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return "", fmt.Errorf("command path is a directory: %s", command)
		}
		return command, nil
	}
	return proc.CachedLookPath(command)
}

func mergeProfileEnv(extra map[string]string) []string {
	if len(extra) == 0 {
		return nil
	}
	env := os.Environ()
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

func filterProfileEnv(profile AgentProfile, extra map[string]string, strict bool) []string {
	if strict || len(profile.AuthEnvKeys) > 0 {
		return proc.FilterExecutorEnv(os.Environ(), profile.AuthEnvKeys, extra)
	}
	return mergeProfileEnv(extra)
}

// RoleRouter 按 AgentProfile.Driver 与 Protocol 分派调用到对应驱动。
type RoleRouter struct {
	acp         *ACPDriver
	codex       *Codex
	claude      *Claude
	cliTemplate *CLITemplate
}

// NewRoleRouter 创建统一的多协议角色调用路由器。
func NewRoleRouter(runner proc.Runner, starter proc.Starter) *RoleRouter {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	if starter == nil {
		starter = proc.NewOSStarter()
	}
	return &RoleRouter{
		acp:         NewACPDriver(starter),
		codex:       NewCodex(runner),
		claude:      NewClaude(runner),
		cliTemplate: NewCLITemplate(runner),
	}
}

func (r *RoleRouter) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	if err := PreflightStrictGuard(req); err != nil {
		return InvokeResult{}, err
	}
	if req.Profile.Protocol == ProtocolACP || req.Profile.Driver == "acp" {
		return r.acp.Invoke(ctx, req)
	}
	switch req.Profile.Driver {
	case "codex":
		return r.codex.Invoke(ctx, req)
	case "claude":
		return r.claude.Invoke(ctx, req)
	case "cli-template":
		return r.cliTemplate.Invoke(ctx, req)
	default:
		return InvokeResult{}, fmt.Errorf("executor: unsupported driver %q for profile %q", req.Profile.Driver, req.Profile.ID)
	}
}
