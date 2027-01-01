package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	externalSessionDefaultLimit = 8
	externalSessionMaxLimit     = 20
	externalSessionMaxFiles     = 60
	externalSessionMaxLines     = 32
	externalSessionMaxLineBytes = 64 * 1024
)

// externalSessionHomeDir 可在测试中替换为临时目录，绝不触碰真实用户目录。
var externalSessionHomeDir = os.UserHomeDir

// ExternalSessionItem 描述从本机外部 CLI 只读扫描出的近期会话条目。
type ExternalSessionItem struct {
	Source          string `json:"source"`
	SourceLabel     string `json:"source_label"`
	ProfileID       string `json:"profile_id"`
	RemoteSessionID string `json:"remote_session_id"`
	Title           string `json:"title"`
	Repo            string `json:"repo"`
	UpdatedAt       string `json:"updated_at,omitempty"`
	FilePath        string `json:"file_path,omitempty"`
}

// ListExternalSessionsRequest 描述针对当前仓库扫描外部近期会话的请求。
type ListExternalSessionsRequest struct {
	Repo  string `json:"repo"`
	Limit int    `json:"limit,omitempty"`
}

// ListExternalSessionsResult 返回当前仓库匹配到的外部近期会话列表。
type ListExternalSessionsResult struct {
	Repo     string                `json:"repo"`
	Sessions []ExternalSessionItem `json:"sessions"`
}

type externalFileCandidate struct {
	path    string
	modTime time.Time
}

// ListExternalSessions 只读扫描本机 Codex、Claude Code 与 CodeBuddy 落盘会话日志，
// 返回属于指定 Git 仓库的近期会话（绝不修改外部存储与全局配置）。
func (s *Service) ListExternalSessions(ctx context.Context, req ListExternalSessionsRequest) (ListExternalSessionsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(req.Repo) == "" {
		return ListExternalSessionsResult{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
	if err != nil {
		return ListExternalSessionsResult{}, appErr("git", "所选目录不是可用的 Git 仓库", err.Error(), req.Repo, false)
	}
	limit := req.Limit
	if limit <= 0 {
		limit = externalSessionDefaultLimit
	}
	if limit > externalSessionMaxLimit {
		limit = externalSessionMaxLimit
	}
	home, err := externalSessionHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ListExternalSessionsResult{Repo: repoInfo.Root, Sessions: []ExternalSessionItem{}}, nil
	}

	targetRepo := normalizeRepoCompareKey(repoInfo.Root)
	codexProfile := s.pickExternalProfile(ctx, "codex-acp", "codex-cli")
	claudeProfile := s.pickExternalProfile(ctx, "claude-agent-acp", "claude-cli")
	codebuddyProfile := s.pickExternalProfile(ctx, "codebuddy-acp", "codebuddy-acp")

	var collected []externalScoredItem
	codexIndex := loadCodexSessionIndex(filepath.Join(home, ".codex", "session_index.jsonl"))
	collected = append(collected, scanCodexSessions(filepath.Join(home, ".codex", "sessions"), targetRepo, codexProfile, codexIndex)...)
	collected = append(collected, scanClaudeSessions(filepath.Join(home, ".claude", "projects"), targetRepo, claudeProfile)...)
	collected = append(collected, scanCodeBuddySessions(filepath.Join(home, ".codebuddy", "projects"), targetRepo, codebuddyProfile)...)

	sort.SliceStable(collected, func(i, j int) bool {
		return collected[i].sortTime.After(collected[j].sortTime)
	})

	seen := make(map[string]struct{}, len(collected))
	out := make([]ExternalSessionItem, 0, min(limit, len(collected)))
	for _, entry := range collected {
		key := entry.item.Source + ":" + entry.item.RemoteSessionID
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		entry.item.Title = clipTitleRunes(entry.item.Title, 48)
		out = append(out, entry.item)
		if len(out) >= limit {
			break
		}
	}
	return ListExternalSessionsResult{
		Repo:     repoInfo.Root,
		Sessions: out,
	}, nil
}

type externalScoredItem struct {
	item     ExternalSessionItem
	sortTime time.Time
}

func (s *Service) pickExternalProfile(ctx context.Context, preferred, fallback string) string {
	for _, a := range s.ProbeAgents(ctx) {
		if a.Profile.ID == preferred && a.Available {
			return preferred
		}
	}
	return fallback
}

func normalizeRepoCompareKey(p string) string {
	s := strings.TrimSpace(p)
	// 剥离 Windows 扩展长路径前缀（如 \\?\D:\... 或 //?/D:/...），避免 Codex cwd 无法匹配本地仓库根路径。
	switch {
	case strings.HasPrefix(strings.ToUpper(s), `\\?\UNC\`):
		s = `\\` + s[8:]
	case strings.HasPrefix(strings.ToUpper(s), `//?/UNC/`):
		s = `//` + s[8:]
	case strings.HasPrefix(s, `\\?\`), strings.HasPrefix(s, `//?/`):
		s = s[4:]
	}
	clean := filepath.ToSlash(filepath.Clean(s))
	clean = strings.TrimSuffix(clean, "/")
	if runtime.GOOS == "windows" {
		clean = strings.ToLower(clean)
	}
	return clean
}

func collectRecentJSONLFiles(root string, recursive bool, skipSuffix string) []externalFileCandidate {
	var files []externalFileCandidate
	if recursive {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".jsonl") {
				return nil
			}
			if skipSuffix != "" && strings.HasSuffix(strings.ToLower(name), skipSuffix) {
				return nil
			}
			if info, statErr := d.Info(); statErr == nil {
				files = append(files, externalFileCandidate{path: path, modTime: info.ModTime()})
			}
			return nil
		})
	} else {
		dirs, err := os.ReadDir(root)
		if err != nil {
			return nil
		}
		for _, dir := range dirs {
			if !dir.IsDir() {
				continue
			}
			subPath := filepath.Join(root, dir.Name())
			entries, err := os.ReadDir(subPath)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				name := e.Name()
				if !strings.HasSuffix(strings.ToLower(name), ".jsonl") {
					continue
				}
				if skipSuffix != "" && strings.HasSuffix(strings.ToLower(name), skipSuffix) {
					continue
				}
				if info, statErr := e.Info(); statErr == nil {
					files = append(files, externalFileCandidate{
						path:    filepath.Join(subPath, name),
						modTime: info.ModTime(),
					})
				}
			}
		}
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.After(files[j].modTime)
	})
	if len(files) > externalSessionMaxFiles {
		files = files[:externalSessionMaxFiles]
	}
	return files
}

