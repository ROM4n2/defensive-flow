package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

const (
	diagLogFileName      = "workbench-diag.jsonl"
	diagLogBackupName    = "workbench-diag.1.jsonl"
	maxDiagLogBytes      = 2 * 1024 * 1024
	maxDiagReadLimit     = 500
	defaultDiagReadLimit = 100
	maxDiagMessageBytes  = 512
	maxDiagDetailBytes   = 2048
	maxDiagMetaKeys      = 12
	maxDiagMetaValBytes  = 512
)

// DiagLogEntry 描述单条应用级诊断日志记录，覆盖桥接调用、前端未捕获异常与关键错误。
type DiagLogEntry struct {
	Timestamp  time.Time         `json:"timestamp"`
	Level      string            `json:"level"`
	Source     string            `json:"source"`
	Op         string            `json:"op"`
	DurationMs int64             `json:"duration_ms,omitempty"`
	OK         bool              `json:"ok"`
	Code       string            `json:"code,omitempty"`
	Message    string            `json:"message,omitempty"`
	Detail     string            `json:"detail,omitempty"`
	Meta       map[string]string `json:"meta,omitempty"`
}

// DiagLogReadRequest 定义读取最近诊断日志条目的参数。
type DiagLogReadRequest struct {
	Limit int `json:"limit,omitempty"`
}

// DiagLogView 返回最近诊断日志预览、统计信息与文件路径。
type DiagLogView struct {
	LogPath    string         `json:"log_path"`
	LogDir     string         `json:"log_dir"`
	TotalBytes int64          `json:"total_bytes"`
	ErrorCount int            `json:"error_count"`
	Entries    []DiagLogEntry `json:"entries"`
	RawTail    string         `json:"raw_tail"`
}

// DiagLogExportResult 返回导出诊断日志快照后的目标路径与大小。
type DiagLogExportResult struct {
	ExportPath string `json:"export_path"`
	EntryCount int    `json:"entry_count"`
	TotalBytes int64  `json:"total_bytes"`
}

// DiagLogStore 抽象应用级诊断日志的持久化与读取接口，便于单测隔离。
type DiagLogStore interface {
	Path() string
	Append(entry DiagLogEntry) error
	ReadTail(limit int) (DiagLogView, error)
	Export(destPath string, now time.Time) (DiagLogExportResult, error)
}

// FileDiagLogStore 是基于本地滚动 JSONL 文件的 DiagLogStore 默认实现。
type FileDiagLogStore struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
}

// NewFileDiagLogStore 创建应用级诊断日志存储；空路径按 DFS_FLOW_CONFIG_DIR 或系统配置目录解析。
func NewFileDiagLogStore(path string) *FileDiagLogStore {
	return &FileDiagLogStore{
		path:     strings.TrimSpace(path),
		maxBytes: maxDiagLogBytes,
	}
}

func defaultDiagLogFilePath() string {
	if custom := strings.TrimSpace(os.Getenv("DFS_FLOW_CONFIG_DIR")); custom != "" {
		return filepath.Join(custom, "logs", diagLogFileName)
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return filepath.Join(cfgDir, "dfs-flow", "logs", diagLogFileName)
	}
	return ""
}

func (f *FileDiagLogStore) Path() string {
	if f != nil && f.path != "" {
		return f.path
	}
	return defaultDiagLogFilePath()
}

func (f *FileDiagLogStore) rotateLimit() int64 {
	if f != nil && f.maxBytes > 0 {
		return f.maxBytes
	}
	return maxDiagLogBytes
}

type secretPatternRule struct {
	re   *regexp.Regexp
	repl string
}

var sensitiveTextPatterns = []secretPatternRule{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`), "[REDACTED]"},
	{regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._\-+/=]{8,}`), "${1}[REDACTED]"},
	{regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{12,}`), "[REDACTED]"},
	{regexp.MustCompile(`\bghp_[A-Za-z0-9]{12,}`), "[REDACTED]"},
	{regexp.MustCompile(`\bgho_[A-Za-z0-9]{12,}`), "[REDACTED]"},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{12,}`), "[REDACTED]"},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), "[REDACTED]"},
	{regexp.MustCompile(`(?i)(--(?:token|api[-_]?key|secret|password)\s*[= ]\s*)("[^"]*"|'[^']*'|[^\s"']+)`), "${1}[REDACTED]"},
}

// RedactSensitiveText 对崩溃堆栈、日志与导出文本执行确定性密钥脱敏（单一真源）。
func RedactSensitiveText(raw string) string {
	out := proc.DefaultEnvRedactor().Redact(raw)
	for _, rule := range sensitiveTextPatterns {
		out = rule.re.ReplaceAllString(out, rule.repl)
	}
	return out
}

func sanitizeDiagText(s string, maxBytes int) string {
	s = RedactSensitiveText(s)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if len(s) <= maxBytes {
		return s
	}
	return truncateUTF8(s, maxBytes)
}

