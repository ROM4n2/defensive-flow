package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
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
	redactor := resolveRedactor(req)
	stderrTail := newRedactedTailBuffer(acpStderrTailBytes, redactor)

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
				_, _ = stderrTail.Write(buf[:n])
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
		ProtocolVersion:    acp.ProtocolVersionNumber,
		ClientCapabilities: buildACPClientCapabilities(req.Profile, perm),
		ClientInfo: &acp.Implementation{
			Name:    "dfs-flow",
			Version: "0.1.0",
		},
	})
	if err != nil {
		waitRes, waitErr := shutdown(false)
		return client.result(version, string(sessionID)), classifyACPError("acp initialize", err, waitRes, waitErr, stderrTail.String())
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
		return client.result(version, string(sessionID)), classifyACPError("acp new_session", err, waitRes, waitErr, stderrTail.String())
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
		return out, classifyACPError("acp prompt", promptErr, waitRes, waitErr, stderrTail.String())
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
		return out, classifyACPError("acp exit", waitOutcome.err, waitOutcome.res, waitOutcome.err, stderrTail.String())
	}
	if !terminatedByClient && (waitOutcome.res.Fault != proc.FaultNone || waitOutcome.res.ExitCode != 0) {
		if waitOutcome.err == nil {
			waitOutcome.err = fmt.Errorf("exit %d", waitOutcome.res.ExitCode)
		}
		out := client.result(version, string(sessionID))
		out.Compaction = client.finalizeCompaction(false)
		out.StopReason = string(promptResp.StopReason)
		return out, classifyACPError("acp exit", waitOutcome.err, waitOutcome.res, waitOutcome.err, stderrTail.String())
	}
	stopErr := acpPromptStopError(promptResp.StopReason)
	out := client.result(version, string(sessionID))
	out.Compaction = client.finalizeCompaction(promptResp.StopReason == acp.StopReasonCancelled)
	out.StopReason = string(promptResp.StopReason)
	return out, stopErr
}

func classifyACPError(stage string, rpcErr error, waitRes proc.Result, waitErr error, stderrTail string) error {
	var err error
	switch waitRes.Fault {
	case proc.FaultIdleTimeout:
		err = errors.Join(proc.ErrIdle, waitErr, fmt.Errorf("%s: %w", stage, rpcErr))
	case proc.FaultCeilingTimeout:
		err = errors.Join(proc.ErrCeiling, waitErr, fmt.Errorf("%s: %w", stage, rpcErr))
	case proc.FaultCancelled:
		if errors.Is(rpcErr, context.DeadlineExceeded) {
			err = fmt.Errorf("%s timed out: %w", stage, rpcErr)
		} else if waitErr != nil {
			err = fmt.Errorf("%s: %w", stage, waitErr)
		} else {
			err = fmt.Errorf("%s: %w", stage, rpcErr)
		}
	default:
		err = fmt.Errorf("%s: %w", stage, rpcErr)
	}
	return appendStderrTail(err, stderrTail)
}

type diagWriterFunc func([]byte)

func (f diagWriterFunc) Write(p []byte) (int, error) {
	f(p)
	return len(p), nil
}