// scanJSONLHead 使用有界 bufio.Reader 逐行读取 JSONL 头部；
// 遇到超过 externalSessionMaxLineBytes（64KB）的超长行（如 Codex additional_tools 或 Claude base64 图片）时丢弃该行并继续扫描后续行，避免 Scanner ErrTooLong 中断。
func scanJSONLHead(path string, maxLines int, fn func(raw []byte) bool) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	rd := bufio.NewReaderSize(f, externalSessionMaxLineBytes)
	linesRead := 0
	for maxLines <= 0 || linesRead < maxLines {
		frag, err := rd.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			// 跳过超长行的剩余字节，防止单行污染或触发中断。
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = rd.ReadSlice('\n')
			}
			linesRead++
			if errors.Is(err, io.EOF) {
				break
			}
			continue
		}
		if len(frag) > 0 {
			linesRead++
			line := strings.TrimSpace(string(frag))
			if line != "" && !fn([]byte(line)) {
				break
			}
		}
		if err != nil {
			break
		}
	}
}

type codexIndexEntry struct {
	threadName string
	updatedAt  string
}

func loadCodexSessionIndex(indexPath string) map[string]codexIndexEntry {
	out := make(map[string]codexIndexEntry)
	scanJSONLHead(indexPath, 0, func(raw []byte) bool {
		var row struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
			UpdatedAt  string `json:"updated_at"`
		}
		if json.Unmarshal(raw, &row) != nil {
			return true
		}
		id := strings.TrimSpace(row.ID)
		if id == "" {
			return true
		}
		out[id] = codexIndexEntry{
			threadName: cleanExternalTitle(row.ThreadName),
			updatedAt:  strings.TrimSpace(row.UpdatedAt),
		}
		return true
	})
	return out
}