func sanitizeDiagEntry(entry DiagLogEntry) DiagLogEntry {
	entry.Level = strings.ToLower(strings.TrimSpace(entry.Level))
	switch entry.Level {
	case "info", "warn", "error":
	default:
		if entry.OK {
			entry.Level = "info"
		} else {
			entry.Level = "error"
		}
	}
	entry.Source = sanitizeDiagText(entry.Source, 32)
	if entry.Source == "" {
		entry.Source = "app"
	}
	entry.Op = sanitizeDiagText(entry.Op, 96)
	entry.Code = sanitizeDiagText(entry.Code, 64)
	entry.Message = sanitizeDiagText(entry.Message, maxDiagMessageBytes)
	entry.Detail = sanitizeDiagText(entry.Detail, maxDiagDetailBytes)
	if entry.DurationMs < 0 {
		entry.DurationMs = 0
	}
	if len(entry.Meta) > 0 {
		cleaned := make(map[string]string, min(len(entry.Meta), maxDiagMetaKeys))
		count := 0
		for k, v := range entry.Meta {
			if count >= maxDiagMetaKeys {
				break
			}
			ck := sanitizeDiagText(k, 64)
			if ck == "" {
				continue
			}
			cleaned[ck] = sanitizeDiagText(v, maxDiagMetaValBytes)
			count++
		}
		if len(cleaned) > 0 {
			entry.Meta = cleaned
		} else {
			entry.Meta = nil
		}
	} else {
		entry.Meta = nil
	}
	return entry
}

func (f *FileDiagLogStore) Append(entry DiagLogEntry) error {
	path := f.Path()
	if path == "" {
		return nil
	}
	entry = sanitizeDiagEntry(entry)
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	f.mu.Lock()
	defer f.mu.Unlock()

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if info, statErr := os.Stat(path); statErr == nil && info.Size() >= f.rotateLimit() {
		backup := filepath.Join(dir, diagLogBackupName)
		_ = os.Remove(backup)
		_ = os.Rename(path, backup)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := file.Write(line)
	cerr := file.Close()
	return errors.Join(werr, cerr)
}

func (f *FileDiagLogStore) ReadTail(limit int) (DiagLogView, error) {
	if limit <= 0 {
		limit = defaultDiagReadLimit
	}
	if limit > maxDiagReadLimit {
		limit = maxDiagReadLimit
	}
	path := f.Path()
	view := DiagLogView{
		LogPath: path,
		Entries: []DiagLogEntry{},
	}
	if path != "" {
		view.LogDir = filepath.Dir(path)
	}
	if path == "" {
		return view, nil
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return view, nil
		}
		return DiagLogView{}, appErr("evidence", "读取应用诊断日志失败", err.Error(), path, false)
	}
	view.TotalBytes = int64(len(data))

	var (
		allEntries []DiagLogEntry
		allLines   []string
		errCount   int
	)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for scanner.Scan() {
		rawLine := strings.TrimSpace(scanner.Text())
		if rawLine == "" {
			continue
		}
		var entry DiagLogEntry
		if err := json.Unmarshal([]byte(rawLine), &entry); err != nil {
			// 单行损坏不阻塞其余日志提取。
			continue
		}
		if entry.Level == "error" || !entry.OK {
			errCount++
		}
		allEntries = append(allEntries, entry)
		allLines = append(allLines, rawLine)
	}
	view.ErrorCount = errCount
	if len(allEntries) > limit {
		start := len(allEntries) - limit
		allEntries = allEntries[start:]
		allLines = allLines[start:]
	}
	if allEntries != nil {
		view.Entries = allEntries
	}
	view.RawTail = strings.Join(allLines, "\n")
	return view, nil
}

func (f *FileDiagLogStore) Export(destPath string, now time.Time) (DiagLogExportResult, error) {
	path := f.Path()
	if path == "" {
		return DiagLogExportResult{}, appErr("input", "无法确定诊断日志目录", "", "", false)
	}
	logDir := filepath.Dir(path)
	target := strings.TrimSpace(destPath)
	if target == "" {
		target = filepath.Join(logDir, fmt.Sprintf("diag-export-%s.jsonl", now.UTC().Format("20060102-150405")))
	} else {
		target = filepath.Clean(target)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	var payload []byte
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return DiagLogExportResult{}, appErr("evidence", "读取应用诊断日志失败", err.Error(), path, false)
		}
	} else {
		payload = data
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return DiagLogExportResult{}, appErr("evidence", "创建诊断导出目录失败", err.Error(), target, false)
	}
	if err := writeAtomicBytes(target, payload); err != nil {
		return DiagLogExportResult{}, appErr("evidence", "导出诊断日志失败", err.Error(), target, false)
	}

	entryCount := 0
	for _, rawLine := range bytes.Split(payload, []byte{'\n'}) {
		if len(bytes.TrimSpace(rawLine)) > 0 {
			entryCount++
		}
	}
	return DiagLogExportResult{
		ExportPath: target,
		EntryCount: entryCount,
		TotalBytes: int64(len(payload)),
	}, nil
}

func writeAtomicBytes(target string, payload []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		return err
	}
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpPath, target)
		if renameErr == nil {
			cleanup = false
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return renameErr
}

// RecordDiagEvent 记录一条应用级诊断事件；日志写入失败不影响主流程。
func (s *Service) RecordDiagEvent(entry DiagLogEntry) {
	if s == nil || s.diagLog == nil {
		return
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = s.now()
	}
	if strings.TrimSpace(entry.Level) == "" {
		if entry.OK {
			entry.Level = "info"
		} else {
			entry.Level = "error"
		}
	}
	_ = s.diagLog.Append(entry)
}

// ReadDiagLog 只读返回最近的应用级诊断日志条目与文件位置。
func (s *Service) ReadDiagLog(req DiagLogReadRequest) (DiagLogView, error) {
	if s == nil || s.diagLog == nil {
		return DiagLogView{Entries: []DiagLogEntry{}}, nil
	}
	return s.diagLog.ReadTail(req.Limit)
}

// ExportDiagLog 将当前应用级诊断日志导出为独立快照文件。
func (s *Service) ExportDiagLog(destPath string) (DiagLogExportResult, error) {
	if s == nil || s.diagLog == nil {
		return DiagLogExportResult{}, appErr("input", "诊断日志存储未初始化", "", "", false)
	}
	return s.diagLog.Export(destPath, s.now())
}
