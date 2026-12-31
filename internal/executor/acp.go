package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ACPDriver 通过原生 ACP stdio JSON-RPC 2.0 协议驱动异构 Agent（如 agy acp、opencode acp --pure）。
type ACPDriver struct {
	starter proc.Starter
}

// NewACPDriver 创建基于 proc.Starter 的 ACP 协议驱动。
func NewACPDriver(starter proc.Starter) *ACPDriver {
	if starter == nil {
		starter = proc.NewOSStarter()
	}
	return &ACPDriver{starter: starter}
}

func (d *ACPDriver) Invoke(ctx context.Context, req InvokeRequest) (InvokeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := PreflightStrictGuard(req); err != nil {
		return InvokeResult{}, err
	}
	bin, fullArgs, err := resolveACPInvocation(req.Profile)
	if err != nil {
		return InvokeResult{}, fmt.Errorf("acp resolve %s: %w", req.Profile.Command, err)
	}
	absWork, err := filepath.Abs(req.WorkDir)
	if err != nil {
		return InvokeResult{}, fmt.Errorf("acp resolve workdir: %w", err)
	}

	perm := req.effectivePermission()
	strict := req.Guard.isStrict()
	env, _ := buildACPSessionEnvForMode(req.Profile, perm, strict)
	ceiling := req.CeilingTimeout
	if ceiling <= 0 {
		ceiling = defaultExecutorCeiling
	}
	p, err := d.starter.Start(ctx, proc.Spec{
		Path:           bin,
		Args:           fullArgs,
		Dir:            absWork,
		Env:            env,
		IdleTimeout:    req.IdleTimeout,
		CeilingTimeout: ceiling,
		GracePeriod:    2 * time.Second,
	})
	if err != nil {
		return InvokeResult{}, fmt.Errorf("acp start %s: %w", req.Profile.ID, err)
	}

	strictGuard := NewStrictGuard(req.Guard)
	redactor := proc.DefaultEnvRedactor()
	if req.Guard != nil && req.Guard.Redactor != nil {
		redactor = req.Guard.Redactor
	}

	var (
		diagMu     sync.Mutex
		diagClosed bool
	)
	writeDiag := func(b []byte) {
		if req.DiagnosticLog == nil || len(b) == 0 {
			return
		}
		if redactor != nil {
			b = redactor.RedactBytes(b)
		}
		diagMu.Lock()
		if !diagClosed {
			_, _ = req.DiagnosticLog.Write(b)
		}
		diagMu.Unlock()
	}
	defer func() {
		diagMu.Lock()
		diagClosed = true
		diagMu.Unlock()
	}()

	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		buf := make([]byte, 4096)
		for {
			n, rerr := p.Stderr().Read(buf)
			if n > 0 {
				p.TouchActivity()
				writeDiag(buf[:n])
			}
			if rerr != nil {
				return
			}
		}
	}()

	req.WorkDir = absWork
	client := &acpClient{
		req:       req,
		proc:      p,
		writeDiag: writeDiag,
		emitter:   newEventEmitter(req),
		guard:     strictGuard,
		redactor:  redactor,
	}
	conn := acp.NewClientSideConnection(client, p.Stdin(), p.Stdout())
	var acpLogOut io.Writer = io.Discard
	if req.DiagnosticLog != nil {
		acpLogOut = diagWriterFunc(writeDiag)
	}
	conn.SetLogger(slog.New(slog.NewTextHandler(acpLogOut, &slog.HandlerOptions{Level: slog.LevelInfo})))

	var (
		sessionID acp.SessionId
		version   string
	)
	shutdown := func(sendCancel bool) (proc.Result, error) {
		if sendCancel && sessionID != "" {
			cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
			_ = conn.Cancel(cancelCtx, acp.CancelNotification{SessionId: sessionID})
			cancel()
		}
		_ = p.Stdin().Close()
		_ = p.Terminate(1 * time.Second)
		waitRes, waitErr := p.Wait()
		_ = p.Stdout().Close()
		_ = p.Stderr().Close()
		select {
		case <-stderrDone:
		case <-time.After(1 * time.Second):
		}
		select {
		case <-conn.Done():
		case <-time.After(1 * time.Second):
		}
		return waitRes, waitErr
	}

	initResp, err := conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientCapabilities: acp.ClientCapabilities{
			Fs: acp.FileSystemCapabilities{
				ReadTextFile:  true,
				WriteTextFile: perm == PermWorktreeWrite || perm == PermNativeShell,
			},
			Session: &acp.ClientSessionCapabilities{
				Compaction: &acp.CompactionCapabilities{},
			},
			Terminal: false,
		},
		ClientInfo: &acp.Implementation{
			Name:    "dfs-flow",
			Version: "0.1.0",
		},
	})
	if err != nil {
		waitRes, waitErr := shutdown(false)
		return client.result(version, string(sessionID)), classifyACPError("acp initialize", err, waitRes, waitErr)
	}
	if initResp.AgentInfo != nil {
		version = strings.TrimSpace(initResp.AgentInfo.Name + " " + initResp.AgentInfo.Version)
	}
	p.TouchActivity()

	sessResp, err := conn.NewSession(ctx, acp.NewSessionRequest{
		Cwd:        absWork,
		McpServers: []acp.McpServer{},
	})
	if err != nil {
		waitRes, waitErr := shutdown(false)
		return client.result(version, string(sessionID)), classifyACPError("acp new_session", err, waitRes, waitErr)
	}
	sessionID = sessResp.SessionId
	p.TouchActivity()

	promptResp, promptErr := conn.Prompt(ctx, acp.PromptRequest{
		SessionId: sessionID,
		Prompt:    buildACPPromptBlocks(req.Prompt, req.Attachments, initResp.AgentCapabilities.PromptCapabilities.Image),
	})
	client.flushPending()
	if promptErr != nil {
		waitRes, waitErr := shutdown(true)
		out := client.result(version, string(sessionID))
		out.Compaction = client.finalizeCompaction(ctx.Err() != nil)
		return out, classifyACPError("acp prompt", promptErr, waitRes, waitErr)
	}

	// 正常完成：先关 stdin 给 Agent 优雅退出窗口，再检查进程退出码与受控故障。
	_ = p.Stdin().Close()
	waitCh := make(chan struct {
		res proc.Result
		err error
	}, 1)
	go func() {
		r, e := p.Wait()
		waitCh <- struct {
			res proc.Result
			err error
		}{res: r, err: e}
	}()
	terminatedByClient := false
	var waitOutcome struct {
		res proc.Result
		err error
	}
	select {
	case waitOutcome = <-waitCh:
	case <-time.After(1 * time.Second):
		terminatedByClient = true
		_ = p.Terminate(1 * time.Second)
		waitOutcome = <-waitCh
	}
	_ = p.Stdout().Close()
	_ = p.Stderr().Close()
	select {
	case <-stderrDone:
	case <-time.After(1 * time.Second):
	}
	select {
	case <-conn.Done():
	case <-time.After(1 * time.Second):
	}
	if waitOutcome.res.Fault == proc.FaultIdleTimeout || waitOutcome.res.Fault == proc.FaultCeilingTimeout || waitOutcome.res.Fault == proc.FaultProcess {
		out := client.result(version, string(sessionID))
		out.Compaction = client.finalizeCompaction(false)
		out.StopReason = string(promptResp.StopReason)
		return out, classifyACPError("acp exit", waitOutcome.err, waitOutcome.res, waitOutcome.err)
	}
	if !terminatedByClient && (waitOutcome.res.Fault != proc.FaultNone || waitOutcome.res.ExitCode != 0) {
		if waitOutcome.err == nil {
			waitOutcome.err = fmt.Errorf("exit %d", waitOutcome.res.ExitCode)
		}
		out := client.result(version, string(sessionID))
		out.Compaction = client.finalizeCompaction(false)
		out.StopReason = string(promptResp.StopReason)
		return out, classifyACPError("acp exit", waitOutcome.err, waitOutcome.res, waitOutcome.err)
	}
	stopErr := acpPromptStopError(promptResp.StopReason)
	out := client.result(version, string(sessionID))
	out.Compaction = client.finalizeCompaction(promptResp.StopReason == acp.StopReasonCancelled)
	out.StopReason = string(promptResp.StopReason)
	return out, stopErr
}