func scanCodexSessions(root, targetRepo, profileID string, index map[string]codexIndexEntry) []externalScoredItem {
	files := collectRecentJSONLFiles(root, true, "")
	var out []externalScoredItem
	for _, f := range files {
		var sid, cwd, ts, title string
		scanJSONLHead(f.path, externalSessionMaxLines, func(raw []byte) bool {
			var env struct {
				Type      string          `json:"type"`
				Timestamp string          `json:"timestamp"`
				Payload   json.RawMessage `json:"payload"`
			}
			if json.Unmarshal(raw, &env) != nil {
				return true
			}
			if env.Type == "session_meta" && len(env.Payload) > 0 {
				var meta struct {
					ID        string `json:"id"`
					SessionID string `json:"session_id"`
					Cwd       string `json:"cwd"`
					Timestamp string `json:"timestamp"`
				}
				if json.Unmarshal(env.Payload, &meta) == nil {
					if sid == "" {
						sid = firstNonEmptyStr(meta.ID, meta.SessionID)
					}
					if cwd == "" {
						cwd = meta.Cwd
					}
					if ts == "" {
						ts = firstNonEmptyStr(meta.Timestamp, env.Timestamp)
					}
				}
				return true
			}
			if cwd != "" && normalizeRepoCompareKey(cwd) != targetRepo {
				return false
			}
			if title == "" && env.Type == "event_msg" && len(env.Payload) > 0 {
				var ev struct {
					Type    string `json:"type"`
					Message string `json:"message"`
					Text    string `json:"text"`
				}
				if json.Unmarshal(env.Payload, &ev) == nil && ev.Type == "user_message" {
					title = cleanExternalTitle(firstNonEmptyStr(ev.Message, ev.Text))
				}
			}
			if title == "" && env.Type == "response_item" && len(env.Payload) > 0 {
				var item struct {
					Role    string          `json:"role"`
					Content json.RawMessage `json:"content"`
				}
				if json.Unmarshal(env.Payload, &item) == nil && item.Role == "user" {
					title = cleanExternalTitle(extractMessageText(item.Content))
				}
			}
			return sid == "" || title == ""
		})
		if sid == "" || cwd == "" || normalizeRepoCompareKey(cwd) != targetRepo {
			continue
		}
		if idx, ok := index[sid]; ok {
			if idx.threadName != "" {
				title = idx.threadName
			}
			if idx.updatedAt != "" {
				ts = idx.updatedAt
			}
		}
		if title == "" {
			title = shortSessionLabel(sid)
		}
		updatedAt, sortTime := parseExternalTimestamp(ts, f.modTime)
		out = append(out, externalScoredItem{
			item: ExternalSessionItem{
				Source:          "codex",
				SourceLabel:     "Codex",
				ProfileID:       profileID,
				RemoteSessionID: sid,
				Title:           title,
				Repo:            cwd,
				UpdatedAt:       updatedAt,
				FilePath:        f.path,
			},
			sortTime: sortTime,
		})
	}
	return out
}

