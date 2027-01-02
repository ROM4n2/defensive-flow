package executor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// StreamEventKind 定义统一结构化执行事件类型。
type StreamEventKind string

const (
	StreamLifecycle        StreamEventKind = "lifecycle"
	StreamThinking         StreamEventKind = "thinking"
	StreamTextDelta        StreamEventKind = "text_delta"
	StreamToolCall         StreamEventKind = "tool_call"
	StreamToolResult       StreamEventKind = "tool_result"
	StreamCommandOutput    StreamEventKind = "command_output"
	StreamFileChange       StreamEventKind = "file_change"
	StreamPermissionDenied StreamEventKind = "permission_denied"
	StreamArtifact         StreamEventKind = "artifact"
	StreamError            StreamEventKind = "error"
)

// StreamEvent 描述一次 Agent 执行过程中的单条结构化事件。
type StreamEvent struct {
	Seq       int64                  `json:"seq"`
	Kind      StreamEventKind        `json:"kind"`
	Role      workflow.Role          `json:"role,omitempty"`
	ProfileID string                 `json:"profile_id,omitempty"`
	Title     string                 `json:"title,omitempty"`
	Summary   string                 `json:"summary,omitempty"`
	Detail    string                 `json:"detail,omitempty"`
	Path      string                 `json:"path,omitempty"`
	Status    string                 `json:"status,omitempty"`
	Usage     *workflow.UsageSummary `json:"usage,omitempty"`
	Timestamp time.Time              `json:"timestamp"`
}

// StreamHandler 接收单次执行过程中的结构化事件，可为 nil。
type StreamHandler func(StreamEvent)

type eventEmitter struct {
	role      workflow.Role
	profileID string
	onEvent   StreamHandler
	seq       atomic.Int64
}

func newEventEmitter(req InvokeRequest) *eventEmitter {
	return &eventEmitter{
		role:      req.Role,
		profileID: req.Profile.ID,
		onEvent:   req.OnEvent,
	}
}

func (e *eventEmitter) emit(ev StreamEvent) {
	if e == nil || e.onEvent == nil {
		return
	}
	ev.Seq = e.seq.Add(1)
	if ev.Role == "" {
		ev.Role = e.role
	}
	if ev.ProfileID == "" {
		ev.ProfileID = e.profileID
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	e.onEvent(ev)
}

// lineStreamWriter 按行解析 JSONL/NDJSON 并同时保留脱敏有界诊断输出、错误状态与非 JSON 纯文本回退。
type lineStreamWriter struct {
	mu             sync.Mutex
	pending        []byte
	pendingDropped int
	raw            boundedTextBuffer
	extracted      boundedTextBuffer
	sawJSON        bool
	sessionID      string
	lastErr        string
	diag           io.Writer
	redactor       *proc.SecretRedactor
	maxPending     int
	parseLine      func(line string) (handled bool, text string)
	onPlain        func(line string)
}

func (w *lineStreamWriter) SessionID() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sessionID
}

// LastError 返回流中最近一次显式报告的脱敏错误文本。
func (w *lineStreamWriter) LastError() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.lastErr
}

func (w *lineStreamWriter) setSessionIDLocked(id string) {
	if strings.TrimSpace(id) != "" {
		w.sessionID = strings.TrimSpace(id)
	}
}

func (w *lineStreamWriter) redactLocked(s string) string {
	if s == "" {
		return s
	}
	return w.redactor.Redact(s)
}

func (w *lineStreamWriter) setLastErrorLocked(msg string) {
	t := strings.TrimSpace(msg)
	if t == "" {
		return
	}
	w.lastErr = truncateHeadTailUTF8(w.redactLocked(t), maxStreamErrorBytes)
}

func (w *lineStreamWriter) appendPendingLocked(p []byte, limit int) {
	if len(p) == 0 {
		return
	}
	avail := limit - len(w.pending)
	if avail <= 0 {
		w.pendingDropped += len(p)
		return
	}
	if len(p) > avail {
		w.pending = append(w.pending, p[:avail]...)
		w.pendingDropped += len(p) - avail
		return
	}
	w.pending = append(w.pending, p...)
}

