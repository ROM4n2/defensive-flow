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

type diagWriterFunc func([]byte)

func (f diagWriterFunc) Write(p []byte) (int, error) {
	f(p)
	return len(p), nil
}