func scanClaudeSessions(root, targetRepo, profileID string) []externalScoredItem {
	files := collectRecentJSONLFiles(root, false, "")
	var out []externalScoredItem
	for _, f := range files {
		var sid, cwd, ts, title string
		scanJSONLHead(f.path, externalSessionMaxLines, func(raw []byte) bool {
			var env struct {
				Type      string `json:"type"`
				SessionID string `json:"sessionId"`
				Cwd       string `json:"cwd"`
				Timestamp string `json:"timestamp"`
				Message   struct {
					Role    string          `json:"role"`
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(raw, &env) != nil {
				return true
			}
			if sid == "" && env.SessionID != "" {
				sid = env.SessionID
			}
			if cwd == "" && env.Cwd != "" {
				cwd = env.Cwd
				if normalizeRepoCompareKey(cwd) != targetRepo {
					return false
				}
			}
			if ts == "" && env.Timestamp != "" {
				ts = env.Timestamp
			}
			if title == "" && env.Type == "user" && len(env.Message.Content) > 0 {
				title = cleanExternalTitle(extractMessageText(env.Message.Content))
			}
			return sid == "" || cwd == "" || title == ""
		})
		if sid == "" || cwd == "" || normalizeRepoCompareKey(cwd) != targetRepo {
			continue
		}
		if title == "" {
			title = shortSessionLabel(sid)
		}
		updatedAt, sortTime := parseExternalTimestamp(ts, f.modTime)
		out = append(out, externalScoredItem{
			item: ExternalSessionItem{
				Source:          "claude",
				SourceLabel:     "Claude",
				ProfileID:       profileID,
				RemoteSessionID: sid,
				Title:           title,
				Repo:            cwd,
				UpdatedAt:       updatedAt,
				FilePath:        f.path,
			},
			sortTime: sortTime,
		})
	}
	return out
}

func scanCodeBuddySessions(root, targetRepo, profileID string) []externalScoredItem {
	files := collectRecentJSONLFiles(root, false, ".file-rollback.ndjson")
	var out []externalScoredItem
	for _, f := range files {
		var sid, cwd, ts, aiTitle, userTitle string
		scanJSONLHead(f.path, externalSessionMaxLines, func(raw []byte) bool {
			var env struct {
				Type      string          `json:"type"`
				SessionID string          `json:"sessionId"`
				Cwd       string          `json:"cwd"`
				Timestamp json.RawMessage `json:"timestamp"`
				Title     string          `json:"title"`
				Content   json.RawMessage `json:"content"`
				Text      string          `json:"text"`
				Message   struct {
					Role    string          `json:"role"`
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			}
			if json.Unmarshal(raw, &env) != nil {
				return true
			}
			if sid == "" && env.SessionID != "" {
				sid = env.SessionID
			}
			if cwd == "" && env.Cwd != "" {
				cwd = env.Cwd
				if normalizeRepoCompareKey(cwd) != targetRepo {
					return false
				}
			}
			if ts == "" && len(env.Timestamp) > 0 {
				ts = parseRawTimestampString(env.Timestamp)
			}
			if aiTitle == "" && env.Type == "ai-title" {
				aiTitle = cleanExternalTitle(firstNonEmptyStr(env.Title, env.Text, extractMessageText(env.Content)))
			}
			if userTitle == "" && (env.Type == "user" || env.Message.Role == "user") && len(env.Message.Content) > 0 {
				userTitle = cleanExternalTitle(extractMessageText(env.Message.Content))
			}
			return sid == "" || cwd == "" || aiTitle == ""
		})
		if sid == "" || cwd == "" || normalizeRepoCompareKey(cwd) != targetRepo {
			continue
		}
		title := firstNonEmptyStr(aiTitle, userTitle, shortSessionLabel(sid))
		updatedAt, sortTime := parseExternalTimestamp(ts, f.modTime)
		out = append(out, externalScoredItem{
			item: ExternalSessionItem{
				Source:          "codebuddy",
				SourceLabel:     "CodeBuddy",
				ProfileID:       profileID,
				RemoteSessionID: sid,
				Title:           title,
				Repo:            cwd,
				UpdatedAt:       updatedAt,
				FilePath:        f.path,
			},
			sortTime: sortTime,
		})
	}
	return out
}

func extractMessageText(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		for _, p := range parts {
			if strings.TrimSpace(p.Text) != "" && (p.Type == "" || p.Type == "text" || p.Type == "input_text") {
				return p.Text
			}
		}
	}
	return ""
}

func cleanExternalTitle(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func shortSessionLabel(id string) string {
	id = strings.TrimSpace(id)
	if len(id) > 12 {
		id = id[:12]
	}
	return "外部会话 · " + id
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseRawTimestampString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var ms int64
	if json.Unmarshal(raw, &ms) == nil && ms > 0 {
		return time.UnixMilli(ms).UTC().Format(time.RFC3339)
	}
	return ""
}

func parseExternalTimestamp(ts string, fallback time.Time) (string, time.Time) {
	ts = strings.TrimSpace(ts)
	if ts != "" {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			return t.UTC().Format(time.RFC3339), t.UTC()
		}
		if t, err := time.Parse(time.RFC3339, ts); err == nil {
			return t.UTC().Format(time.RFC3339), t.UTC()
		}
	}
	if !fallback.IsZero() {
		return fallback.UTC().Format(time.RFC3339), fallback.UTC()
	}
	return "", time.Time{}
}
