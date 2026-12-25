package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// 严格权限守卫的永久错误哨兵（永不触发备用通道重试或静默降级）。
var (
	ErrUnsupportedStrictGuard = errors.New("unsupported_strict_guard")
	ErrGuardInitFailed        = errors.New("guard_init_failed")
	ErrPermissionDenied       = errors.New("permission_denied")
	ErrCapabilityRevoked      = errors.New("capability_revoked")
	ErrGuardPaused            = errors.New("guard_paused")
)

// GuardOperation 描述进入统一三态裁决器的一笔受保护操作。
type GuardOperation struct {
	Operation          string
	TargetPath         string
	ToolCall           *acp.ToolCallUpdate
	InputTrustBoundary workflow.InputTrustBoundary
	Write              bool
	IsCoordinatorMCP   bool
}

// GuardAskRequest 是进入人工例外确认（Ask）的精简请求负载。
type GuardAskRequest struct {
	TributaryID   string
	AttemptID     string
	Operation     string
	TargetPath    string
	Reason        string
	PolicyVersion string
}

// GuardAskResponse 描述人工例外确认的结果。
type GuardAskResponse struct {
	Allowed     bool
	ApprovalRef string
	Reason      string
}

// GuardEvalResult 返回统一三态裁决结果。
type GuardEvalResult struct {
	Decision    workflow.GuardDecision
	Reason      string
	ApprovalRef string
	Err         error
}

// GuardStats 汇总单次尝试的确定性裁决观测统计。
type GuardStats struct {
	AllowCount   int64 `json:"allow_count"`
	AskCount     int64 `json:"ask_count"`
	DenyCount    int64 `json:"deny_count"`
	MaxLatencyMs int64 `json:"max_latency_ms"`
}

// StrictGuardConfig 配置严格权限守卫与运行时撤权/健康检查回调。
type StrictGuardConfig struct {
	Mode            workflow.GuardMode
	Platform        string // 为空时默认 runtime.GOOS；测试可注入
	TributaryID     string
	AttemptID       string
	Charter         *workflow.ExecutionCharter
	PolicyVersion   string
	InitCheck       func() error
	HealthCheck     func() error
	RevocationCheck func(capability, targetPath, policyVersion string) bool
	AskHandler      func(ctx context.Context, req GuardAskRequest) (GuardAskResponse, error)
	IsAskEligible   func(op GuardOperation) bool
	OnDecision      func(rec workflow.GuardDecisionRecord)
	OnPaused        func(reason string)
	ExtraReadRoots  []string
	Redactor        *proc.SecretRedactor
}

func (c *StrictGuardConfig) isStrict() bool {
	return c != nil && c.Mode == workflow.GuardModeStrict
}

func (c *StrictGuardConfig) platform() string {
	if c != nil && strings.TrimSpace(c.Platform) != "" {
		return strings.ToLower(strings.TrimSpace(c.Platform))
	}
	return runtime.GOOS
}

func (c *StrictGuardConfig) policyVersion() string {
	if c != nil && strings.TrimSpace(c.PolicyVersion) != "" {
		return strings.TrimSpace(c.PolicyVersion)
	}
	return workflow.DefaultPolicyVersion
}

func (c *StrictGuardConfig) redactor() *proc.SecretRedactor {
	if c != nil && c.Redactor != nil {
		return c.Redactor
	}
	return proc.DefaultEnvRedactor()
}

// PreflightStrictGuard 在任何子进程启动前验证平台、协议、只读策略完整性与守卫健康态。
// 任意不满足项均以永久错误拒绝启动，零静默降级。
func PreflightStrictGuard(req InvokeRequest) error {
	cfg := req.Guard
	if !cfg.isStrict() {
		return nil
	}
	if plat := cfg.platform(); plat != "windows" {
		return fmt.Errorf("%w: strict mode v1 supports windows + acp only (got platform %q)", ErrUnsupportedStrictGuard, plat)
	}
	if req.Profile.Protocol != ProtocolACP && req.Profile.Driver != "acp" {
		return fmt.Errorf("%w: strict mode v1 supports acp only (got protocol %q driver %q)", ErrUnsupportedStrictGuard, req.Profile.Protocol, req.Profile.Driver)
	}
	if req.Role == workflow.RoleReviewer && req.effectivePermission() != PermReadOnly {
		return fmt.Errorf("%w: reviewer requires read_only permission mode (got %q)", ErrGuardInitFailed, req.effectivePermission())
	}
	if req.effectivePermission() == PermReadOnly && isOpenCodeProfile(req.Profile) && isOpenCodeReadOnlyOverridden(req.Profile) {
		return fmt.Errorf("%w: OPENCODE_CONFIG_CONTENT overrides built-in read-only policy", ErrGuardInitFailed)
	}
	if cfg.Charter != nil {
		if err := workflow.ValidateExecutionCharter(*cfg.Charter); err != nil {
			return fmt.Errorf("%w: invalid execution charter: %v", ErrGuardInitFailed, err)
		}
	}
	if cfg.InitCheck != nil {
		if err := cfg.InitCheck(); err != nil {
			return fmt.Errorf("%w: %v", ErrGuardInitFailed, err)
		}
	}
	if cfg.HealthCheck != nil {
		if err := cfg.HealthCheck(); err != nil {
			return fmt.Errorf("%w: health check failed before start: %v", ErrGuardInitFailed, err)
		}
	}
	return nil
}

