package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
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

// ValidateProfile 校验 AgentProfile 字段完整性及 Protocol 与 Driver 的一致性。
func ValidateProfile(p AgentProfile) error {
	if !workflow.ValidProfileID(p.ID) {
		return fmt.Errorf("executor: Agent ID %q 格式无效（须以小写字母或数字开头，仅含小写字母、数字、-、_，长度不超过 64）", p.ID)
	}
	if p.Protocol != ProtocolACP && p.Protocol != ProtocolCLI {
		return fmt.Errorf("executor: Agent %q 协议 %q 无效（仅支持 acp 或 cli）", p.ID, p.Protocol)
	}
	if strings.TrimSpace(p.Command) == "" {
		return fmt.Errorf("executor: Agent %q 启动命令不能为空", p.ID)
	}
	switch p.Driver {
	case "acp", "codex", "claude", "cli-template":
	default:
		return fmt.Errorf("executor: Agent %q 驱动 %q 不受支持（支持 acp、codex、claude、cli-template）", p.ID, p.Driver)
	}
	if p.Protocol == ProtocolACP && p.Driver != "acp" {
		return fmt.Errorf("executor: Agent %q 使用标准 ACP 协议时，驱动必须为 acp（当前为 %q）", p.ID, p.Driver)
	}
	if p.Protocol == ProtocolCLI && p.Driver == "acp" {
		return fmt.Errorf("executor: Agent %q 使用命令行（CLI）协议时，驱动不能为 acp", p.ID)
	}
	if len(p.Roles) == 0 {
		return fmt.Errorf("executor: Agent %q 至少需要选择一个可用角色", p.ID)
	}
	for _, r := range p.Roles {
		if r != workflow.RolePlanner && r != workflow.RoleBuilder && r != workflow.RoleReviewer {
			return fmt.Errorf("executor: Agent %q 包含无效角色 %q", p.ID, r)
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

const maxConnectionTestTimeout = 5 * time.Second

// TestConnection 仅在用户主动触发时对单条 Profile 执行有界只读连接/版本检查（硬超时 5s）并更新缓存。
// 绝不启动常驻 ACP 守护进程、绝不修改外部全局配置、绝不读取凭据。
func (r *ProfileRegistry) TestConnection(ctx context.Context, id string, opts ProbeOptions) (AgentAvailability, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	p, err := r.Get(strings.TrimSpace(id))
	if err != nil {
		return AgentAvailability{}, err
	}
	builtin := r.IsBuiltin(p.ID)
	runner := opts.Runner
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	timeout := opts.Timeout
	if timeout <= 0 || timeout > maxConnectionTestTimeout {
		timeout = maxConnectionTestTimeout
	}
	platform := strings.TrimSpace(opts.Platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	started := nowFn()
	src := AgentConfigSourceBuiltin
	cfgPath := ""
	if !builtin {
		src = AgentConfigSourceFlowManaged
		cfgPath = redactDiagnosticText(p, opts.ConfigPath)
	}
	caps := AgentCapabilities{
		Version:      CapabilityUnknown,
		Resume:       CapabilityUnknown,
		EphemeralMCP: CapabilityUnknown,
		StrictGuard:  strictGuardCapability(p, platform),
		Auth:         CapabilityUnknown,
	}

	resolved, probeArgs, err := resolveConnectionTestInvocation(p)
	if err != nil {
		errText := redactDiagnosticText(p, err.Error())
		return AgentAvailability{
			Profile:   p,
			Available: false,
			Error:     errText,
			Diagnostic: &AgentDiagnostic{
				State:            ReadinessNotInstalled,
				Protocol:         p.Protocol,
				ConfigSource:     src,
				ConfigPath:       cfgPath,
				Capabilities:     caps,
				ActionableReason: fmt.Sprintf("未找到可执行文件：%s", errText),
				NextStep:         "请先安装对应 Agent 并加入 PATH，或检查启动命令路径。",
				Metrics:          ProbeMetrics{ProbedAt: started},
			},
		}, nil
	}

	fp := computeProbeFingerprint(p, resolved)
	var cached cachedAgentProbe
	if isTrustedCLIProbeProfile(p, builtin) {
		cached = runTrustedCLIProbe(ctx, runner, timeout, p, resolved, fp, started)
	} else {
		cached = runBoundedVersionCheck(ctx, runner, timeout, p, resolved, probeArgs, fp, started)
	}
	if cached.cacheable {
		r.setCachedAgentProbe(p.ID, cached)
	}

	procs := 0
	if cached.spawned {
		procs = 1
	}
	caps.Version = cached.verCap
	entry := AgentAvailability{
		Profile:      p,
		Available:    true,
		ResolvedPath: resolved,
		Diagnostic: &AgentDiagnostic{
			State:            cached.state,
			Version:          cached.version,
			Protocol:         p.Protocol,
			ConfigSource:     src,
			ConfigPath:       cfgPath,
			Capabilities:     caps,
			ActionableReason: cached.reason,
			NextStep:         cached.nextStep,
			Metrics: ProbeMetrics{
				DurationMs:   nowFn().Sub(started).Milliseconds(),
				ProcessCount: procs,
				CacheHit:     false,
				ProbedAt:     cached.probedAt,
			},
		},
	}
	if cached.state == ReadinessProbeError || cached.state == ReadinessIncompatible {
		entry.Error = cached.reason
	}
	return entry, nil
}

func resolveConnectionTestInvocation(p AgentProfile) (string, []string, error) {
	if p.Protocol == ProtocolACP || p.Driver == "acp" {
		bin, baseArgs, err := resolveACPInvocation(p)
		if err != nil {
			return "", nil, err
		}
		// 项目级 JS 适配器通过 node <script.js> 启动，仅附带脚本路径和 --version，绝不传递 acp 子命令。
		if len(baseArgs) > 0 && strings.HasSuffix(strings.ToLower(baseArgs[0]), ".js") && baseArgs[0] != p.Command {
			return bin, []string{baseArgs[0], "--version"}, nil
		}
		return bin, []string{"--version"}, nil
	}
	bin, err := resolveProfileCommand(p)
	if err != nil {
		return "", nil, err
	}
	return bin, []string{"--version"}, nil
}

func runBoundedVersionCheck(ctx context.Context, runner proc.Runner, timeout time.Duration, p AgentProfile, resolved string, args []string, fp string, now time.Time) cachedAgentProbe {
	base := cachedAgentProbe{
		fingerprint: fp,
		verCap:      CapabilityUnknown,
		probedAt:    now,
		expiresAt:   now.Add(cliProbeCacheTTL),
		cacheable:   true,
	}
	if err := ctx.Err(); err != nil {
		base.state = ReadinessProbeError
		base.cacheable = false
		base.reason = redactDiagnosticText(p, fmt.Sprintf("连接测试已取消：%v", err))
		base.nextStep = "请稍后重试。"
		return base
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	base.spawned = true
	res, err := runner.Run(probeCtx, proc.Spec{
		Path:           resolved,
		Args:           args,
		Env:            mergeProfileEnv(p.Env),
		Stdout:         &stdout,
		Stderr:         &stderr,
		CeilingTimeout: timeout,
		GracePeriod:    500 * time.Millisecond,
	})
	if err != nil || res.ExitCode != 0 {
		base.state = ReadinessProbeError
		base.cacheable = false
		detail := strings.TrimSpace(stderr.String())
		if detail == "" && err != nil {
			detail = err.Error()
		}
		if res.Fault == proc.FaultCeilingTimeout || errors.Is(err, proc.ErrCeiling) || errors.Is(err, context.DeadlineExceeded) {
			base.reason = redactDiagnosticText(p, fmt.Sprintf("连接测试超时（>%s）：%s", timeout, detail))
			base.nextStep = "请确认可执行文件可响应 --version 且未卡在交互提示。"
			return base
		}
		if res.Fault == proc.FaultCancelled || errors.Is(err, context.Canceled) {
			base.reason = redactDiagnosticText(p, fmt.Sprintf("连接测试已取消：%s", detail))
			base.nextStep = "请稍后重试。"
			return base
		}
		base.reason = redactDiagnosticText(p, fmt.Sprintf("只读版本检查未通过（exit=%d）：%s", res.ExitCode, detail))
		base.nextStep = "该 Agent 可能不支持 --version 参数；可在首次对话时直接验证。"
		return base
	}

	rawVer := strings.TrimSpace(stdout.String())
	if rawVer == "" {
		base.state = ReadinessFoundUnverified
		base.reason = "已完成只读检查，但未返回版本号。"
		base.nextStep = "首次使用时将按需协商协议能力与登录状态。"
		return base
	}
	if idx := strings.IndexByte(rawVer, '\n'); idx >= 0 {
		rawVer = strings.TrimSpace(rawVer[:idx])
	}
	base.state = ReadinessProbedReady
	base.version = redactDiagnosticText(p, rawVer)
	base.verCap = CapabilitySupported
	base.reason = "只读版本检查已通过。"
	return base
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
