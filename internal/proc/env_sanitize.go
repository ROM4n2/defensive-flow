package proc

import (
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// RedactedPlaceholder 替换脱敏后的凭据明文。
const RedactedPlaceholder = "[REDACTED]"

// minKnownSecretLen 限制精确值脱敏的最小长度，避免误伤常规短词。
const minKnownSecretLen = 8

// executorBaseEnvAllow 列出执行器子进程运行所需的最小系统变量白名单（全部大写键名）。
var executorBaseEnvAllow = map[string]bool{
	// Windows 基础运行环境
	"SYSTEMROOT":            true,
	"COMSPEC":               true,
	"WINDIR":                true,
	"PATH":                  true,
	"PATHEXT":               true,
	"TEMP":                  true,
	"TMP":                   true,
	"USERPROFILE":           true,
	"HOMEDRIVE":             true,
	"HOMEPATH":              true,
	"APPDATA":               true,
	"LOCALAPPDATA":          true,
	"PROGRAMDATA":           true,
	"PROGRAMFILES":          true,
	"PROGRAMFILES(X86)":     true,
	"COMMONPROGRAMFILES":    true,
	"NUMBER_OF_PROCESSORS":  true,
	"OS":                    true,
	"PROCESSOR_ARCHITECTURE": true,
	// Unix / POSIX 基础运行环境
	"HOME":   true,
	"USER":   true,
	"LOGNAME": true,
	"TMPDIR": true,
	"LANG":   true,
	"TERM":   true,
	"SHELL":  true,
}

var executorBaseEnvPrefixes = []string{
	"LC_",
	"XDG_",
}

var sensitiveEnvExact = map[string]bool{
	"AWS_ACCESS_KEY_ID":     true,
	"AWS_SECRET_ACCESS_KEY": true,
	"AWS_SESSION_TOKEN":     true,
	"AZURE_CLIENT_SECRET":   true,
	"GCP_SERVICE_ACCOUNT":   true,
	"GOOGLE_API_KEY":        true,
	"GEMINI_API_KEY":        true,
	"OPENAI_API_KEY":        true,
	"ANTHROPIC_API_KEY":     true,
	"GITHUB_TOKEN":          true,
	"GH_TOKEN":              true,
	"GITLAB_TOKEN":          true,
	"NPM_TOKEN":             true,
	"PYPI_TOKEN":            true,
	"DOCKER_PASSWORD":       true,
	"SLACK_TOKEN":           true,
}

var sensitiveEnvSuffixes = []string{
	"_TOKEN",
	"_SECRET",
	"_SECRET_KEY",
	"_ACCESS_KEY",
	"_PRIVATE_KEY",
	"_API_KEY",
	"_PASSWORD",
	"_PASSWD",
	"_CREDENTIAL",
	"_CREDENTIALS",
}

var sensitiveEnvPrefixes = []string{
	"AWS_",
}

// isSensitiveEnvKey 判断环境变量名是否属于默认剥离的凭据键。
func isSensitiveEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return false
	}
	if sensitiveEnvExact[upper] {
		return true
	}
	for _, p := range sensitiveEnvPrefixes {
		if strings.HasPrefix(upper, p) {
			return true
		}
	}
	for _, s := range sensitiveEnvSuffixes {
		if strings.HasSuffix(upper, s) {
			return true
		}
	}
	return false
}

func isExecutorBaseEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if executorBaseEnvAllow[upper] {
		return true
	}
	for _, p := range executorBaseEnvPrefixes {
		if strings.HasPrefix(upper, p) {
			return true
		}
	}
	return false
}

// FilterExecutorEnv 仅保留最小系统运行变量白名单、Profile 显式声明的 authAllowKeys 与 extra，
// 默认剥离宿主机上其余无关密钥与变量。
func FilterExecutorEnv(hostEnv []string, authAllowKeys []string, extra map[string]string) []string {
	allowSet := make(map[string]bool, len(authAllowKeys))
	for _, k := range authAllowKeys {
		upper := strings.ToUpper(strings.TrimSpace(k))
		if upper != "" {
			allowSet[upper] = true
		}
	}
	merged := make(map[string]string, len(hostEnv)+len(extra))
	rawNames := make(map[string]string, len(hostEnv)+len(extra))
	for _, entry := range hostEnv {
		k, v, ok := strings.Cut(entry, "=")
		if !ok || k == "" {
			continue
		}
		upper := strings.ToUpper(k)
		if isExecutorBaseEnvKey(upper) || allowSet[upper] {
			merged[upper] = v
			if _, exists := rawNames[upper]; !exists {
				rawNames[upper] = k
			}
		}
	}
	for k, v := range extra {
		if strings.TrimSpace(k) == "" {
			continue
		}
		upper := strings.ToUpper(k)
		merged[upper] = v
		rawNames[upper] = k
	}
	return formatSortedEnv(merged, rawNames)
}