// StrictGuard 是面向单次严格模式尝试的有状态三态权限裁决器。
type StrictGuard struct {
	cfg *StrictGuardConfig

	mu           sync.Mutex
	paused       bool
	pauseReason  string
	pauseNotified bool
	seq          atomic.Int64
	allowCount   atomic.Int64
	askCount     atomic.Int64
	denyCount    atomic.Int64
	maxLatencyMs atomic.Int64
}

// NewStrictGuard 仅在 cfg.Mode == strict 时构造活跃守卫；否则返回 nil（标准快通道）。
func NewStrictGuard(cfg *StrictGuardConfig) *StrictGuard {
	if !cfg.isStrict() {
		return nil
	}
	return &StrictGuard{cfg: cfg}
}

// IsPaused 返回当前守卫是否已因运行中健康检查失败进入暂停态。
func (g *StrictGuard) IsPaused() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.paused
}

// Stats 返回当前守卫累积的确定性裁决统计。
func (g *StrictGuard) Stats() GuardStats {
	if g == nil {
		return GuardStats{}
	}
	return GuardStats{
		AllowCount:   g.allowCount.Load(),
		AskCount:     g.askCount.Load(),
		DenyCount:    g.denyCount.Load(),
		MaxLatencyMs: g.maxLatencyMs.Load(),
	}
}

// Redact 使用守卫绑定的确定性脱敏器清洗文本。
func (g *StrictGuard) Redact(s string) string {
	if g == nil {
		return s
	}
	return g.cfg.redactor().Redact(s)
}

// RedactBytes 使用守卫绑定的确定性脱敏器清洗字节切片。
func (g *StrictGuard) RedactBytes(b []byte) []byte {
	if g == nil {
		return b
	}
	return g.cfg.redactor().RedactBytes(b)
}

