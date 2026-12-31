package app

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

func (s *Service) resolveSessionsDir() string {
	if s.sessionsDir != "" {
		return s.sessionsDir
	}
	if env := strings.TrimSpace(os.Getenv("DFS_FLOW_SESSIONS_DIR")); env != "" {
		return env
	}
	if env := strings.TrimSpace(os.Getenv("DFS_FLOW_CONFIG_DIR")); env != "" {
		return filepath.Join(env, "sessions")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return filepath.Join(cfgDir, "dfs-flow", "sessions")
	}
	return filepath.Join(os.TempDir(), "dfs-flow", "sessions")
}

func validSessionID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		isLower := r >= 'a' && r <= 'z'
		isUpper := r >= 'A' && r <= 'Z'
		isDigit := r >= '0' && r <= '9'
		if !isLower && !isUpper && !isDigit && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "sess-" + hex.EncodeToString(b[:])
}

func newMessageID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "msg-" + hex.EncodeToString(b[:])
}

func (s *Service) sessionFileMu(sessionID string) *sync.Mutex {
	key := strings.TrimSpace(sessionID)
	mu, _ := s.sessionLocks.LoadOrStore(key, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

func (s *Service) sessionDirPath(sessionID string) (string, error) {
	id := strings.TrimSpace(sessionID)
	if !validSessionID(id) {
		return "", appErr("input", "无效的会话标识", sessionID, "", false)
	}
	return filepath.Join(s.resolveSessionsDir(), id), nil
}

func loadSessionRecord(sessionDir string) (SessionRecord, error) {
	path := filepath.Join(sessionDir, sessionFileName)
	data, err := readRegularFile(path)
	if err != nil {
		return SessionRecord{}, appErr("evidence", "读取会话元数据失败", err.Error(), path, false)
	}
	if err := checkRecordSchemaVersion(data, SessionSchemaVersion, "会话元数据", path); err != nil {
		return SessionRecord{}, err
	}
	var rec SessionRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return SessionRecord{}, appErr("corrupt_record", "会话元数据 JSON 已损坏", err.Error(), path, false)
	}
	if rec.SchemaVersion == 0 {
		rec.SchemaVersion = SessionSchemaVersion
	}
	if rec.Title == "" {
		rec.Title = defaultSessionTitle
	}
	return rec, nil
}

func saveSessionRecord(sessionDir string, rec SessionRecord) error {
	rec.SchemaVersion = SessionSchemaVersion
	path := filepath.Join(sessionDir, sessionFileName)
	if err := writeAtomicJSON(path, rec); err != nil {
		return appErr("evidence", "保存会话元数据失败", err.Error(), path, false)
	}
	return nil
}

func loadSessionMessages(sessionDir string) ([]SessionMessage, error) {
	path := filepath.Join(sessionDir, sessionMessagesFileName)
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []SessionMessage{}, nil
		}
		return nil, appErr("evidence", "读取会话消息失败", err.Error(), path, false)
	}
	defer func() { _ = f.Close() }()

	out := make([]SessionMessage, 0, 16)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m SessionMessage
		if json.Unmarshal([]byte(line), &m) != nil {
			// 容忍单行损坏 JSONL，避免历史会话整体不可读。
			continue
		}
		out = append(out, m)
	}
	if err := sc.Err(); err != nil {
		return nil, appErr("evidence", "扫描会话消息失败", err.Error(), path, false)
	}
	return out, nil
}

func appendSessionMessage(sessionDir string, msg SessionMessage) error {
	path := filepath.Join(sessionDir, sessionMessagesFileName)
	data, err := json.Marshal(msg)
	if err != nil {
		return appErr("evidence", "序列化会话消息失败", err.Error(), path, false)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return appErr("evidence", "打开会话消息文件失败", err.Error(), path, false)
	}
	_, writeErr := f.Write(append(data, '\n'))
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return appErr("evidence", "写入会话消息失败", err.Error(), path, false)
	}
	return nil
}

func writeSessionMessages(sessionDir string, msgs []SessionMessage) error {
	var buf bytes.Buffer
	for _, m := range msgs {
		data, err := json.Marshal(m)
		if err != nil {
			return appErr("evidence", "序列化会话消息失败", err.Error(), sessionDir, false)
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}
	path := filepath.Join(sessionDir, sessionMessagesFileName)
	if err := writeAtomicBytes(path, buf.Bytes()); err != nil {
		return appErr("evidence", "写回会话消息失败", err.Error(), path, false)
	}
	return nil
}

func clipTitleRunes(s string, maxRunes int) string {
	t := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	if utf8.RuneCountInString(t) <= maxRunes {
		return t
	}
	runes := []rune(t)
	return string(runes[:maxRunes]) + "…"
}
