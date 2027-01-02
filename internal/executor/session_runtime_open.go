package executor

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

func (p *SessionPool) openACPSession(
	ctx context.Context,
	key, absWork string,
	perm PermissionMode,
	req SessionTurnRequest,
) (*liveACPSession, error) {
	bin, fullArgs, err := resolveACPInvocation(req.Profile)
	if err != nil {
		return nil, fmt.Errorf("acp resolve %s: %w", req.Profile.Command, err)
	}
	ceiling := req.CeilingTimeout
	if ceiling <= 0 {
		ceiling = defaultExecutorCeiling
	}
	strict := req.Guard.isStrict()
	env, envSandbox := buildACPSessionEnvForMode(req.Profile, perm, strict)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 长驻 ACP 进程生命周期归 SessionPool 所有（仅由 Close/CloseAll/evictACP 回收），
	// 不得绑定单轮 caller ctx，避免 Turn 1 结束后 cancel() 误杀后续轮次的子进程。
	pr, err := p.starter.Start(context.WithoutCancel(ctx), proc.Spec{
		Path:           bin,
		Args:           fullArgs,
		Dir:            absWork,
		Env:            env,
		IdleTimeout:    req.IdleTimeout,
		CeilingTimeout: ceiling,
		GracePeriod:    2 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("acp start %s: %w", req.Profile.ID, err)
	}

	initInv := InvokeRequest{
		Role:           req.Role,
		Profile:        req.Profile,
		WorkDir:        absWork,
		Permission:     perm,
		AllowedScope:   req.AllowedScope,
		DiagnosticLog:  req.DiagnosticLog,
		OnEvent:        req.OnEvent,
		PersistSession: true,
		Guard:          req.Guard,
	}
	redactor := resolveRedactor(initInv)
	sess := &liveACPSession{
		key:        key,
		profileID:  req.Profile.ID,
		workDir:    absWork,
		role:       req.Role,
		guardMode:  req.effectiveGuardMode(),
		permission: perm,
		mcpSig:     mcpServersSignature(req.MCPServers),
		proc:       pr,
		stderrDone: make(chan struct{}),
		stderrTail: newRedactedTailBuffer(acpStderrTailBytes, redactor),
		diagWriter: req.DiagnosticLog,
	}
	client := &acpClient{
		req:       initInv,
		proc:      pr,
		writeDiag: sess.writeDiag,
		emitter:   newEventEmitter(initInv),
		guard:     NewStrictGuard(req.Guard),
		redactor:  redactor,
	}
	client.initControls(key, req.Profile.ID, req.OnControls)
	conn := acp.NewClientSideConnection(client, pr.Stdin(), pr.Stdout())
	conn.SetLogger(slog.New(slog.NewTextHandler(diagWriterFunc(sess.writeDiag), &slog.HandlerOptions{Level: slog.LevelInfo})))
	sess.client = client
	sess.conn = conn
	// 须在 sess.client 与 sess.conn 赋值后再启动 stderr 协程，避免 writeDiag 竞态读取未初始化字段。
	go func() {
		defer close(sess.stderrDone)
		buf := make([]byte, 4096)
		for {
			n, rerr := pr.Stderr().Read(buf)
			if n > 0 {
				pr.TouchActivity()
				_, _ = sess.stderrTail.Write(buf[:n])
				sess.writeDiag(buf[:n])
			}
			if rerr != nil {
				return
			}
		}
	}()

	initResp, err := conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion:    acp.ProtocolVersionNumber,
		ClientCapabilities: buildACPClientCapabilities(req.Profile, perm),
		ClientInfo: &acp.Implementation{
			Name:    "dfs-flow",
			Version: "0.1.0",
		},
	})
	if err != nil {
		sess.close(context.WithoutCancel(ctx))
		return nil, appendStderrTail(fmt.Errorf("acp initialize: %w", err), sess.stderrTailString())
	}
	if initResp.AgentInfo != nil {
		sess.version = strings.TrimSpace(initResp.AgentInfo.Name + " " + initResp.AgentInfo.Version)
	}
	pr.TouchActivity()

	acpMCPServers, mcpWarnings := buildACPMCPServers(initResp.AgentCapabilities, req.MCPServers)
	setup, err := openOrResumeACPSession(ctx, conn, initResp.AgentCapabilities, absWork, req.ResumeID, acpMCPServers)
	if err != nil {
		sess.close(context.WithoutCancel(ctx))
		return nil, appendStderrTail(fmt.Errorf("acp new_session: %w", err), sess.stderrTailString())
	}
	if setup.resumeWarning != "" {
		sess.writeDiag([]byte("[acp-resume-warning] " + setup.resumeWarning + "\n"))
		client.emitter.emit(StreamEvent{
			Kind:    StreamLifecycle,
			Title:   "外部会话恢复回退",
			Summary: setup.resumeWarning,
			Status:  "warning",
		})
	}
	for _, w := range mcpWarnings {
		sess.writeDiag([]byte("[acp-mcp-warning] " + w + "\n"))
		client.emitter.emit(StreamEvent{
			Kind:    StreamLifecycle,
			Title:   "MCP 挂载跳过",
			Summary: w,
			Status:  "warning",
		})
	}
	sess.sessionID = setup.sessionID
	containmentMode := ""
	if perm == PermReadOnly {
		sess.containment = applyACPReadOnlyMode(ctx, conn, setup, initResp.AgentCapabilities, envSandbox, len(acpMCPServers) > 0)
		if sess.containment != nil {
			containmentMode = sess.containment.Mode
		}
	} else if perm == PermNativeShell {
		sess.containment = &RuntimeContainmentInfo{
			Mode:            "native-shell",
			Sandbox:         "interactive-permission",
			ResumeSupported: initResp.AgentCapabilities.SessionCapabilities.Resume != nil || initResp.AgentCapabilities.LoadSession,
			MCPAttached:     len(acpMCPServers) > 0,
		}
	} else {
		sess.containment = &RuntimeContainmentInfo{
			Mode:            "worktree-write",
			Sandbox:         "isolated-worktree",
			ResumeSupported: initResp.AgentCapabilities.SessionCapabilities.Resume != nil || initResp.AgentCapabilities.LoadSession,
			MCPAttached:     len(acpMCPServers) > 0,
		}
	}
	if sess.containment != nil && len(mcpWarnings) > 0 {
		sess.containment.Warnings = append(sess.containment.Warnings, mcpWarnings...)
	}
	sess.imageSupported = initResp.AgentCapabilities.PromptCapabilities.Image
	sess.forkSupported = initResp.AgentCapabilities.SessionCapabilities.Fork != nil
	sess.mcpCaps = initResp.AgentCapabilities.McpCapabilities
	client.seedControlsFromSetup(setup, containmentMode, initResp.AgentCapabilities.PromptCapabilities.Audio, sess.imageSupported)
	pr.TouchActivity()
	return sess, nil
}