// Evaluate 对单个受保护操作执行统一 Allow / Ask / Deny 三态裁决与撤权/健康复核。
func (g *StrictGuard) Evaluate(ctx context.Context, req InvokeRequest, op GuardOperation) GuardEvalResult {
	start := time.Now()
	trust := op.InputTrustBoundary
	if trust == "" {
		trust = workflow.TrustSystem
	}
	finish := func(res GuardEvalResult, isAsk bool) GuardEvalResult {
		elapsedMs := time.Since(start).Milliseconds()
		g.recordStats(res.Decision, isAsk, elapsedMs)
		g.emitDecision(op, trust, res, elapsedMs)
		return res
	}

	// 1. 已暂停或运行中守卫健康检查失败 -> 立即阻断并触发暂停回调。
	if paused, reason := g.checkHealth(); paused {
		return finish(GuardEvalResult{
			Decision: workflow.GuardDecisionDeny,
			Reason:   reason,
			Err:      fmt.Errorf("%w: %s", ErrGuardPaused, reason),
		}, false)
	}

	// 2. 校验输入信任边界枚举合法性。
	if !workflow.ValidInputTrustBoundary(trust) {
		return finish(GuardEvalResult{
			Decision: workflow.GuardDecisionDeny,
			Reason:   fmt.Sprintf("unknown input trust boundary %q", trust),
			Err:      fmt.Errorf("%w: unknown input trust boundary %q", ErrPermissionDenied, trust),
		}, false)
	}

	// 3. 硬禁用能力（终端、Elicitation）。
	if op.Operation == "create_terminal" || op.Operation == "create_elicitation" {
		return finish(GuardEvalResult{
			Decision: workflow.GuardDecisionDeny,
			Reason:   op.Operation + " disabled by strict guard",
			Err:      fmt.Errorf("%w: %s disabled by strict guard", ErrPermissionDenied, op.Operation),
		}, false)
	}

	// 4. Reviewer 强制只读边界：严禁写入与协调者 MCP（dispatch_tributary / list_tributaries）。
	if req.Role == workflow.RoleReviewer {
		if op.Write || op.Operation == "write_file" {
			return finish(GuardEvalResult{
				Decision: workflow.GuardDecisionDeny,
				Reason:   "reviewer strict read-only denies write operations",
				Err:      fmt.Errorf("%w: reviewer strict read-only denies write", ErrPermissionDenied),
			}, false)
		}
		if op.IsCoordinatorMCP || (op.ToolCall != nil && isAllowedCoordinatorMCPTool(*op.ToolCall)) {
			return finish(GuardEvalResult{
				Decision: workflow.GuardDecisionDeny,
				Reason:   "reviewer strict read-only denies coordinator MCP tools",
				Err:      fmt.Errorf("%w: reviewer strict read-only denies coordinator MCP", ErrPermissionDenied),
			}, false)
		}
	}

	// 5. 撤权表复核（每次操作必查，防止旧授权或外部缓存复活）。
	policyVer := g.cfg.policyVersion()
	if g.cfg.RevocationCheck != nil && g.cfg.RevocationCheck(op.Operation, op.TargetPath, policyVer) {
		return finish(GuardEvalResult{
			Decision: workflow.GuardDecisionDeny,
			Reason:   fmt.Sprintf("capability %q revoked under policy %s", op.Operation, policyVer),
			Err:      fmt.Errorf("%w: %s revoked", ErrCapabilityRevoked, op.Operation),
		}, false)
	}

	// 6. 基础边界与范围判定。
	allowed, reason, askBlocked := g.checkBasePolicy(req, op)
	if allowed {
		return finish(GuardEvalResult{
			Decision: workflow.GuardDecisionAllow,
			Reason:   reason,
		}, false)
	}

	// 7. 不可信输入边界（external_text / handoff_context）严禁提权或触发审批绕路。
	if workflow.IsUntrustedInputBoundary(trust) {
		return finish(GuardEvalResult{
			Decision: workflow.GuardDecisionDeny,
			Reason:   fmt.Sprintf("untrusted input boundary %q cannot escalate privilege: %s", trust, reason),
			Err:      fmt.Errorf("%w: untrusted input cannot escalate: %s", ErrPermissionDenied, reason),
		}, false)
	}

	// 8. 仅明确列入例外规则且非硬红线（.git/symlink/Reviewer写）的操作进入 Ask。
	if !askBlocked && g.cfg.IsAskEligible != nil && g.cfg.IsAskEligible(op) {
		if g.cfg.AskHandler == nil {
			return finish(GuardEvalResult{
				Decision: workflow.GuardDecisionDeny,
				Reason:   "approval required but no ask handler configured (fail-closed)",
				Err:      fmt.Errorf("%w: approval required with no handler", ErrPermissionDenied),
			}, true)
		}
		if ctx == nil {
			ctx = context.Background()
		}
		resp, err := g.cfg.AskHandler(ctx, GuardAskRequest{
			TributaryID:   g.cfg.TributaryID,
			AttemptID:     g.cfg.AttemptID,
			Operation:     op.Operation,
			TargetPath:    op.TargetPath,
			Reason:        reason,
			PolicyVersion: policyVer,
		})
		if err != nil {
			return finish(GuardEvalResult{
				Decision: workflow.GuardDecisionDeny,
				Reason:   "approval cancelled or failed: " + err.Error(),
				Err:      fmt.Errorf("%w: approval failed: %v", ErrPermissionDenied, err),
			}, true)
		}
		if resp.Allowed {
			return finish(GuardEvalResult{
				Decision:    workflow.GuardDecisionAllow,
				Reason:      firstNonEmpty(resp.Reason, "approved once by operator"),
				ApprovalRef: resp.ApprovalRef,
			}, true)
		}
		return finish(GuardEvalResult{
			Decision: workflow.GuardDecisionDeny,
			Reason:   firstNonEmpty(resp.Reason, "denied by operator"),
			Err:      fmt.Errorf("%w: %s", ErrPermissionDenied, firstNonEmpty(resp.Reason, "denied by operator")),
		}, true)
	}

	return finish(GuardEvalResult{
		Decision: workflow.GuardDecisionDeny,
		Reason:   reason,
		Err:      fmt.Errorf("%w: %s", ErrPermissionDenied, reason),
	}, false)
}

