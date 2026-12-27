package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

// ReadinessState 描述本机 Agent 的五态只读就绪诊断结果。
type ReadinessState string

const (
	ReadinessNotInstalled    ReadinessState = "not_installed"
	ReadinessFoundUnverified ReadinessState = "found_unverified"
	ReadinessProbedReady     ReadinessState = "probed_ready"
	ReadinessIncompatible    ReadinessState = "incompatible"
	ReadinessProbeError      ReadinessState = "probe_error"
)

// CapabilityState 描述单条 Agent 能力在当前探测阶段的可信状态。
type CapabilityState string

const (
	CapabilityUnknown     CapabilityState = "unknown"
	CapabilitySupported   CapabilityState = "supported"
	CapabilityUnsupported CapabilityState = "unsupported"
)

// AgentCapabilities 汇总探测期可确认与未验证的能力矩阵。
// 探测期绝不发起登录或付费会话，因此 Auth/Resume/EphemeralMCP 一律保持 unknown。
type AgentCapabilities struct {
	Version      CapabilityState `json:"version"`
	Resume       CapabilityState `json:"resume"`
	EphemeralMCP CapabilityState `json:"ephemeral_mcp"`
	StrictGuard  CapabilityState `json:"strict_guard"`
	Auth         CapabilityState `json:"auth"`
}

// AgentConfigSource 标识 Profile 的配置来源（外部原生配置严格只读）。
type AgentConfigSource string

const (
	AgentConfigSourceBuiltin        AgentConfigSource = "builtin"
	AgentConfigSourceFlowManaged    AgentConfigSource = "flow_managed"
	AgentConfigSourceNativeReadonly AgentConfigSource = "native_readonly"
)

// ProbeMetrics 记录单次探测的耗时、子进程数量与缓存命中情况。
type ProbeMetrics struct {
	DurationMs   int64     `json:"duration_ms"`
	ProcessCount int       `json:"process_count"`
	CacheHit     bool      `json:"cache_hit"`
	ProbedAt     time.Time `json:"probed_at,omitempty"`
}

// AgentDiagnostic 汇总面向 CLI 与原生桌面端的脱敏就绪诊断信息。
type AgentDiagnostic struct {
	State            ReadinessState    `json:"state"`
	Version          string            `json:"version,omitempty"`
	Protocol         Protocol          `json:"protocol"`
	ConfigSource     AgentConfigSource `json:"config_source"`
	ConfigPath       string            `json:"config_path,omitempty"`
	Capabilities     AgentCapabilities `json:"capabilities"`
	ActionableReason string            `json:"actionable_reason,omitempty"`
	NextStep         string            `json:"next_step,omitempty"`
	Metrics          ProbeMetrics      `json:"metrics"`
}

// ProbeOptions 控制 ProfileRegistry.ProbeDetailed 的有界只读探测行为。
type ProbeOptions struct {
	Runner       proc.Runner
	ForceRefresh bool
	Timeout      time.Duration
	Concurrency  int
	Platform     string
	ConfigPath   string
	Now          func() time.Time
}

const (
	defaultProbeTimeout = 2 * time.Second
	maxProbeConcurrency = 2
)

type cachedAgentProbe struct {
	fingerprint string
	state       ReadinessState
	version     string
	verCap      CapabilityState
	reason      string
	nextStep    string
	probedAt    time.Time
	expiresAt   time.Time
	spawned     bool
	cacheable   bool
}

var sensitiveArgFlagPattern = regexp.MustCompile(`(?i)(--(?:token|api[-_]?key|secret|password)\s*[= ]\s*)("[^"]*"|'[^']*'|[^\s"']+)`)

func isSensitiveFlagName(arg string) bool {
	lower := strings.ToLower(strings.TrimSpace(arg))
	switch lower {
	case "--token", "--api-key", "--api_key", "--secret", "--password":
		return true
	}
	return false
}

