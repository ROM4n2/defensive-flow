package app

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	maxSessionToolEvents           = 64
	maxSessionToolDetailBytes      = 4 * 1024
	maxSessionMessageContentBytes  = 512 * 1024
	maxSessionMessageThinkingBytes = 256 * 1024
	maxSessionErrorBytes           = 16 * 1024
	maxSessionJSONLLineBytes       = 2 * 1024 * 1024
	maxSessionCardTextBytes        = 64 * 1024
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
	return loadSessionMessagesWithDiag(sessionDir, nil)
}

func (s *Service) loadSessionMessages(sessionDir string) ([]SessionMessage, error) {
	if s == nil {
		return loadSessionMessagesWithDiag(sessionDir, nil)
	}
	return loadSessionMessagesWithDiag(sessionDir, s.RecordDiagEvent)
}

func loadSessionMessagesWithDiag(sessionDir string, record func(DiagLogEntry)) ([]SessionMessage, error) {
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
	var lineNum, corruptCount, firstCorruptLine int
	for sc.Scan() {
		lineNum++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m SessionMessage
		if json.Unmarshal([]byte(line), &m) != nil {
			// 容忍单行损坏 JSONL，避免历史会话整体不可读，并记录汇总诊断。
			corruptCount++
			if firstCorruptLine == 0 {
				firstCorruptLine = lineNum
			}
			continue
		}
		out = append(out, m)
	}
	if err := sc.Err(); err != nil {
		return nil, appErr("evidence", "扫描会话消息失败", err.Error(), path, false)
	}
	if corruptCount > 0 && record != nil {
		record(DiagLogEntry{
			Source:  "session",
			Level:   "warn",
			Op:      "load_messages_corrupt_line",
			OK:      false,
			Code:    "corrupt_record",
			Message: "会话消息 JSONL 存在损坏行，已跳过",
			Detail:  fmt.Sprintf("corrupt_count=%d first_line=%d", corruptCount, firstCorruptLine),
			Meta: map[string]string{
				"path":          path,
				"corrupt_count": strconv.Itoa(corruptCount),
				"first_line":    strconv.Itoa(firstCorruptLine),
			},
		})
	}
	return out, nil
}

func sanitizeSessionToolEvent(ev SessionToolEvent, detailMaxBytes int) SessionToolEvent {
	ev.Title = truncateHeadTailUTF8(ev.Title, detailMaxBytes)
	ev.Summary = truncateHeadTailUTF8(ev.Summary, detailMaxBytes)
	ev.Detail = truncateHeadTailUTF8(ev.Detail, detailMaxBytes)
	return ev
}

// appendBoundedToolEvent 在流式收集阶段限制工具事件数量与单条详情体积，保留首尾上下文并插入省略标记。
func appendBoundedToolEvent(tools []SessionToolEvent, omitted *int, ev SessionToolEvent) []SessionToolEvent {
	ev = sanitizeSessionToolEvent(ev, maxSessionToolDetailBytes)
	if len(tools) < maxSessionToolEvents {
		return append(tools, ev)
	}
	const headKeep = maxSessionToolEvents / 2
	if omitted != nil {
		if *omitted == 0 {
			// 首次溢出时 index=headKeep 与 index=headKeep+1 均被折叠。
			*omitted = 2
		} else {
			*omitted++
		}
		tools[headKeep] = SessionToolEvent{
			Kind:    "tool_omitted",
			Title:   fmt.Sprintf("省略 %d 条工具事件", *omitted),
			Summary: fmt.Sprintf("...[omitted %d tool events]...", *omitted),
		}
	}
	copy(tools[headKeep+1:], tools[headKeep+2:])
	tools[maxSessionToolEvents-1] = ev
	return tools
}

func boundSessionToolEvents(raw []SessionToolEvent, detailMaxBytes int) []SessionToolEvent {
	if len(raw) == 0 {
		return nil
	}
	if len(raw) <= maxSessionToolEvents {
		out := make([]SessionToolEvent, len(raw))
		for i, ev := range raw {
			out[i] = sanitizeSessionToolEvent(ev, detailMaxBytes)
		}
		return out
	}
	const headKeep = maxSessionToolEvents / 2
	const tailKeep = maxSessionToolEvents - headKeep - 1
	omitted := len(raw) - (headKeep + tailKeep)
	out := make([]SessionToolEvent, 0, maxSessionToolEvents)
	for _, ev := range raw[:headKeep] {
		out = append(out, sanitizeSessionToolEvent(ev, detailMaxBytes))
	}
	out = append(out, SessionToolEvent{
		Kind:    "tool_omitted",
		Title:   fmt.Sprintf("省略 %d 条工具事件", omitted),
		Summary: fmt.Sprintf("...[omitted %d tool events]...", omitted),
	})
	for _, ev := range raw[len(raw)-tailKeep:] {
		out = append(out, sanitizeSessionToolEvent(ev, detailMaxBytes))
	}
	return out
}