func (w *lineStreamWriter) flushPendingLocked() {
	if w.pendingDropped > 0 {
		end := trimTrailingIncompleteUTF8(w.pending)
		omitted := w.pendingDropped + (len(w.pending) - end)
		line := fmt.Sprintf("%s\n...[omitted %d bytes]...\n", w.pending[:end], omitted)
		w.pending = nil
		w.pendingDropped = 0
		w.processLineLocked(line, true)
		return
	}
	line := strings.TrimRight(string(w.pending), "\r")
	if cap(w.pending) > 64*1024 {
		w.pending = nil
	} else {
		w.pending = w.pending[:0]
	}
	w.processLineLocked(line, false)
}

func (w *lineStreamWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	limit := w.maxPending
	if limit <= 0 {
		limit = defaultMaxBufferedTextBytes
	}
	remaining := p
	for len(remaining) > 0 {
		idx := bytes.IndexByte(remaining, '\n')
		if idx < 0 {
			w.appendPendingLocked(remaining, limit)
			break
		}
		w.appendPendingLocked(remaining[:idx], limit)
		w.flushPendingLocked()
		remaining = remaining[idx+1:]
	}
	return len(p), nil
}

func (w *lineStreamWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.pending) > 0 || w.pendingDropped > 0 {
		w.flushPendingLocked()
	}
}

func (w *lineStreamWriter) processLineLocked(line string, truncated bool) {
	if w.diag != nil {
		_, _ = io.WriteString(w.diag, w.redactLocked(line)+"\n")
	}
	w.raw.WriteString(line)
	w.raw.WriteString("\n")
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}
	if !truncated && strings.HasPrefix(trimmed, "{") && json.Valid([]byte(trimmed)) {
		if handled, text := w.parseLine(trimmed); handled {
			w.sawJSON = true
			if text != "" {
				w.extracted.WriteString(text)
			}
			return
		}
	}
	if w.onPlain != nil {
		w.onPlain(line)
	}
}

func (w *lineStreamWriter) Text() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sawJSON {
		return strings.TrimSpace(w.extracted.String())
	}
	return w.raw.String()
}