func classifyACPError(stage string, rpcErr error, waitRes proc.Result, waitErr error) error {
	switch waitRes.Fault {
	case proc.FaultIdleTimeout:
		return errors.Join(proc.ErrIdle, waitErr, fmt.Errorf("%s: %w", stage, rpcErr))
	case proc.FaultCeilingTimeout:
		return errors.Join(proc.ErrCeiling, waitErr, fmt.Errorf("%s: %w", stage, rpcErr))
	case proc.FaultCancelled:
		if waitErr != nil {
			return fmt.Errorf("%s: %w", stage, waitErr)
		}
		return fmt.Errorf("%s: %w", stage, rpcErr)
	}
	return fmt.Errorf("%s: %w", stage, rpcErr)
}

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

func (c *acpClient) RequestPermission(ctx context.Context, params acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	c.proc.TouchActivity()
	req := c.currentReq()
	g := c.currentGuard()
	if req.DenyWrites {
		if blocked, reason := isCompactionWriteOrExecBlocked(params.ToolCall); blocked {
			c.flushPending()
			c.deniedRequests.Add(1)
			if g != nil {
				allLocs := allToolLocations(params.ToolCall)
				firstLoc := ""
				if len(allLocs) > 0 {
					firstLoc = allLocs[0]
				}
				g.RecordExternalDeny(GuardOperation{
					Operation:        "tool_call",
					TargetPath:       firstLoc,
					ToolCall:         &params.ToolCall,
					Write:            isWriteToolCall(params.ToolCall),
					IsCoordinatorMCP: hasCoordinatorMCPTitle(params.ToolCall),
				}, reason)
			}
			c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied permission during compaction (%s): %s\n", params.ToolCall.ToolCallId, reason)))
			c.emitEvent(StreamEvent{
				Kind:    StreamPermissionDenied,
				Title:   "压缩轮已拒绝操作",
				Summary: clipSummary(reason, 220),
				Status:  "denied",
			})
			if id, ok := pickPermissionOption(params.Options, acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways); ok {
				return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(id)}, nil
			}
			return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
		}
	}
	if g == nil && req.Permission == PermNativeShell {
		if resp, handled, hErr := c.handleInteractivePermission(ctx, req, params); handled {
			return resp, hErr
		}
	}
	var (
		allow  bool
		reason string
	)
	if g != nil {
		allLocs := allToolLocations(params.ToolCall)
		var firstLoc string
		var extraLocs []string
		if len(allLocs) > 0 {
			firstLoc = allLocs[0]
			extraLocs = allLocs[1:]
		}
		var extraOps []string
		if canon := canonicalToolOperation(params.ToolCall); canon != "" {
			extraOps = []string{canon}
		}
		eval := g.Evaluate(ctx, req, GuardOperation{
			Operation:        "tool_call",
			ExtraOperations:  extraOps,
			TargetPath:       firstLoc,
			ExtraTargetPaths: extraLocs,
			ToolCall:         &params.ToolCall,
			Write:            isWriteToolCall(params.ToolCall),
			IsCoordinatorMCP: hasCoordinatorMCPTitle(params.ToolCall),
		})
		allow = eval.Decision == workflow.GuardDecisionAllow
		reason = eval.Reason
	} else {
		allow, reason = evaluatePermission(req, params.ToolCall)
	}
	if allow {
		// 严格模式严禁选择 AllowAlways，防止外部 Agent 缓存授权绕过后续撤权。
		preferred := []acp.PermissionOptionKind{acp.PermissionOptionKindAllowOnce}
		if g == nil {
			preferred = append(preferred, acp.PermissionOptionKindAllowAlways)
		}
		if id, ok := pickPermissionOption(params.Options, preferred...); ok {
			return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(id)}, nil
		}
		return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
	}
	c.flushPending()
	c.deniedRequests.Add(1)
	c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied permission (%s): %s\n", params.ToolCall.ToolCallId, reason)))
	c.emitEvent(StreamEvent{
		Kind:    StreamPermissionDenied,
		Title:   "权限已拒绝",
		Summary: clipSummary(reason, 220),
		Status:  "denied",
	})
	if id, ok := pickPermissionOption(params.Options, acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways); ok {
		return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(id)}, nil
	}
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
}