func collectProfileSecrets(p AgentProfile) []string {
	vals := proc.CollectSensitiveEnvValues(os.Environ())
	if len(p.Env) > 0 {
		envSlice := make([]string, 0, len(p.Env))
		for k, v := range p.Env {
			envSlice = append(envSlice, k+"="+v)
		}
		vals = append(vals, proc.CollectSensitiveEnvValues(envSlice)...)
	}
	for i := 0; i < len(p.Args); i++ {
		arg := p.Args[i]
		if k, v, ok := strings.Cut(arg, "="); ok && isSensitiveFlagName(k) && strings.TrimSpace(v) != "" {
			vals = append(vals, strings.TrimSpace(v))
			continue
		}
		if isSensitiveFlagName(arg) && i+1 < len(p.Args) && strings.TrimSpace(p.Args[i+1]) != "" {
			vals = append(vals, strings.TrimSpace(p.Args[i+1]))
			i++
		}
	}
	return vals
}

func redactDiagnosticText(p AgentProfile, s string) string {
	if s == "" {
		return ""
	}
	redactor := proc.NewSecretRedactor(collectProfileSecrets(p)...)
	out := redactor.Redact(s)
	return sensitiveArgFlagPattern.ReplaceAllString(out, "${1}"+proc.RedactedPlaceholder)
}

func computeProbeFingerprint(p AgentProfile, resolved string) string {
	var mtimeNano int64
	var size int64
	if info, err := os.Stat(resolved); err == nil {
		mtimeNano = info.ModTime().UnixNano()
		size = info.Size()
	}
	envKeys := make([]string, 0, len(p.Env))
	for k := range p.Env {
		envKeys = append(envKeys, k)
	}
	slices.Sort(envKeys)
	parts := []string{
		p.ID,
		p.Driver,
		string(p.Protocol),
		resolved,
		strconv.FormatInt(mtimeNano, 10),
		strconv.FormatInt(size, 10),
		p.Command,
		strings.Join(p.Args, "\x1f"),
		p.Model,
		strings.Join(envKeys, "\x1f"),
	}
	return strings.Join(parts, "\x00")
}

func strictGuardCapability(p AgentProfile, platform string) CapabilityState {
	if platform != "windows" {
		return CapabilityUnsupported
	}
	if p.Protocol != ProtocolACP && p.Driver != "acp" {
		return CapabilityUnsupported
	}
	if isOpenCodeProfile(p) && isOpenCodeReadOnlyOverridden(p) {
		return CapabilityUnsupported
	}
	return CapabilitySupported
}

func isTrustedCLIProbeProfile(p AgentProfile, builtin bool) bool {
	return builtin && p.Protocol == ProtocolCLI && (p.Driver == "codex" || p.Driver == "claude")
}

func validateCLIProbeVersion(driver, version string) bool {
	switch driver {
	case "codex":
		return isValidCodexVersion(version)
	case "claude":
		return isValidClaudeVersion(version)
	default:
		return false
	}
}

func (r *ProfileRegistry) InvalidateProbeCache() {
	r.probeMu.Lock()
	r.probeCache = make(map[string]cachedAgentProbe)
	r.probeMu.Unlock()
}

func (r *ProfileRegistry) getCachedAgentProbe(id, fp string, now time.Time) (cachedAgentProbe, bool) {
	r.probeMu.Lock()
	defer r.probeMu.Unlock()
	if r.probeCache == nil {
		return cachedAgentProbe{}, false
	}
	entry, ok := r.probeCache[id]
	if !ok || entry.fingerprint != fp || now.After(entry.expiresAt) {
		return cachedAgentProbe{}, false
	}
	return entry, true
}

func (r *ProfileRegistry) setCachedAgentProbe(id string, entry cachedAgentProbe) {
	r.probeMu.Lock()
	defer r.probeMu.Unlock()
	if r.probeCache == nil {
		r.probeCache = make(map[string]cachedAgentProbe)
	}
	r.probeCache[id] = entry
}