func boundSessionMessageForStorage(msg SessionMessage) SessionMessage {
	msg.Content = truncateHeadTailUTF8(msg.Content, maxSessionMessageContentBytes)
	msg.Thinking = truncateHeadTailUTF8(msg.Thinking, maxSessionMessageThinkingBytes)
	msg.Error = truncateHeadTailUTF8(msg.Error, maxSessionErrorBytes)
	if len(msg.Tools) > 0 {
		msg.Tools = boundSessionToolEvents(msg.Tools, maxSessionToolDetailBytes)
	}
	return msg
}

func shrinkSessionMessageCards(msg *SessionMessage, cardMaxBytes int) {
	if msg.WorkerResult != nil {
		cp := *msg.WorkerResult
		if len(cp.Patch) > cardMaxBytes {
			cp.Patch = truncateHeadTailUTF8(cp.Patch, cardMaxBytes)
			cp.Truncated = true
		}
		msg.WorkerResult = &cp
	}
	if msg.VerifyResult != nil {
		cp := *msg.VerifyResult
		if len(cp.Output) > cardMaxBytes {
			cp.Output = truncateHeadTailUTF8(cp.Output, cardMaxBytes)
		}
		msg.VerifyResult = &cp
	}
	if msg.Confluence != nil {
		cp := *msg.Confluence
		if len(cp.Patch) > cardMaxBytes {
			cp.Patch = truncateHeadTailUTF8(cp.Patch, cardMaxBytes)
			cp.Truncated = true
		}
		if len(cp.VerifyOutput) > cardMaxBytes {
			cp.VerifyOutput = truncateHeadTailUTF8(cp.VerifyOutput, cardMaxBytes)
		}
		msg.Confluence = &cp
	}
}

func marshalBoundedSessionMessage(msg SessionMessage, path string) ([]byte, error) {
	msg = boundSessionMessageForStorage(msg)
	data, err := json.Marshal(msg)
	if err != nil {
		return nil, appErr("evidence", "序列化会话消息失败", err.Error(), path, false)
	}
	if len(data) < maxSessionJSONLLineBytes {
		return data, nil
	}

	// Stage 1: 处理 JSON 转义膨胀或大型卡片输出，保证单行严格低于 2 MiB（远低于 4 MiB 扫描上限）。
	msg.Content = truncateHeadTailUTF8(msg.Content, 128*1024)
	msg.Thinking = truncateHeadTailUTF8(msg.Thinking, 64*1024)
	msg.Error = truncateHeadTailUTF8(msg.Error, 8*1024)
	if len(msg.Tools) > 0 {
		msg.Tools = boundSessionToolEvents(slices.Clone(msg.Tools), 1024)
	}
	shrinkSessionMessageCards(&msg, maxSessionCardTextBytes)
	data, err = json.Marshal(msg)
	if err != nil {
		return nil, appErr("evidence", "序列化会话消息失败", err.Error(), path, false)
	}
	if len(data) < maxSessionJSONLLineBytes {
		return data, nil
	}

	// Stage 2: 极端转义场景下进一步收紧正文、思维链、工具事件与卡片预览。
	msg.Content = truncateHeadTailUTF8(msg.Content, 16*1024)
	msg.Thinking = truncateHeadTailUTF8(msg.Thinking, 4*1024)
	msg.Error = truncateHeadTailUTF8(msg.Error, 2*1024)
	if len(msg.Tools) > 0 {
		msg.Tools = []SessionToolEvent{{
			Kind:    "tool_omitted",
			Title:   "工具事件已压缩",
			Summary: fmt.Sprintf("...[omitted %d tool events to fit JSONL line bound]...", len(msg.Tools)),
		}}
	}
	shrinkSessionMessageCards(&msg, 4*1024)
	data, err = json.Marshal(msg)
	if err != nil {
		return nil, appErr("evidence", "序列化会话消息失败", err.Error(), path, false)
	}
	if len(data) >= maxSessionJSONLLineBytes {
		return nil, appErr("evidence", "会话消息序列化后超出单行体积上限", fmt.Sprintf("bytes=%d max=%d", len(data), maxSessionJSONLLineBytes), path, false)
	}
	return data, nil
}

func appendSessionMessage(sessionDir string, msg SessionMessage) error {
	path := filepath.Join(sessionDir, sessionMessagesFileName)
	data, err := marshalBoundedSessionMessage(msg, path)
	if err != nil {
		return err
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
	path := filepath.Join(sessionDir, sessionMessagesFileName)
	for _, m := range msgs {
		data, err := marshalBoundedSessionMessage(m, path)
		if err != nil {
			return err
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}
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