func (g *StrictGuard) checkBasePolicy(req InvokeRequest, op GuardOperation) (allowed bool, reason string, askBlocked bool) {
	switch op.Operation {
	case "read_file":
		if _, err := isReadPathAllowed(req.WorkDir, g.cfg.ExtraReadRoots, op.TargetPath); err != nil {
			msg := err.Error()
			return false, msg, isHardPathBlock(msg)
		}
		return true, "read path within allowed root", false
	case "write_file":
		if req.effectivePermission() != PermWorktreeWrite {
			return false, "write denied: read-only role", true
		}
		if _, err := isPathAllowed(req.WorkDir, req.AllowedScope, op.TargetPath, true); err != nil {
			msg := err.Error()
			return false, msg, isHardPathBlock(msg)
		}
		return true, "write path within allowed scope", false
	default:
		if op.ToolCall != nil {
			ok, msg := evaluatePermissionForRole(req, *op.ToolCall, g.cfg.ExtraReadRoots)
			return ok, msg, isHardPathBlock(msg) || (req.Role == workflow.RoleReviewer && strings.Contains(msg, "denies"))
		}
		return false, "unknown strict operation: " + op.Operation, true
	}
}

func isHardPathBlock(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, ".git") || strings.Contains(lower, "dangling symlink")
}

func isReadPathAllowed(workDir string, extraRoots []string, target string) (string, error) {
	if resolved, err := isPathAllowed(workDir, nil, target, false); err == nil {
		return resolved, nil
	} else {
		firstErr := err
		for _, root := range extraRoots {
			if strings.TrimSpace(root) == "" {
				continue
			}
			if resolved, rerr := isPathAllowed(root, nil, target, false); rerr == nil {
				return resolved, nil
			}
		}
		return "", firstErr
	}
}

func (g *StrictGuard) checkHealth() (bool, string) {
	g.mu.Lock()
	if g.paused {
		r := g.pauseReason
		g.mu.Unlock()
		return true, r
	}
	g.mu.Unlock()

	if g.cfg.HealthCheck == nil {
		return false, ""
	}
	if err := g.cfg.HealthCheck(); err != nil {
		reason := "guard health failure: " + err.Error()
		var notify func(string)
		g.mu.Lock()
		if !g.paused {
			g.paused = true
			g.pauseReason = reason
		}
		if !g.pauseNotified {
			g.pauseNotified = true
			notify = g.cfg.OnPaused
		}
		g.mu.Unlock()
		if notify != nil {
			notify(reason)
		}
		return true, reason
	}
	return false, ""
}

func (g *StrictGuard) recordStats(decision workflow.GuardDecision, isAsk bool, elapsedMs int64) {
	switch decision {
	case workflow.GuardDecisionAllow:
		g.allowCount.Add(1)
	case workflow.GuardDecisionDeny:
		g.denyCount.Add(1)
	}
	if isAsk {
		g.askCount.Add(1)
	}
	for {
		cur := g.maxLatencyMs.Load()
		if elapsedMs <= cur || g.maxLatencyMs.CompareAndSwap(cur, elapsedMs) {
			break
		}
	}
}

func (g *StrictGuard) emitDecision(op GuardOperation, trust workflow.InputTrustBoundary, res GuardEvalResult, elapsedMs int64) {
	if g.cfg.OnDecision == nil {
		return
	}
	redactor := g.cfg.redactor()
	tribID := firstNonEmpty(g.cfg.TributaryID, "unknown")
	attemptID := firstNonEmpty(g.cfg.AttemptID, "att-0")
	rec := workflow.GuardDecisionRecord{
		RecordID:           fmt.Sprintf("dec-%d", g.seq.Add(1)),
		TributaryID:        tribID,
		AttemptID:          attemptID,
		PolicyVersion:      g.cfg.policyVersion(),
		Operation:          op.Operation,
		TargetPath:         redactor.Redact(op.TargetPath),
		InputTrustBoundary: trust,
		Decision:           res.Decision,
		Reason:             redactor.Redact(res.Reason),
		ApprovalRef:        res.ApprovalRef,
		DurationMs:         elapsedMs,
		DecidedAt:          time.Now().UTC(),
	}
	g.cfg.OnDecision(rec)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// isOpenCodeReadOnlyOverridden 检查宿主或 Profile 是否覆盖了 OPENCODE_CONFIG_CONTENT，
// 防止外部变量劫持进程内只读策略。
func isOpenCodeReadOnlyOverridden(profile AgentProfile) bool {
	if val, ok := profile.Env["OPENCODE_CONFIG_CONTENT"]; ok && val != openCodeReadOnlyConfigJSON {
		return true
	}
	if val, ok := os.LookupEnv("OPENCODE_CONFIG_CONTENT"); ok && strings.TrimSpace(val) != "" && val != openCodeReadOnlyConfigJSON {
		return true
	}
	return false
}
