package controller

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// DFSFileLinkScheme 用于 Markdown 渲染层将仓库内文件引用编码为可点击的内部链接。
const DFSFileLinkScheme = "dfsfile://"

// StripLineColSuffix 剥离路径末尾的 `:line`、`:line:col` 或 `#Lline` 定位符，保留 Windows 盘符冒号。
func StripLineColSuffix(raw string) (pathPart string, line int) {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.LastIndex(trimmed, "#L"); idx > 0 {
		if n, err := strconv.Atoi(trimmed[idx+2:]); err == nil && n > 0 {
			return strings.TrimSpace(trimmed[:idx]), n
		}
	}
	var parsed []int
	for range 2 {
		idx := strings.LastIndexByte(trimmed, ':')
		if idx <= 0 {
			break
		}
		if idx == 1 && ((trimmed[0] >= 'A' && trimmed[0] <= 'Z') || (trimmed[0] >= 'a' && trimmed[0] <= 'z')) {
			break
		}
		tail := trimmed[idx+1:]
		if tail == "" {
			break
		}
		n, err := strconv.Atoi(tail)
		if err != nil || n < 0 {
			break
		}
		parsed = append(parsed, n)
		trimmed = trimmed[:idx]
	}
	if len(parsed) == 1 {
		line = parsed[0]
	} else if len(parsed) >= 2 {
		line = parsed[len(parsed)-1]
	}
	return trimmed, line
}

// ResolveRepoFileLink 将终端或 Markdown 里的路径引用校验并归一化为当前仓库内存在的 POSIX 相对路径。
// 拒绝外部 URL、越界路径与目录，防止点击跳出仓库边界。
func ResolveRepoFileLink(raw, baseDir, repoRoot string) (relPath string, line int, ok bool) {
	trimmed := strings.TrimSpace(raw)
	root := strings.TrimSpace(repoRoot)
	if trimmed == "" || root == "" {
		return "", 0, false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:") {
		return "", 0, false
	}
	if strings.HasPrefix(lower, "file://") {
		if u, err := url.Parse(trimmed); err == nil && u.Path != "" {
			p := u.Path
			if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
				p = p[1:]
			}
			trimmed = filepath.FromSlash(p)
			if u.Fragment != "" {
				trimmed += "#" + u.Fragment
			}
		}
	}
	pathPart, parsedLine := StripLineColSuffix(trimmed)
	if pathPart == "" || strings.ContainsAny(pathPart, " \t\r\n") {
		return "", 0, false
	}
	candidate := pathPart
	if !filepath.IsAbs(candidate) {
		base := strings.TrimSpace(baseDir)
		if base == "" {
			base = root
		}
		candidate = filepath.Join(base, candidate)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", 0, false
	}
	absCand, err := filepath.Abs(candidate)
	if err != nil {
		return "", 0, false
	}
	rel, err := filepath.Rel(absRoot, absCand)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", 0, false
	}
	info, err := os.Stat(absCand)
	if err != nil || info.IsDir() {
		return "", 0, false
	}
	return filepath.ToSlash(rel), parsedLine, true
}

// EncodeDFSFileLink 将仓库相对路径与可选行号编码为内部链接目标。
func EncodeDFSFileLink(relPath string, line int) string {
	clean := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "/")
	if clean == "" {
		return ""
	}
	if line > 0 {
		return fmt.Sprintf("%s%s?line=%d", DFSFileLinkScheme, url.PathEscape(clean), line)
	}
	return DFSFileLinkScheme + url.PathEscape(clean)
}

// DecodeDFSFileLink 解析内部 dfsfile:// 链接为仓库相对路径与行号。
func DecodeDFSFileLink(dest string) (relPath string, line int, ok bool) {
	if !strings.HasPrefix(dest, DFSFileLinkScheme) {
		return "", 0, false
	}
	rest := strings.TrimPrefix(dest, DFSFileLinkScheme)
	escapedPath, query, hasQuery := strings.Cut(rest, "?")
	unescaped, err := url.PathUnescape(escapedPath)
	if err != nil || strings.TrimSpace(unescaped) == "" {
		return "", 0, false
	}
	clean := filepath.ToSlash(filepath.Clean(unescaped))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", 0, false
	}
	if hasQuery {
		if vals, err := url.ParseQuery(query); err == nil {
			if n, nErr := strconv.Atoi(vals.Get("line")); nErr == nil && n > 0 {
				line = n
			}
		}
	}
	return clean, line, true
}

// ValidateSafeExternalURL 执行严格外链白名单校验：拒绝控制字符、反斜杠与非空 UserInfo；
// 仅放行非空 host 的 https 链接，以及 host 严格等于 localhost / 127.0.0.1 / ::1 的 http 链接。
func ValidateSafeExternalURL(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || r == '\\' {
			return "", false
		}
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.User != nil {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", false
	}
	switch scheme {
	case "https":
		return u.String(), true
	case "http":
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return u.String(), true
		}
		return "", false
	default:
		return "", false
	}
}
