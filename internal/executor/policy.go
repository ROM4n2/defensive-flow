package executor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// isPathAllowed 校验目标路径位于 workDir 内（防 ..、悬空/目录符号链接逃逸与 .git 破坏），
// 且若 allowWrite && allowedScope 非空，须匹配至少一个相对路径前缀（禁止 "." 整仓匹配）。
func isPathAllowed(workDir string, allowedScope []string, target string, allowWrite bool) (string, error) {
	if strings.TrimSpace(target) == "" {
		return "", fmt.Errorf("empty target path")
	}
	absWork, err := filepath.Abs(workDir)
	if err != nil {
		return "", fmt.Errorf("resolve workdir: %w", err)
	}
	realWork, err := filepath.EvalSymlinks(absWork)
	if err != nil {
		realWork = filepath.Clean(absWork)
	}

	absTarget := target
	if !filepath.IsAbs(absTarget) {
		absTarget = filepath.Join(realWork, absTarget)
	}
	cleanTarget := filepath.Clean(absTarget)

	// 解析目标或最近已存在父目录的符号链接，拒绝任何悬空符号链接防止跟随写出工作树。
	realTarget, err := evalDeepestExisting(cleanTarget)
	if err != nil {
		return "", err
	}

	rel, err := filepath.Rel(realWork, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path escapes worktree: %s", target)
	}
	slashRel := filepath.ToSlash(rel)
	lowerRel := strings.ToLower(slashRel)
	if lowerRel == ".git" || strings.HasPrefix(lowerRel, ".git/") {
		return "", fmt.Errorf("access to .git metadata is denied: %s", target)
	}
	if allowWrite && len(allowedScope) > 0 {
		if slashRel == "." {
			return "", fmt.Errorf("root directory is outside allowed scope")
		}
		matched := false
		for _, prefix := range allowedScope {
			if slashRel == prefix || strings.HasPrefix(slashRel, prefix+"/") {
				matched = true
				break
			}
		}
		if !matched {
			return "", fmt.Errorf("path outside allowed scope: %s", slashRel)
		}
	}
	return realTarget, nil
}

func evalDeepestExisting(p string) (string, error) {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	var tail []string
	cur := p
	for {
		// 悬空符号链接会导致 EvalSymlinks 返回 os.ErrNotExist，必须用 Lstat 显式拦截。
		if info, lerr := os.Lstat(cur); lerr == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("dangling symlink refused: %s", cur)
			}
		} else if !os.IsNotExist(lerr) {
			return "", lerr
		}

		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p), nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			out := resolved
			for _, seg := range tail {
				out = filepath.Join(out, seg)
			}
			return out, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
	}
}

// hasCoordinatorMCPTitle 判断工具调用标题是否匹配协调者 MCP 派工/查询工具，
// 不论 Kind 或 Locations 是否被伪造，用于 Reviewer 强制阻断。
func hasCoordinatorMCPTitle(tc acp.ToolCallUpdate) bool {
	title, ok := tc.Title.Value()
	if !ok {
		return false
	}
	lower := strings.ToLower(title)
	return strings.Contains(lower, "dispatch_tributary") || strings.Contains(lower, "list_tributaries")
}

// isAllowedCoordinatorMCPTool 在只读协调者模式下放行宿主自身挂载的 MCP 派工与查询工具，
// 确保工具类型为 ToolKindOther 且无文件位置写入，避免误放行编辑/删除/任意命令执行。
func isAllowedCoordinatorMCPTool(tc acp.ToolCallUpdate) bool {
	if !hasCoordinatorMCPTitle(tc) {
		return false
	}
	kind, hasKind := tc.Kind.Value()
	if !hasKind || kind != acp.ToolKindOther {
		return false
	}
	if locs, hasLocs := tc.Locations.Value(); hasLocs && len(locs) > 0 {
		return false
	}
	return true
}

// evaluatePermission 执行 Fail-Closed 的 ACP 工具调用权限策略。
func evaluatePermission(req InvokeRequest, tc acp.ToolCallUpdate) (bool, string) {
	var extraRoots []string
	if req.Guard != nil {
		extraRoots = req.Guard.ExtraReadRoots
	}
	return evaluatePermissionForRole(req, tc, extraRoots)
}

// evaluatePermissionForRole 执行角色敏感的 Fail-Closed 工具权限策略。
// Reviewer 严格禁止协调者 MCP（dispatch_tributary / list_tributaries）。
func evaluatePermissionForRole(req InvokeRequest, tc acp.ToolCallUpdate, extraReadRoots []string) (bool, string) {
	kind, hasKind := tc.Kind.Value()
	if !hasKind {
		return false, "missing tool kind (fail-closed)"
	}
	perm := req.effectivePermission()
	switch perm {
	case PermReadOnly:
		if req.Role == workflow.RoleReviewer && hasCoordinatorMCPTitle(tc) {
			return false, "reviewer role denies coordinator MCP tool"
		}
		if isAllowedCoordinatorMCPTool(tc) {
			return true, "coordinator MCP tool allowed"
		}
		switch kind {
		case acp.ToolKindRead, acp.ToolKindSearch, acp.ToolKindThink:
			if locs, hasLocs := tc.Locations.Value(); hasLocs && len(locs) > 0 {
				for _, loc := range locs {
					if _, err := isReadPathAllowed(req.WorkDir, extraReadRoots, loc.Path); err != nil {
						return false, err.Error()
					}
				}
			}
			return true, "read-only tool allowed"
		default:
			return false, fmt.Sprintf("read-only role denies tool kind %q", kind)
		}
	case PermWorktreeWrite:
		switch kind {
		case acp.ToolKindRead, acp.ToolKindSearch, acp.ToolKindThink:
			if locs, hasLocs := tc.Locations.Value(); hasLocs && len(locs) > 0 {
				for _, loc := range locs {
					if _, err := isReadPathAllowed(req.WorkDir, extraReadRoots, loc.Path); err != nil {
						return false, err.Error()
					}
				}
			}
			return true, "read tool allowed"
		case acp.ToolKindEdit, acp.ToolKindDelete, acp.ToolKindMove:
			locs, hasLocs := tc.Locations.Value()
			if !hasLocs || len(locs) == 0 {
				return false, fmt.Sprintf("write tool kind %q missing target locations", kind)
			}
			for _, loc := range locs {
				if _, err := isPathAllowed(req.WorkDir, req.AllowedScope, loc.Path, true); err != nil {
					return false, err.Error()
				}
			}
			return true, "worktree-scoped write allowed"
		default:
			return false, fmt.Sprintf("worktree_write role denies tool kind %q (fail-closed)", kind)
		}
	case PermNativeShell:
		return false, "native_shell requires interactive prompter"
	default:
		return false, fmt.Sprintf("unknown permission mode %q", perm)
	}
}