func allToolLocations(tc acp.ToolCallUpdate) []string {
	locs, ok := tc.Locations.Value()
	if !ok || len(locs) == 0 {
		return nil
	}
	out := make([]string, 0, len(locs))
	for _, loc := range locs {
		out = append(out, loc.Path)
	}
	return out
}

func canonicalToolOperation(tc acp.ToolCallUpdate) string {
	kind, ok := tc.Kind.Value()
	if !ok {
		return ""
	}
	switch kind {
	case acp.ToolKindEdit, acp.ToolKindDelete, acp.ToolKindMove:
		return "write_file"
	case acp.ToolKindRead, acp.ToolKindSearch:
		return "read_file"
	case acp.ToolKindExecute:
		return "execute"
	default:
		return ""
	}
}

func isWriteToolCall(tc acp.ToolCallUpdate) bool {
	kind, ok := tc.Kind.Value()
	if !ok {
		return false
	}
	return kind == acp.ToolKindEdit || kind == acp.ToolKindDelete || kind == acp.ToolKindMove
}

func pickPermissionOption(opts []acp.PermissionOption, preferred ...acp.PermissionOptionKind) (acp.PermissionOptionId, bool) {
	for _, want := range preferred {
		for _, opt := range opts {
			if opt.Kind == want {
				return opt.OptionId, true
			}
		}
	}
	return "", false
}

