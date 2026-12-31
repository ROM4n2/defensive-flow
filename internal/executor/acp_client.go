package executor

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type acpClient struct {
	req       InvokeRequest
	proc      proc.Process
	writeDiag func([]byte)
	emitter   *eventEmitter
	guard     *StrictGuard
	redactor  *proc.SecretRedactor

	mu             sync.Mutex
	text           strings.Builder
	pendingKind    StreamEventKind
	pendingBuf     strings.Builder
	pendingSince   time.Time
	compaction     turnCompactionTracker
	toolEvents     atomic.Int64
	deniedRequests atomic.Int64

	controlsMu sync.Mutex
	controls   workflow.SessionControlsSnapshot
	onControls func(workflow.SessionControlsSnapshot)
}

func (c *acpClient) beginTurn(req InvokeRequest, writeDiag func([]byte)) {
	redactor := proc.DefaultEnvRedactor()
	if req.Guard != nil && req.Guard.Redactor != nil {
		redactor = req.Guard.Redactor
	}
	c.mu.Lock()
	c.req = req
	if writeDiag != nil {
		c.writeDiag = writeDiag
	}
	nextGuard := NewStrictGuard(req.Guard)
	if nextGuard != nil && c.guard != nil && c.guard.IsPaused() &&
		c.guard.cfg.TributaryID == nextGuard.cfg.TributaryID &&
		c.guard.cfg.policyVersion() == nextGuard.cfg.policyVersion() {
		nextGuard.mu.Lock()
		nextGuard.paused = true
		nextGuard.pauseReason = c.guard.pauseReason
		nextGuard.pauseNotified = true
		nextGuard.mu.Unlock()
	}
	c.guard = nextGuard
	c.redactor = redactor
	c.emitter = newEventEmitter(req)
	c.text.Reset()
	c.pendingBuf.Reset()
	c.pendingKind = ""
	c.pendingSince = time.Time{}
	c.compaction.reset()
	c.mu.Unlock()
	c.toolEvents.Store(0)
	c.deniedRequests.Store(0)
}

func (c *acpClient) currentGuard() *StrictGuard {
	c.mu.Lock()
	g := c.guard
	c.mu.Unlock()
	return g
}

func (c *acpClient) currentRedactor() *proc.SecretRedactor {
	c.mu.Lock()
	r := c.redactor
	c.mu.Unlock()
	return r
}

func (c *acpClient) currentReq() InvokeRequest {
	c.mu.Lock()
	req := c.req
	c.mu.Unlock()
	return req
}

func (c *acpClient) emitEvent(ev StreamEvent) {
	c.mu.Lock()
	em := c.emitter
	red := c.redactor
	c.mu.Unlock()
	if red != nil {
		ev.Summary = red.Redact(ev.Summary)
		ev.Detail = red.Redact(ev.Detail)
	}
	em.emit(ev)
}

func (c *acpClient) writeDiagSafe(b []byte) {
	c.mu.Lock()
	fn := c.writeDiag
	c.mu.Unlock()
	if fn != nil {
		fn(b)
	}
}

func (c *acpClient) drainPendingLocked() (StreamEvent, bool) {
	if c.pendingBuf.Len() == 0 {
		return StreamEvent{}, false
	}
	kind := c.pendingKind
	fullText := c.pendingBuf.String()
	c.pendingBuf.Reset()
	c.pendingKind = ""
	c.pendingSince = time.Time{}
	title := "输出"
	if kind == StreamThinking {
		title = "推理"
	}
	return StreamEvent{
		Kind:    kind,
		Title:   title,
		Summary: clipSummary(fullText, 220),
		Detail:  fullText,
	}, true
}

func (c *acpClient) appendChunk(kind StreamEventKind, text string) {
	if text == "" {
		return
	}
	var toEmit []StreamEvent
	c.mu.Lock()
	if c.pendingKind != "" && c.pendingKind != kind {
		if ev, ok := c.drainPendingLocked(); ok {
			toEmit = append(toEmit, ev)
		}
	}
	if c.pendingBuf.Len() == 0 {
		c.pendingKind = kind
		c.pendingSince = time.Now()
	}
	c.pendingBuf.WriteString(text)
	maxBytes := 32
	maxAge := 45 * time.Millisecond
	if kind == StreamThinking {
		maxBytes = 64
		maxAge = 80 * time.Millisecond
	}
	shouldFlush := c.pendingBuf.Len() >= maxBytes ||
		strings.Contains(text, "\n") ||
		time.Since(c.pendingSince) >= maxAge
	if shouldFlush {
		if ev, ok := c.drainPendingLocked(); ok {
			toEmit = append(toEmit, ev)
		}
	}
	c.mu.Unlock()
	for _, ev := range toEmit {
		c.emitEvent(ev)
	}
}