// ProbeDetailed 执行带指纹缓存、并发上限与脱敏诊断的只读 Agent 探测。
// 仅对内置可信 CLI（codex / claude）执行有界 `--version` 探测；内置 ACP 与自定义 Profile 零子进程启动。
func (r *ProfileRegistry) ProbeDetailed(ctx context.Context, opts ProbeOptions) []AgentAvailability {
	if ctx == nil {
		ctx = context.Background()
	}
	runner := opts.Runner
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 || concurrency > maxProbeConcurrency {
		concurrency = maxProbeConcurrency
	}
	platform := strings.TrimSpace(opts.Platform)
	if platform == "" {
		platform = runtime.GOOS
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	if opts.ForceRefresh {
		r.InvalidateProbeCache()
	}

	profiles := r.List()
	out := make([]AgentAvailability, len(profiles))
	type probeTask struct {
		idx      int
		profile  AgentProfile
		resolved string
		fp       string
	}
	var tasks []probeTask

	for i, p := range profiles {
		builtin := r.IsBuiltin(p.ID)
		now := nowFn()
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
		resolved, err := resolveProfileCommand(p)
		if err != nil {
			errText := redactDiagnosticText(p, err.Error())
			out[i] = AgentAvailability{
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
					NextStep:         "请确认已安装对应 Agent CLI 并加入 PATH，或检查自定义命令路径后重新探测。",
					Metrics:          ProbeMetrics{ProbedAt: now},
				},
			}
			continue
		}

		entry := AgentAvailability{
			Profile:      p,
			Available:    true,
			ResolvedPath: resolved,
			Diagnostic: &AgentDiagnostic{
				State:        ReadinessFoundUnverified,
				Protocol:     p.Protocol,
				ConfigSource: src,
				ConfigPath:   cfgPath,
				Capabilities: caps,
				Metrics:      ProbeMetrics{ProbedAt: now},
			},
		}
		if !isTrustedCLIProbeProfile(p, builtin) {
			if builtin {
				entry.Diagnostic.ActionableReason = "已发现可执行文件；ACP 守护进程探测期不自动启动。"
				entry.Diagnostic.NextStep = "创建会话或派工时将按需协商协议能力与认证状态。"
			} else {
				entry.Diagnostic.ActionableReason = "自定义 Profile 已定位可执行文件；出于安全边界不自动执行版本探测。"
				entry.Diagnostic.NextStep = "确认命令与参数来源可信后，可在会话中直接使用。"
			}
			out[i] = entry
			continue
		}

		fp := computeProbeFingerprint(p, resolved)
		if !opts.ForceRefresh {
			if cached, ok := r.getCachedAgentProbe(p.ID, fp, now); ok {
				entry.Diagnostic.State = cached.state
				entry.Diagnostic.Version = cached.version
				entry.Diagnostic.Capabilities.Version = cached.verCap
				entry.Diagnostic.ActionableReason = cached.reason
				entry.Diagnostic.NextStep = cached.nextStep
				entry.Diagnostic.Metrics = ProbeMetrics{
					DurationMs:   0,
					ProcessCount: 0,
					CacheHit:     true,
					ProbedAt:     cached.probedAt,
				}
				if cached.state == ReadinessProbeError || cached.state == ReadinessIncompatible {
					entry.Error = cached.reason
				}
				out[i] = entry
				continue
			}
		}

		out[i] = entry
		tasks = append(tasks, probeTask{idx: i, profile: p, resolved: resolved, fp: fp})
	}

	if len(tasks) == 0 {
		return out
	}

	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for _, task := range tasks {
		wg.Add(1)
		go func(t probeTask) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				started := nowFn()
				reason := redactDiagnosticText(t.profile, fmt.Sprintf("探测已取消：%v", ctx.Err()))
				d := out[t.idx].Diagnostic
				d.State = ReadinessProbeError
				d.Capabilities.Version = CapabilityUnknown
				d.ActionableReason = reason
				d.NextStep = "请稍后点击「重新探测」重试。"
				d.Metrics = ProbeMetrics{
					DurationMs:   0,
					ProcessCount: 0,
					CacheHit:     false,
					ProbedAt:     started,
				}
				out[t.idx].Error = reason
				return
			}

			started := nowFn()
			cached := runTrustedCLIProbe(ctx, runner, timeout, t.profile, t.resolved, t.fp, started)
			if cached.cacheable {
				r.setCachedAgentProbe(t.profile.ID, cached)
			}

			procs := 0
			if cached.spawned {
				procs = 1
			}
			d := out[t.idx].Diagnostic
			d.State = cached.state
			d.Version = cached.version
			d.Capabilities.Version = cached.verCap
			d.ActionableReason = cached.reason
			d.NextStep = cached.nextStep
			d.Metrics = ProbeMetrics{
				DurationMs:   nowFn().Sub(started).Milliseconds(),
				ProcessCount: procs,
				CacheHit:     false,
				ProbedAt:     cached.probedAt,
			}
			if cached.state == ReadinessProbeError || cached.state == ReadinessIncompatible {
				out[t.idx].Error = cached.reason
			}
		}(task)
	}
	wg.Wait()
	return out
}