func (c *acpClient) ReadTextFile(ctx context.Context, params acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	c.proc.TouchActivity()
	req := c.currentReq()
	g := c.currentGuard()
	var (
		extraRoots     []string
		askApproved    bool
	)
	if g != nil {
		extraRoots = g.cfg.ExtraReadRoots
		eval := g.Evaluate(ctx, req, GuardOperation{
			Operation:  "read_file",
			TargetPath: params.Path,
		})
		if eval.Decision != workflow.GuardDecisionAllow {
			c.flushPending()
			c.deniedRequests.Add(1)
			c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied read_text_file %s: %s\n", params.Path, eval.Reason)))
			c.emitEvent(StreamEvent{
				Kind:    StreamPermissionDenied,
				Title:   "权限已拒绝",
				Summary: clipSummary(eval.Reason, 220),
				Status:  "denied",
			})
			return acp.ReadTextFileResponse{}, fmt.Errorf("read denied: %w", eval.Err)
		}
		askApproved = eval.ApprovalRef != ""
	}
	var (
		safePath string
		err      error
	)
	if askApproved {
		safePath, err = checkAskApprovedReadSafety(req.WorkDir, params.Path)
	} else {
		safePath, err = isReadPathAllowed(req.WorkDir, extraRoots, params.Path)
	}
	if err != nil {
		c.flushPending()
		c.deniedRequests.Add(1)
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied read_text_file %s: %v\n", params.Path, err)))
		return acp.ReadTextFileResponse{}, fmt.Errorf("read denied: %w", err)
	}
	data, err := os.ReadFile(safePath)
	if err != nil {
		return acp.ReadTextFileResponse{}, err
	}
	content := string(data)
	if params.Line != nil || params.Limit != nil {
		lines := strings.Split(content, "\n")
		start := 0
		if params.Line != nil && *params.Line > 1 {
			start = int(*params.Line - 1)
		}
		if start >= len(lines) {
			return acp.ReadTextFileResponse{Content: ""}, nil
		}
		end := len(lines)
		if params.Limit != nil && *params.Limit >= 0 && start+int(*params.Limit) < end {
			end = start + int(*params.Limit)
		}
		content = strings.Join(lines[start:end], "\n")
	}
	return acp.ReadTextFileResponse{Content: content}, nil
}