func (c *acpClient) flushPending() {
	c.mu.Lock()
	ev, ok := c.drainPendingLocked()
	c.mu.Unlock()
	if ok {
		c.emitEvent(ev)
	}
}

func (c *acpClient) finalizeCompaction(cancelled bool) *workflow.CompactionEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.compaction.finalize(cancelled)
}

func (c *acpClient) result(version, sessionID string) InvokeResult {
	c.mu.Lock()
	text := c.text.String()
	g := c.guard
	c.mu.Unlock()
	res := InvokeResult{
		Text:           text,
		ToolEvents:     int(c.toolEvents.Load()),
		DeniedRequests: int(c.deniedRequests.Load()),
		Version:        version,
		SessionID:      sessionID,
	}
	if g != nil {
		st := g.Stats()
		res.GuardPaused = g.IsPaused()
		res.GuardStats = &st
	}
	return res
}

func (c *acpClient) SessionUpdate(_ context.Context, params acp.SessionNotification) error {
	c.proc.TouchActivity()
	if chunk := params.Update.AgentMessageChunk; chunk != nil && chunk.Content.Text != nil {
		text := chunk.Content.Text.Text
		c.mu.Lock()
		c.text.WriteString(text)
		c.mu.Unlock()
		c.writeDiagSafe([]byte(text))
		c.appendChunk(StreamTextDelta, text)
	}
	if thought := params.Update.AgentThoughtChunk; thought != nil && thought.Content.Text != nil {
		text := thought.Content.Text.Text
		c.appendChunk(StreamThinking, text)
	}
	if tc := params.Update.ToolCall; tc != nil {
		c.flushPending()
		c.toolEvents.Add(1)
		path := ""
		if len(tc.Locations) > 0 {
			path = tc.Locations[0].Path
		}
		detail := formatToolDetail(tc.RawInput, tc.RawOutput, tc.Content, path)
		c.emitEvent(StreamEvent{
			Kind:    StreamToolCall,
			Title:   tc.Title,
			Summary: string(tc.Kind),
			Detail:  detail,
			Path:    path,
			Status:  string(tc.Status),
		})
	}
	if tcu := params.Update.ToolCallUpdate; tcu != nil {
		c.flushPending()
		status := ""
		if v, ok := tcu.Status.Value(); ok {
			status = string(v)
		}
		title := ""
		if v, ok := tcu.Title.Value(); ok {
			title = v
		}
		path := ""
		if locs, ok := tcu.Locations.Value(); ok && len(locs) > 0 {
			path = locs[0].Path
		}
		var rawIn, rawOut []byte
		if v, ok := tcu.RawInput.Value(); ok {
			rawIn = v
		}
		if v, ok := tcu.RawOutput.Value(); ok {
			rawOut = v
		}
		var contents []acp.ToolCallContent
		if v, ok := tcu.Content.Value(); ok {
			contents = v
		}
		detail := formatToolDetail(rawIn, rawOut, contents, path)
		c.emitEvent(StreamEvent{
			Kind:   StreamToolResult,
			Title:  title,
			Detail: detail,
			Path:   path,
			Status: status,
		})
	}
	if cu := params.Update.CompactionUpdate; cu != nil {
		red := c.currentRedactor()
		c.mu.Lock()
		c.compaction.handleCompactionUpdate(cu, red)
		c.mu.Unlock()
	}
	if cc := params.Update.CompactionSummaryChunk; cc != nil {
		red := c.currentRedactor()
		c.mu.Lock()
		c.compaction.handleCompactionSummaryChunk(cc, red)
		c.mu.Unlock()
	}
	c.handleControlsUpdate(params.Update)
	return nil
}

const maxToolDetailBytes = 4096

func formatToolDetail(rawIn, rawOut []byte, contents []acp.ToolCallContent, path string) string {
	var parts []string
	if strings.TrimSpace(path) != "" {
		parts = append(parts, "路径: "+path)
	}
	if s := strings.TrimSpace(string(rawIn)); s != "" && s != "null" && s != "{}" {
		parts = append(parts, "输入:\n"+s)
	}
	if s := strings.TrimSpace(string(rawOut)); s != "" && s != "null" {
		parts = append(parts, "输出:\n"+s)
	}
	for _, item := range contents {
		if item.Content != nil && item.Content.Content.Text != nil {
			if t := strings.TrimSpace(item.Content.Content.Text.Text); t != "" {
				parts = append(parts, t)
			}
		} else if item.Diff != nil {
			parts = append(parts, "diff: "+item.Diff.Path)
		}
	}
	out := strings.Join(parts, "\n\n")
	if len(out) > maxToolDetailBytes {
		return out[:maxToolDetailBytes] + "\n…（已截断）"
	}
	return out
}
