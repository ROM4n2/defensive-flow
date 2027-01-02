package executor

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

var (
	// ErrACPListUnsupported 表示目标 ACP Agent 未声明 sessionCapabilities.list 能力。
	ErrACPListUnsupported = errors.New("acp agent does not advertise sessionCapabilities.list")
	// ErrACPForkUnsupported 表示目标 ACP Agent 未声明 sessionCapabilities.fork 能力。
	ErrACPForkUnsupported = errors.New("acp agent does not advertise sessionCapabilities.fork")
	// ErrACPSessionBusy 表示源 ACP 会话正在执行轮次，暂无法直接执行原生分叉。
	ErrACPSessionBusy = errors.New("acp session is busy")
)

const (
	maxACPListPages       = 5
	defaultACPInspectWait = 15 * time.Second
)

// ACPSessionInspector 暴露可选的 ACP 原生会话列表与会话分叉能力（不扩大 SessionRuntime 核心接口）。
type ACPSessionInspector interface {
	ListACPSessions(ctx context.Context, profile AgentProfile, workDir string) ([]workflow.RemoteACPSession, error)
	ForkACPSession(ctx context.Context, sessionKey string, req SessionTurnRequest) (string, error)
}

var _ ACPSessionInspector = (*SessionPool)(nil)

// ListACPSessions 使用短连接探测并调用目标 ACP Agent 的 session/list。
func (p *SessionPool) ListACPSessions(ctx context.Context, profile AgentProfile, workDir string) ([]workflow.RemoteACPSession, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultACPInspectWait)
		defer cancel()
	}
	absWork, err := filepath.Abs(workDir)
	if err != nil {
		return nil, fmt.Errorf("acp resolve workdir: %w", err)
	}
	var out []workflow.RemoteACPSession
	err = p.withTempACPConn(ctx, profile, absWork, func(callCtx context.Context, conn *acp.ClientSideConnection, caps acp.AgentCapabilities) error {
		if caps.SessionCapabilities.List == nil {
			return ErrACPListUnsupported
		}
		var cursor *string
		for page := 0; page < maxACPListPages; page++ {
			resp, lerr := conn.ListSessions(callCtx, acp.ListSessionsRequest{
				Cwd:    &absWork,
				Cursor: cursor,
			})
			if lerr != nil {
				return fmt.Errorf("acp list_sessions: %w", lerr)
			}
			for _, item := range resp.Sessions {
				title := ""
				if item.Title != nil {
					title = strings.TrimSpace(*item.Title)
				}
				updatedAt := ""
				if item.UpdatedAt != nil {
					updatedAt = strings.TrimSpace(*item.UpdatedAt)
				}
				out = append(out, workflow.RemoteACPSession{
					SessionID: string(item.SessionId),
					Cwd:       item.Cwd,
					Title:     title,
					UpdatedAt: updatedAt,
				})
			}
			if resp.NextCursor == nil || strings.TrimSpace(*resp.NextCursor) == "" {
				break
			}
			next := *resp.NextCursor
			cursor = &next
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []workflow.RemoteACPSession{}
	}
	return out, nil
}

// ForkACPSession 尝试通过 ACP session/fork 原生分叉已有会话；优先复用存活长连接，否则按 ResumeID 短连接分叉。
func (p *SessionPool) ForkACPSession(ctx context.Context, sessionKey string, req SessionTurnRequest) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultACPInspectWait)
		defer cancel()
	}
	absWork, err := filepath.Abs(req.WorkDir)
	if err != nil {
		return "", fmt.Errorf("acp resolve workdir: %w", err)
	}
	key := strings.TrimSpace(sessionKey)
	p.mu.Lock()
	sess := p.acp[key]
	p.mu.Unlock()

	if sess != nil && !sess.isDead() && sess.profileID == req.Profile.ID && sess.workDir == absWork {
		if !sess.forkSupported {
			return "", ErrACPForkUnsupported
		}
		sess.stateMu.Lock()
		busy := sess.busy
		sess.stateMu.Unlock()
		if busy {
			return "", ErrACPSessionBusy
		}
		if !sess.turnMu.TryLock() {
			return "", ErrACPSessionBusy
		}
		defer sess.turnMu.Unlock()

		mcpServers, mcpWarnings := buildACPMCPServers(acp.AgentCapabilities{McpCapabilities: sess.mcpCaps}, req.MCPServers)
		for _, w := range mcpWarnings {
			sess.writeDiag([]byte("[acp-mcp-warning] " + w + "\n"))
		}
		resp, ferr := sess.conn.UnstableForkSession(ctx, acp.UnstableForkSessionRequest{
			SessionId:  sess.sessionID,
			Cwd:        absWork,
			McpServers: mcpServers,
		})
		if ferr != nil {
			return "", fmt.Errorf("acp fork_session: %w", ferr)
		}
		if strings.TrimSpace(string(resp.SessionId)) == "" {
			return "", errors.New("acp fork_session returned empty session id")
		}
		return string(resp.SessionId), nil
	}

	resumeID := strings.TrimSpace(req.ResumeID)
	if resumeID == "" {
		return "", ErrACPForkUnsupported
	}
	var forkedID string
	err = p.withTempACPConn(ctx, req.Profile, absWork, func(callCtx context.Context, conn *acp.ClientSideConnection, caps acp.AgentCapabilities) error {
		if caps.SessionCapabilities.Fork == nil {
			return ErrACPForkUnsupported
		}
		mcpServers, mcpWarnings := buildACPMCPServers(caps, req.MCPServers)
		if req.DiagnosticLog != nil && len(mcpWarnings) > 0 {
			redactor := proc.DefaultEnvRedactor()
			for _, w := range mcpWarnings {
				_, _ = req.DiagnosticLog.Write(redactor.RedactBytes([]byte("[acp-mcp-warning] " + w + "\n")))
			}
		}
		resp, ferr := conn.UnstableForkSession(callCtx, acp.UnstableForkSessionRequest{
			SessionId:  acp.SessionId(resumeID),
			Cwd:        absWork,
			McpServers: mcpServers,
		})
		if ferr != nil {
			return fmt.Errorf("acp fork_session: %w", ferr)
		}
		forkedID = strings.TrimSpace(string(resp.SessionId))
		if forkedID == "" {
			return errors.New("acp fork_session returned empty session id")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return forkedID, nil
}

func (p *SessionPool) withTempACPConn(
	ctx context.Context,
	profile AgentProfile,
	absWork string,
	fn func(ctx context.Context, conn *acp.ClientSideConnection, caps acp.AgentCapabilities) error,
) error {
	bin, fullArgs, err := resolveACPInvocation(profile)
	if err != nil {
		return fmt.Errorf("acp resolve %s: %w", profile.Command, err)
	}
	env, _ := buildACPSessionEnvForMode(profile, PermReadOnly, false)
	pr, err := p.starter.Start(ctx, proc.Spec{
		Path:           bin,
		Args:           fullArgs,
		Dir:            absWork,
		Env:            env,
		IdleTimeout:    defaultACPInspectWait,
		CeilingTimeout: defaultACPInspectWait,
		GracePeriod:    1 * time.Second,
	})
	if err != nil {
		return fmt.Errorf("acp start %s: %w", profile.ID, err)
	}
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		buf := make([]byte, 4096)
		for {
			if _, rerr := pr.Stderr().Read(buf); rerr != nil {
				return
			}
		}
	}()
	cleanup := func() {
		_ = pr.Stdin().Close()
		_ = pr.Terminate(1 * time.Second)
		_, _ = pr.Wait()
		_ = pr.Stdout().Close()
		_ = pr.Stderr().Close()
		select {
		case <-stderrDone:
		case <-time.After(1 * time.Second):
		}
	}
	defer cleanup()

	inv := InvokeRequest{
		Role:       workflow.RolePlanner,
		Profile:    profile,
		WorkDir:    absWork,
		Permission: PermReadOnly,
	}
	client := &acpClient{
		req:      inv,
		proc:     pr,
		emitter:  newEventEmitter(inv),
		redactor: proc.DefaultEnvRedactor(),
	}
	conn := acp.NewClientSideConnection(client, pr.Stdin(), pr.Stdout())
	initResp, err := conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientCapabilities: acp.ClientCapabilities{
			Fs:       acp.FileSystemCapabilities{ReadTextFile: false, WriteTextFile: false},
			Terminal: false,
		},
		ClientInfo: &acp.Implementation{
			Name:    "dfs-flow",
			Version: "0.1.0",
		},
	})
	if err != nil {
		return fmt.Errorf("acp initialize: %w", err)
	}
	return fn(ctx, conn, initResp.AgentCapabilities)
}
