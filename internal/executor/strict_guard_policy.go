package executor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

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

// canonicalPathForRevocation 将目标路径尽量归一化为相对 workDir 的 POSIX 路径，
// 防止绝对路径、.. 或大小写差异绕过后端撤权表。
func canonicalPathForRevocation(workDir, target string) string {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return ""
	}
	if strings.TrimSpace(workDir) != "" {
		if absWork, err := filepath.Abs(workDir); err == nil {
			realWork, rErr := filepath.EvalSymlinks(absWork)
			if rErr != nil {
				realWork = filepath.Clean(absWork)
			}
			absTarget := trimmed
			if !filepath.IsAbs(absTarget) {
				absTarget = filepath.Join(realWork, absTarget)
			}
			realTarget, tErr := evalDeepestExisting(filepath.Clean(absTarget))
			if tErr != nil {
				realTarget = filepath.Clean(absTarget)
			}
			if rel, relErr := filepath.Rel(realWork, realTarget); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
				return filepath.ToSlash(rel)
			}
		}
	}
	return filepath.ToSlash(filepath.Clean(trimmed))
}

// checkAskApprovedReadSafety 对人工 Ask 放行的工作树外读取仍执行 .git 与悬空 symlink 硬拦截，
// 且相对路径一律基于 workDir 而非宿主进程 CWD 解析。
func checkAskApprovedReadSafety(workDir, target string) (string, error) {
	if strings.TrimSpace(target) == "" {
		return "", fmt.Errorf("empty target path")
	}
	resolvedInput := target
	if !filepath.IsAbs(resolvedInput) && strings.TrimSpace(workDir) != "" {
		resolvedInput = filepath.Join(workDir, resolvedInput)
	}
	absTarget, err := filepath.Abs(resolvedInput)
	if err != nil {
		return "", fmt.Errorf("resolve target: %w", err)
	}
	realTarget, err := evalDeepestExisting(filepath.Clean(absTarget))
	if err != nil {
		return "", err
	}
	lower := strings.ToLower(filepath.ToSlash(realTarget))
	if lower == ".git" || strings.HasSuffix(lower, "/.git") || strings.Contains(lower, "/.git/") {
		return "", fmt.Errorf("access to .git metadata is denied: %s", target)
	}
	return realTarget, nil
}

func collectRevocationOps(primary string, extras []string) []string {
	out := make([]string, 0, 1+len(extras))
	seen := make(map[string]bool, 1+len(extras))
	for _, op := range append([]string{primary}, extras...) {
		s := strings.TrimSpace(op)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func collectRevocationTargets(workDir, primary string, extras []string) []string {
	out := make([]string, 0, 1+len(extras))
	seen := make(map[string]bool, 1+len(extras))
	for _, raw := range append([]string{primary}, extras...) {
		norm := canonicalPathForRevocation(workDir, raw)
		if seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

// isOpenCodeReadOnlyOverridden 大小写不敏感检查 Profile 与宿主环境变量是否覆盖或置空了
// OPENCODE_CONFIG_CONTENT，防止外部变量劫持进程内只读策略。
func isOpenCodeReadOnlyOverridden(profile AgentProfile) bool {
	for k, val := range profile.Env {
		if strings.EqualFold(k, "OPENCODE_CONFIG_CONTENT") && val != openCodeReadOnlyConfigJSON {
			return true
		}
	}
	if val, ok := os.LookupEnv("OPENCODE_CONFIG_CONTENT"); ok && val != openCodeReadOnlyConfigJSON {
		return true
	}
	return false
}