func runTrustedCLIProbe(ctx context.Context, runner proc.Runner, timeout time.Duration, p AgentProfile, resolved, fp string, now time.Time) cachedAgentProbe {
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
		base.spawned = false
		base.reason = redactDiagnosticText(p, fmt.Sprintf("探测已取消：%v", err))
		base.nextStep = "请稍后点击「重新探测」重试。"
		return base
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	base.spawned = true
	res, err := runner.Run(probeCtx, proc.Spec{
		Path:           resolved,
		Args:           []string{"--version"},
		Env:            mergeProfileEnv(p.Env),
		Stdout:         &stdout,
		Stderr:         &stderr,
		CeilingTimeout: timeout,
		GracePeriod:    500 * time.Millisecond,
	})
	if err != nil || res.ExitCode != 0 {
		base.state = ReadinessProbeError
		detail := strings.TrimSpace(stderr.String())
		if detail == "" && err != nil {
			detail = err.Error()
		}
		if res.Fault == proc.FaultCeilingTimeout || errors.Is(err, proc.ErrCeiling) || errors.Is(err, context.DeadlineExceeded) {
			base.cacheable = false
			base.reason = redactDiagnosticText(p, fmt.Sprintf("版本探测超时（>%s）：%s", timeout, detail))
			base.nextStep = "请确认可执行文件响应正常（非交互式卡住）后重新探测。"
			return base
		}
		if res.Fault == proc.FaultCancelled || errors.Is(err, context.Canceled) {
			base.cacheable = false
			base.reason = redactDiagnosticText(p, fmt.Sprintf("版本探测已取消：%s", detail))
			base.nextStep = "请稍后点击「重新探测」重试。"
			return base
		}
		base.reason = redactDiagnosticText(p, fmt.Sprintf("版本探测失败（exit=%d）：%s", res.ExitCode, detail))
		base.nextStep = "请检查本机 CLI 安装完整性与执行权限后重新探测。"
		return base
	}

	rawVer := strings.TrimSpace(stdout.String())
	if !validateCLIProbeVersion(p.Driver, rawVer) {
		safeVer := redactDiagnosticText(p, rawVer)
		base.state = ReadinessIncompatible
		base.verCap = CapabilityUnsupported
		base.reason = fmt.Sprintf("版本输出不兼容：%q", safeVer)
		base.nextStep = fmt.Sprintf("请确认 %s 指向受支持的 %s CLI 可执行文件。", p.ID, p.Driver)
		return base
	}

	base.state = ReadinessProbedReady
	base.version = redactDiagnosticText(p, rawVer)
	base.verCap = CapabilitySupported
	return base
}