func newCodexStreamWriter(req InvokeRequest) *lineStreamWriter {
	emitter := newEventEmitter(req)
	w := &lineStreamWriter{
		diag:     req.DiagnosticLog,
		redactor: resolveRedactor(req),
		onPlain: func(line string) {
			emitter.emit(StreamEvent{
				Kind:    StreamTextDelta,
				Title:   "输出",
				Summary: clipSummary(line, 180),
				Detail:  line,
			})
		},
	}
	w.parseLine = func(line string) (bool, string) {
		var env struct {
			Type     string           `json:"type"`
			ThreadID string           `json:"thread_id"`
			Message  string           `json:"message"`
			Usage    *rawUsagePayload `json:"usage"`
			Error    *struct {
				Message string `json:"message"`
			} `json:"error"`
			Item *struct {
				ID               string `json:"id"`
				Type             string `json:"type"`
				Text             string `json:"text"`
				Command          string `json:"command"`
				AggregatedOutput string `json:"aggregated_output"`
				ExitCode         *int   `json:"exit_code"`
				Status           string `json:"status"`
				Name             string `json:"name"`
				Changes          []struct {
					Path string `json:"path"`
					Kind string `json:"kind"`
				} `json:"changes"`
			} `json:"item"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil || env.Type == "" {
			return false, ""
		}
		switch env.Type {
		case "thread.started":
			w.setSessionIDLocked(env.ThreadID)
			emitter.emit(StreamEvent{Kind: StreamLifecycle, Title: env.Type, Status: "ok"})
			return true, ""
		case "turn.started", "turn.completed":
			var usage *workflow.UsageSummary
			if env.Type == "turn.completed" {
				usage = buildUsageSummary(env.Usage, nil)
			}
			emitter.emit(StreamEvent{Kind: StreamLifecycle, Title: env.Type, Status: "ok", Usage: usage})
			return true, ""
		case "turn.failed", "error":
			msg := strings.TrimSpace(env.Message)
			if msg == "" && env.Error != nil {
				msg = strings.TrimSpace(env.Error.Message)
			}
			if msg == "" {
				msg = env.Type
			}
			w.setLastErrorLocked(msg)
			redMsg := w.redactLocked(msg)
			emitter.emit(StreamEvent{Kind: StreamError, Title: env.Type, Summary: clipSummary(redMsg, 220), Detail: truncateHeadTailUTF8(redMsg, maxToolDetailBytes), Status: "error"})
			return true, ""
		case "item.started", "item.completed":
			if env.Item == nil {
				return true, ""
			}
			it := env.Item
			switch it.Type {
			case "agent_message":
				if env.Type == "item.completed" && it.Text != "" {
					emitter.emit(StreamEvent{Kind: StreamTextDelta, Title: "结论输出", Summary: clipSummary(it.Text, 220), Detail: it.Text, Status: "completed"})
					return true, it.Text + "\n"
				}
				return true, ""
			case "reasoning":
				if it.Text != "" {
					emitter.emit(StreamEvent{Kind: StreamThinking, Title: "推理", Summary: clipSummary(it.Text, 220), Detail: it.Text, Status: env.Type})
				}
				return true, ""
			case "command_execution":
				kind := StreamToolCall
				status := "running"
				if env.Type == "item.completed" {
					kind = StreamCommandOutput
					status = it.Status
					if status == "" {
						status = "completed"
					}
					if it.ExitCode != nil && *it.ExitCode != 0 {
						status = "failed"
					}
				}
				emitter.emit(StreamEvent{
					Kind:    kind,
					Title:   "命令执行",
					Summary: clipSummary(it.Command, 180),
					Detail:  it.AggregatedOutput,
					Status:  status,
				})
				return true, ""
			case "file_change":
				var paths []string
				for _, ch := range it.Changes {
					if ch.Path != "" {
						paths = append(paths, ch.Path)
					}
				}
				primary := ""
				if len(paths) > 0 {
					primary = paths[0]
				}
				emitter.emit(StreamEvent{
					Kind:    StreamFileChange,
					Title:   "文件变更",
					Summary: clipSummary(strings.Join(paths, ", "), 200),
					Path:    primary,
					Status:  it.Status,
				})
				return true, ""
			case "mcp_tool_call":
				kind := StreamToolCall
				if env.Type == "item.completed" {
					kind = StreamToolResult
				}
				emitter.emit(StreamEvent{Kind: kind, Title: it.Name, Status: it.Status})
				return true, ""
			default:
				return true, ""
			}
		default:
			return true, ""
		}
	}
	return w
}

func newClaudeStreamWriter(req InvokeRequest) *lineStreamWriter {
	emitter := newEventEmitter(req)
	w := &lineStreamWriter{
		diag:     req.DiagnosticLog,
		redactor: resolveRedactor(req),
		onPlain: func(line string) {
			emitter.emit(StreamEvent{
				Kind:    StreamTextDelta,
				Title:   "输出",
				Summary: clipSummary(line, 180),
				Detail:  line,
			})
		},
	}
	var sawResult bool
	w.parseLine = func(line string) (bool, string) {
		var env struct {
			Type         string           `json:"type"`
			Subtype      string           `json:"subtype"`
			SessionID    string           `json:"session_id"`
			Result       string           `json:"result"`
			IsError      bool             `json:"is_error"`
			Usage        *rawUsagePayload `json:"usage"`
			TotalCostUSD *float64         `json:"total_cost_usd"`
			Error        json.RawMessage  `json:"error"`
			Message      json.RawMessage  `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &env); err != nil || env.Type == "" {
			return false, ""
		}
		var msgObj struct {
			Content []struct {
				Type    string          `json:"type"`
				Text    string          `json:"text"`
				Name    string          `json:"name"`
				Input   json.RawMessage `json:"input"`
				Content json.RawMessage `json:"content"`
				IsError bool            `json:"is_error"`
			} `json:"content"`
		}
		switch env.Type {
		case "system":
			w.setSessionIDLocked(env.SessionID)
			emitter.emit(StreamEvent{Kind: StreamLifecycle, Title: "system:" + env.Subtype, Status: "ok"})
			return true, ""
		case "assistant":
			if len(env.Message) == 0 || json.Unmarshal(env.Message, &msgObj) != nil {
				return true, ""
			}
			var texts []string
			for _, block := range msgObj.Content {
				switch block.Type {
				case "text":
					if block.Text != "" {
						emitter.emit(StreamEvent{Kind: StreamTextDelta, Title: "输出", Summary: clipSummary(block.Text, 220), Detail: block.Text})
						texts = append(texts, block.Text)
					}
				case "thinking":
					if block.Text != "" {
						emitter.emit(StreamEvent{Kind: StreamThinking, Title: "推理", Summary: clipSummary(block.Text, 220), Detail: block.Text})
					}
				case "tool_use":
					emitter.emit(StreamEvent{Kind: StreamToolCall, Title: block.Name, Summary: clipSummary(string(block.Input), 180), Detail: string(block.Input), Status: "running"})
				}
			}
			if sawResult {
				return true, ""
			}
			return true, strings.Join(texts, "\n")
		case "user":
			if len(env.Message) > 0 && json.Unmarshal(env.Message, &msgObj) == nil {
				for _, block := range msgObj.Content {
					if block.Type == "tool_result" {
						status := "ok"
						if block.IsError {
							status = "failed"
						}
						emitter.emit(StreamEvent{Kind: StreamToolResult, Title: "工具结果", Summary: clipSummary(string(block.Content), 180), Detail: string(block.Content), Status: status})
					}
				}
			}
			return true, ""
		case "result":
			w.setSessionIDLocked(env.SessionID)
			usage := buildUsageSummary(env.Usage, env.TotalCostUSD)
			if env.IsError {
				errMsg := strings.TrimSpace(env.Result)
				if errMsg == "" {
					errMsg = "result is_error=true"
				}
				w.setLastErrorLocked(errMsg)
				redMsg := w.redactLocked(errMsg)
				emitter.emit(StreamEvent{Kind: StreamError, Title: "执行失败", Summary: clipSummary(redMsg, 220), Detail: truncateHeadTailUTF8(redMsg, maxToolDetailBytes), Status: "error", Usage: usage})
				return true, ""
			}
			emitter.emit(StreamEvent{Kind: StreamLifecycle, Title: "result", Summary: clipSummary(env.Result, 220), Status: "completed", Usage: usage})
			if env.Result != "" {
				sawResult = true
				w.extracted.Reset()
				return true, env.Result
			}
			return true, ""
		case "error":
			errMsg := extractJSONErrorMessage(env.Result, line, env.Error, env.Message)
			w.setLastErrorLocked(errMsg)
			redMsg := w.redactLocked(errMsg)
			emitter.emit(StreamEvent{Kind: StreamError, Title: "error", Summary: clipSummary(redMsg, 220), Detail: truncateHeadTailUTF8(w.redactLocked(line), maxToolDetailBytes), Status: "error"})
			return true, ""
		default:
			return true, ""
		}
	}
	return w
}

func extractJSONErrorMessage(result, fallback string, rawFields ...json.RawMessage) string {
	if t := strings.TrimSpace(result); t != "" {
		return t
	}
	for _, raw := range rawFields {
		if len(raw) == 0 {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &obj) == nil && strings.TrimSpace(obj.Message) != "" {
			return strings.TrimSpace(obj.Message)
		}
	}
	if t := strings.TrimSpace(fallback); t != "" {
		return t
	}
	return "error"
}

func clipSummary(s string, maxBytes int) string {
	t := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	if len(t) <= maxBytes {
		return t
	}
	return truncateUTF8Bytes(t, maxBytes) + "…"
}