func (c *acpClient) WriteTextFile(ctx context.Context, params acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	c.proc.TouchActivity()
	req := c.currentReq()
	g := c.currentGuard()
	if req.DenyWrites {
		reason := "compaction turn forbids write_file"
		c.flushPending()
		c.deniedRequests.Add(1)
		if g != nil {
			g.RecordExternalDeny(GuardOperation{
				Operation:  "write_file",
				TargetPath: params.Path,
				Write:      true,
			}, reason)
		}
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied write_text_file %s: %s\n", params.Path, reason)))
		c.emitEvent(StreamEvent{
			Kind:    StreamPermissionDenied,
			Title:   "压缩轮已拒绝写入",
			Summary: clipSummary(reason, 220),
			Status:  "denied",
		})
		return acp.WriteTextFileResponse{}, fmt.Errorf("write denied: %w: %s", ErrPermissionDenied, reason)
	}
	askApproved := false
	if g != nil {
		eval := g.Evaluate(ctx, req, GuardOperation{
			Operation:  "write_file",
			TargetPath: params.Path,
			Write:      true,
		})
		if eval.Decision != workflow.GuardDecisionAllow {
			c.flushPending()
			c.deniedRequests.Add(1)
			c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied write_text_file %s: %s\n", params.Path, eval.Reason)))
			c.emitEvent(StreamEvent{
				Kind:    StreamPermissionDenied,
				Title:   "权限已拒绝",
				Summary: clipSummary(eval.Reason, 220),
				Status:  "denied",
			})
			return acp.WriteTextFileResponse{}, fmt.Errorf("write denied: %w", eval.Err)
		}
		askApproved = eval.ApprovalRef != ""
	} else if perm := req.effectivePermission(); perm != PermWorktreeWrite && perm != PermNativeShell {
		c.flushPending()
		c.deniedRequests.Add(1)
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied write_text_file in %s mode: %s\n", perm, params.Path)))
		return acp.WriteTextFileResponse{}, errors.New("write denied: read-only role")
	}
	// 仅在人工 Ask 显式放行例外路径时跳过 AllowedScope 纵深校验；常规路径与所有情况均校验 worktree 逃逸、.git 与 symlink。
	scope := req.AllowedScope
	if askApproved {
		scope = nil
	}
	safePath, err := isPathAllowed(req.WorkDir, scope, params.Path, true)
	if err != nil {
		c.flushPending()
		c.deniedRequests.Add(1)
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied write_text_file %s: %v\n", params.Path, err)))
		return acp.WriteTextFileResponse{}, fmt.Errorf("write denied: %w", err)
	}
	if info, lerr := os.Lstat(safePath); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		c.deniedRequests.Add(1)
		return acp.WriteTextFileResponse{}, fmt.Errorf("write denied: symlink target refused: %s", params.Path)
	}
	if err := os.MkdirAll(filepath.Dir(safePath), 0o700); err != nil {
		return acp.WriteTextFileResponse{}, err
	}
	if err := os.WriteFile(safePath, []byte(params.Content), 0o600); err != nil {
		return acp.WriteTextFileResponse{}, err
	}
	return acp.WriteTextFileResponse{}, nil
}

func (c *acpClient) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return nil
}

func (c *acpClient) CreateElicitation(ctx context.Context, _ acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	c.deniedRequests.Add(1)
	if g := c.currentGuard(); g != nil {
		_ = g.Evaluate(ctx, c.currentReq(), GuardOperation{Operation: "create_elicitation"})
	}
	return acp.CreateElicitationResponse{}, errors.New("elicitation capability disabled by dfs-flow")
}

func (c *acpClient) CreateTerminal(ctx context.Context, _ acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	c.deniedRequests.Add(1)
	if g := c.currentGuard(); g != nil {
		_ = g.Evaluate(ctx, c.currentReq(), GuardOperation{Operation: "create_terminal"})
	}
	return acp.CreateTerminalResponse{}, errors.New("terminal capability disabled by dfs-flow")
}

func (c *acpClient) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, errors.New("terminal capability disabled by dfs-flow")
}

func (c *acpClient) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, errors.New("terminal capability disabled by dfs-flow")
}

func (c *acpClient) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, errors.New("terminal capability disabled by dfs-flow")
}

func (c *acpClient) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, errors.New("terminal capability disabled by dfs-flow")
}

type diagWriterFunc func([]byte)

func (f diagWriterFunc) Write(p []byte) (int, error) {
	f(p)
	return len(p), nil
}