// StripCredentialEnv 从父进程环境中剥离所有已知敏感凭据变量及 extraSensitiveKeys，
// 供 verifier / 工具子进程及其后代安全继承。
func StripCredentialEnv(hostEnv []string, extraSensitiveKeys []string) []string {
	extraSet := make(map[string]bool, len(extraSensitiveKeys))
	for _, k := range extraSensitiveKeys {
		upper := strings.ToUpper(strings.TrimSpace(k))
		if upper != "" {
			extraSet[upper] = true
		}
	}
	out := make([]string, 0, len(hostEnv))
	for _, entry := range hostEnv {
		k, _, ok := strings.Cut(entry, "=")
		if !ok || k == "" {
			continue
		}
		upper := strings.ToUpper(k)
		if isSensitiveEnvKey(upper) || extraSet[upper] {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// CollectSensitiveEnvValues 提取宿主环境中敏感变量的值，用于构造默认日志脱敏器。
func CollectSensitiveEnvValues(hostEnv []string, extraSensitiveKeys ...string) []string {
	extraSet := make(map[string]bool, len(extraSensitiveKeys))
	for _, k := range extraSensitiveKeys {
		upper := strings.ToUpper(strings.TrimSpace(k))
		if upper != "" {
			extraSet[upper] = true
		}
	}
	var vals []string
	for _, entry := range hostEnv {
		k, v, ok := strings.Cut(entry, "=")
		if !ok || len(v) < minKnownSecretLen {
			continue
		}
		upper := strings.ToUpper(k)
		if isSensitiveEnvKey(upper) || extraSet[upper] {
			vals = append(vals, v)
		}
	}
	return vals
}

func formatSortedEnv(merged, rawNames map[string]string) []string {
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, upper := range keys {
		out = append(out, rawNames[upper]+"="+merged[upper])
	}
	return out
}

var (
	pemBlockPattern = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	bearerPattern   = regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._\-+/=]{8,}`)
	tokenPatterns   = []*regexp.Regexp{
		regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{12,}`),
		regexp.MustCompile(`\bghp_[A-Za-z0-9]{12,}`),
		regexp.MustCompile(`\bgho_[A-Za-z0-9]{12,}`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{12,}`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	}
)

// SecretRedactor 确定性脱敏登记密钥值（长度 >= 8）及常见 Token / Bearer / PEM 私钥块。
type SecretRedactor struct {
	known []string
}

// NewSecretRedactor 创建脱敏器；长度不足 8 字节的已知值自动忽略以免误伤常规短词。
func NewSecretRedactor(knownSecrets ...string) *SecretRedactor {
	seen := make(map[string]bool, len(knownSecrets))
	var known []string
	for _, s := range knownSecrets {
		if len(s) < minKnownSecretLen || seen[s] {
			continue
		}
		seen[s] = true
		known = append(known, s)
	}
	// 长串优先替换，避免短子串抢先破坏完整密钥。
	slices.SortFunc(known, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return &SecretRedactor{known: known}
}

// DefaultEnvRedactor 使用当前进程环境中的敏感变量值创建脱敏器。
func DefaultEnvRedactor() *SecretRedactor {
	return NewSecretRedactor(CollectSensitiveEnvValues(os.Environ())...)
}

// Redact 对字符串执行确定性脱敏。
func (r *SecretRedactor) Redact(s string) string {
	if s == "" {
		return s
	}
	out := s
	if r != nil {
		for _, secret := range r.known {
			if strings.Contains(out, secret) {
				out = strings.ReplaceAll(out, secret, RedactedPlaceholder)
			}
		}
	}
	out = pemBlockPattern.ReplaceAllString(out, RedactedPlaceholder)
	out = bearerPattern.ReplaceAllString(out, "${1}"+RedactedPlaceholder)
	for _, re := range tokenPatterns {
		out = re.ReplaceAllString(out, RedactedPlaceholder)
	}
	return out
}

// RedactBytes 对字节切片执行确定性脱敏。
func (r *SecretRedactor) RedactBytes(b []byte) []byte {
	if len(b) == 0 {
		return b
	}
	return []byte(r.Redact(string(b)))
}
