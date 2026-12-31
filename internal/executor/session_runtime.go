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
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// SessionState 描述单个有状态会话的当前生命周期状态。
type SessionState string

const (
	SessionIdle   SessionState = "idle"
	SessionBusy   SessionState = "busy"
	SessionClosed SessionState = "closed"
)

// SessionTurnRequest 描述向有状态会话发起的一次连续对话轮次。
type SessionTurnRequest struct {
	SessionKey     string
	TributaryID    string
	AttemptID      string
	Role           workflow.Role
	Profile        AgentProfile
	WorkDir        string
	Permission     PermissionMode
	Prompt             string
	Attachments        []workflow.PromptAttachment
	AllowedScope       []string
	DiagnosticLog  io.Writer
	OnEvent            StreamHandler
	OnLifecycle        func(workflow.LifecycleEvent)
	OnControls         func(workflow.SessionControlsSnapshot)
	PermissionPrompter PermissionPrompter
	IdleTimeout        time.Duration
	CeilingTimeout time.Duration
	ResumeID           string
	MCPServers         []MCPServerEndpoint
	DenyWrites         bool
	Guard              *StrictGuardConfig
}

func (r SessionTurnRequest) effectiveGuardMode() workflow.GuardMode {
	if r.Guard != nil && r.Guard.Mode == workflow.GuardModeStrict {
		return workflow.GuardModeStrict
	}
	return workflow.GuardModeStandard
}

func (r SessionTurnRequest) effectivePermission() PermissionMode {
	if r.Permission != "" {
		return r.Permission
	}
	if r.Role == workflow.RoleBuilder {
		return PermWorktreeWrite
	}
	return PermReadOnly
}

// SessionStatus 返回会话运行时的当前状态快照。
type SessionStatus struct {
	SessionKey string       `json:"session_key"`
	State      SessionState `json:"state"`
	ProfileID  string       `json:"profile_id,omitempty"`
	SessionID  string       `json:"session_id,omitempty"`
	Turns       int                     `json:"turns"`
	Version     string                  `json:"version,omitempty"`
	Containment *RuntimeContainmentInfo `json:"containment,omitempty"`
}

// SessionRuntime 抽象有状态 Agent 会话运行时（借鉴 gastownhall/gascity runtime.Provider 分层）。
type SessionRuntime interface {
	Prompt(ctx context.Context, req SessionTurnRequest) (InvokeResult, error)
	Cancel(sessionKey string) bool
	Close(ctx context.Context, sessionKey string) error
	CloseAll(ctx context.Context)
	Status(sessionKey string) SessionStatus
}

// SessionPool 管理长驻 ACP 会话连接池与 CLI 会话 resume 映射。
type SessionPool struct {
	starter proc.Starter
	router  *RoleRouter

	mu      sync.Mutex
	acp     map[string]*liveACPSession
	opening map[string]*acpOpenFlight
	cli     map[string]*cliSessionRecord
	busy    map[string]context.CancelFunc
}

type liveACPSession struct {
	turnMu sync.Mutex

	key         string
	profileID   string
	workDir     string
	role        workflow.Role
	guardMode   workflow.GuardMode
	permission  PermissionMode
	mcpSig         string
	version        string
	imageSupported bool
	sessionID      acp.SessionId
	containment *RuntimeContainmentInfo

	proc       proc.Process
	conn       *acp.ClientSideConnection
	client     *acpClient
	stderrDone chan struct{}

	stateMu      sync.Mutex
	busy         bool
	turns        int
	activeCancel context.CancelFunc
	diagMu       sync.Mutex
	diagWriter   io.Writer
}

type cliSessionRecord struct {
	profileID string
	workDir   string
	sessionID string
	version   string
	turns     int
}

// NewSessionPool 创建一个可复用的有状态会话运行时池。
func NewSessionPool(runner proc.Runner, starter proc.Starter) *SessionPool {
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	if starter == nil {
		starter = proc.NewOSStarter()
	}
	return &SessionPool{
		starter: starter,
		router:  NewRoleRouter(runner, starter),
		acp:     make(map[string]*liveACPSession),
		opening: make(map[string]*acpOpenFlight),
		cli:     make(map[string]*cliSessionRecord),
		busy:    make(map[string]context.CancelFunc),
	}
}

func (p *SessionPool) Prompt(ctx context.Context, req SessionTurnRequest) (InvokeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key := strings.TrimSpace(req.SessionKey)
	if key == "" {
		return InvokeResult{}, fmt.Errorf("executor: empty session key")
	}
	var norm *LifecycleNormalizer
	if req.OnLifecycle != nil {
		norm = NormalizeStreamLifecycle(key, req.TributaryID, req.AttemptID, req.Profile.ID, req.OnLifecycle)
		norm.EmitStarted()
		origOnEvent := req.OnEvent
		req.OnEvent = func(ev StreamEvent) {
			if origOnEvent != nil {
				origOnEvent(ev)
			}
			norm.HandleStreamEvent(ev)
		}
	}
	var (
		res InvokeResult
		err error
	)
	if req.Profile.Protocol == ProtocolACP || req.Profile.Driver == "acp" {
		res, err = p.promptACP(ctx, key, req)
	} else {
		if preErr := PreflightStrictGuard(InvokeRequest{
			Role:         req.Role,
			Profile:      req.Profile,
			WorkDir:      req.WorkDir,
			Permission:   req.effectivePermission(),
			AllowedScope: req.AllowedScope,
			Guard:        req.Guard,
		}); preErr != nil {
			err = preErr
		} else {
			res, err = p.promptCLI(ctx, key, req)
		}
	}
	if norm != nil {
		norm.EmitTerminal(ctx, err)
	}
	return res, err
}

func (p *SessionPool) promptACP(ctx context.Context, key string, req SessionTurnRequest) (InvokeResult, error) {
	absWork, err := filepath.Abs(req.WorkDir)
	if err != nil {
		return InvokeResult{}, fmt.Errorf("acp resolve workdir: %w", err)
	}
	perm := req.effectivePermission()
	if err := PreflightStrictGuard(InvokeRequest{
		Role:         req.Role,
		Profile:      req.Profile,
		WorkDir:      absWork,
		Permission:   perm,
		AllowedScope: req.AllowedScope,
		Guard:        req.Guard,
	}); err != nil {
		return InvokeResult{}, err
	}

	sess, err := p.acquireACPSession(ctx, key, absWork, perm, req)
	if err != nil {
		return InvokeResult{}, err
	}

	sess.turnMu.Lock()
	defer sess.turnMu.Unlock()

	turnCtx, turnCancel := context.WithCancel(ctx)
	defer turnCancel()

	sess.setDiagWriter(req.DiagnosticLog)
	invReq := InvokeRequest{
		Role:           req.Role,
		Profile:        req.Profile,
		WorkDir:        absWork,
		Permission:     perm,
		Prompt:         req.Prompt,
		AllowedScope:   req.AllowedScope,
		DiagnosticLog:  req.DiagnosticLog,
		OnEvent:        req.OnEvent,
		IdleTimeout:    req.IdleTimeout,
		CeilingTimeout: req.CeilingTimeout,
		SessionID:          string(sess.sessionID),
		PersistSession:     true,
		DenyWrites:         req.DenyWrites,
		Guard:              req.Guard,
		PermissionPrompter: req.PermissionPrompter,
	}
	sess.client.beginTurn(invReq, sess.writeDiag)

	sess.stateMu.Lock()
	sess.busy = true
	sess.activeCancel = turnCancel
	sess.stateMu.Unlock()
	defer func() {
		sess.stateMu.Lock()
		sess.busy = false
		sess.activeCancel = nil
		sess.stateMu.Unlock()
		sess.setDiagWriter(nil)
	}()

	sess.proc.TouchActivity()
	turnStart := time.Now()
	promptResp, promptErr := sess.conn.Prompt(turnCtx, acp.PromptRequest{
		SessionId: sess.sessionID,
		Prompt:    buildACPPromptBlocks(req.Prompt, req.Attachments, sess.imageSupported),
	})
	turnElapsedMs := time.Since(turnStart).Milliseconds()
	sess.client.flushPending()

	if promptErr != nil {
		// 若是用户主动取消本轮，优先发送 ACP Cancel 通知并保留健康长连接。
		if turnCtx.Err() != nil && !sess.isDead() {
			cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
			cErr := sess.conn.Cancel(cancelCtx, acp.CancelNotification{SessionId: sess.sessionID})
			cancel()
			sess.client.flushPending()
			res := sess.client.result(sess.version, string(sess.sessionID))
			res.Compaction = sess.client.finalizeCompaction(true)
			if cErr != nil || sess.isDead() {
				p.evictACP(key, sess)
			}
			return res, fmt.Errorf("acp prompt cancelled: %w", turnCtx.Err())
		}
		res := sess.client.result(sess.version, string(sess.sessionID))
		res.Compaction = sess.client.finalizeCompaction(false)
		p.evictACP(key, sess)
		return res, fmt.Errorf("acp prompt: %w", promptErr)
	}

	stopErr := acpPromptStopError(promptResp.StopReason)
	if errors.Is(stopErr, errACPInvalidStopReason) {
		// 协议终态无效，不能将未知的回合边界复用于下一轮。
		res := sess.client.result(sess.version, string(sess.sessionID))
		res.Compaction = sess.client.finalizeCompaction(false)
		res.StopReason = string(promptResp.StopReason)
		p.evictACP(key, sess)
		return res, stopErr
	}
	sess.stateMu.Lock()
	if stopErr == nil {
		sess.turns++
	}
	turns := sess.turns
	containment := cloneContainmentInfo(sess.containment)
	sess.stateMu.Unlock()
	if stopErr == nil {
		sess.client.recordTurnTelemetry(turnElapsedMs, turns, promptResp.Usage)
	}
	res := sess.client.result(sess.version, string(sess.sessionID))
	res.Compaction = sess.client.finalizeCompaction(promptResp.StopReason == acp.StopReasonCancelled)
	res.StopReason = string(promptResp.StopReason)
	res.Containment = containment
	return res, stopErr
}

func (p *SessionPool) acquireACPSession(
	ctx context.Context,
	key, absWork string,
	perm PermissionMode,
	req SessionTurnRequest,
) (*liveACPSession, error) {
	reqMCP := mcpServersSignature(req.MCPServers)
	reqGuardMode := req.effectiveGuardMode()
	p.mu.Lock()
	existing := p.acp[key]
	if existing != nil {
		same := existing.profileID == req.Profile.ID &&
			existing.workDir == absWork &&
			existing.role == req.Role &&
			existing.guardMode == reqGuardMode &&
			existing.permission == perm &&
			existing.mcpSig == reqMCP &&
			!existing.isDead()
		if same {
			if req.OnControls != nil {
				existing.client.setControlsHandler(req.OnControls)
			}
			p.mu.Unlock()
			return existing, nil
		}
		delete(p.acp, key)
	}
	if fl := p.opening[key]; fl != nil {
		sameFlight := fl.profileID == req.Profile.ID &&
			fl.workDir == absWork &&
			fl.role == req.Role &&
			fl.guardMode == reqGuardMode &&
			fl.permission == perm &&
			fl.mcpSig == reqMCP
		p.mu.Unlock()
		if existing != nil {
			existing.close(context.WithoutCancel(ctx))
		}
		select {
		case <-fl.done:
			if fl.err == nil && fl.sess != nil && !fl.sess.isDead() && sameFlight {
				s := fl.sess
				if req.OnControls != nil {
					s.client.setControlsHandler(req.OnControls)
				}
				return s, nil
			}
			// 仅当等待方参数与 flight 完全匹配、且非“仅发起方 ctx 取消而等待方仍存活”时复用错误。
			if fl.err != nil && sameFlight && (!fl.ownerCanceled || ctx.Err() != nil) {
				return nil, fl.err
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return p.acquireACPSession(ctx, key, absWork, perm, req)
	}
	fl := &acpOpenFlight{
		done:       make(chan struct{}),
		profileID:  req.Profile.ID,
		workDir:    absWork,
		role:       req.Role,
		guardMode:  reqGuardMode,
		permission: perm,
		mcpSig:     reqMCP,
	}
	p.opening[key] = fl
	p.mu.Unlock()

	if existing != nil {
		existing.close(context.WithoutCancel(ctx))
	}

	var (
		created *liveACPSession
		err     error
		closed  bool
	)
	// 用 defer 兜底清理 opening 与关闭 done，防止 openACPSession panic 造成同 key 永久死锁。
	defer func() {
		if closed {
			return
		}
		p.mu.Lock()
		delete(p.opening, key)
		fl.ownerCanceled = ctx.Err() != nil
		close(fl.done)
		p.mu.Unlock()
	}()

	created, err = p.openACPSession(ctx, key, absWork, perm, req)
	p.mu.Lock()
	delete(p.opening, key)
	fl.ownerCanceled = ctx.Err() != nil
	if err != nil {
		fl.err = err
		close(fl.done)
		closed = true
		p.mu.Unlock()
		return nil, err
	}
	if other := p.acp[key]; other != nil && other != created {
		// 极端并发下保留后建立的，先回收旧的。
		delete(p.acp, key)
		p.acp[key] = created
		fl.sess = created
		close(fl.done)
		closed = true
		p.mu.Unlock()
		other.close(context.WithoutCancel(ctx))
		return created, nil
	}
	p.acp[key] = created
	fl.sess = created
	close(fl.done)
	closed = true
	p.mu.Unlock()
	return created, nil
}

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
		diagWriter: req.DiagnosticLog,
	}
	go func() {
		defer close(sess.stderrDone)
		buf := make([]byte, 4096)
		for {
			n, rerr := pr.Stderr().Read(buf)
			if n > 0 {
				pr.TouchActivity()
				sess.writeDiag(buf[:n])
			}
			if rerr != nil {
				return
			}
		}
	}()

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
	redactor := proc.DefaultEnvRedactor()
	if req.Guard != nil && req.Guard.Redactor != nil {
		redactor = req.Guard.Redactor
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
		sess.close(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("acp initialize: %w", err)
	}
	if initResp.AgentInfo != nil {
		sess.version = strings.TrimSpace(initResp.AgentInfo.Name + " " + initResp.AgentInfo.Version)
	}
	pr.TouchActivity()

	acpMCPServers := buildACPMCPServers(initResp.AgentCapabilities, req.MCPServers)
	setup, err := openOrResumeACPSession(ctx, conn, initResp.AgentCapabilities, absWork, req.ResumeID, acpMCPServers)
	if err != nil {
		sess.close(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("acp new_session: %w", err)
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
	sess.imageSupported = initResp.AgentCapabilities.PromptCapabilities.Image
	client.seedControlsFromSetup(setup, containmentMode, initResp.AgentCapabilities.PromptCapabilities.Audio, sess.imageSupported)
	pr.TouchActivity()
	return sess, nil
}

func (s *liveACPSession) isDead() bool {
	select {
	case <-s.conn.Done():
		return true
	default:
		return false
	}
}

func (s *liveACPSession) setDiagWriter(w io.Writer) {
	s.diagMu.Lock()
	s.diagWriter = w
	s.diagMu.Unlock()
}

func (s *liveACPSession) writeDiag(b []byte) {
	if len(b) == 0 {
		return
	}
	if s.client != nil {
		if red := s.client.currentRedactor(); red != nil {
			b = red.RedactBytes(b)
		}
	}
	s.diagMu.Lock()
	w := s.diagWriter
	s.diagMu.Unlock()
	if w != nil {
		_, _ = w.Write(b)
	}
}

func (s *liveACPSession) close(ctx context.Context) {
	if s.sessionID != "" && s.conn != nil && !s.isDead() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
		_, _ = s.conn.CloseSession(closeCtx, acp.CloseSessionRequest{SessionId: s.sessionID})
		cancel()
	}
	if s.proc != nil {
		_ = s.proc.Stdin().Close()
		_ = s.proc.Terminate(1 * time.Second)
		_, _ = s.proc.Wait()
		_ = s.proc.Stdout().Close()
		_ = s.proc.Stderr().Close()
	}
	if s.stderrDone != nil {
		select {
		case <-s.stderrDone:
		case <-time.After(1 * time.Second):
		}
	}
	if s.conn != nil {
		select {
		case <-s.conn.Done():
		case <-time.After(1 * time.Second):
		}
	}
}

func (p *SessionPool) evictACP(key string, target *liveACPSession) {
	p.mu.Lock()
	if p.acp[key] == target {
		delete(p.acp, key)
	}
	p.mu.Unlock()
	target.close(context.Background())
}

func (p *SessionPool) promptCLI(ctx context.Context, key string, req SessionTurnRequest) (InvokeResult, error) {
	absWork, err := filepath.Abs(req.WorkDir)
	if err != nil {
		return InvokeResult{}, fmt.Errorf("cli resolve workdir: %w", err)
	}

	turnCtx, turnCancel := context.WithCancel(ctx)
	defer turnCancel()

	p.mu.Lock()
	rec := p.cli[key]
	if rec == nil || rec.profileID != req.Profile.ID || rec.workDir != absWork {
		rec = &cliSessionRecord{
			profileID: req.Profile.ID,
			workDir:   absWork,
			sessionID: strings.TrimSpace(req.ResumeID),
		}
		p.cli[key] = rec
	} else if rec.sessionID == "" && strings.TrimSpace(req.ResumeID) != "" {
		rec.sessionID = strings.TrimSpace(req.ResumeID)
	}
	resumeID := rec.sessionID
	p.busy[key] = turnCancel
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		delete(p.busy, key)
		p.mu.Unlock()
	}()

	cliPrompt := req.Prompt
	if note := buildCLIAttachmentNote(req.Attachments); note != "" {
		if strings.TrimSpace(cliPrompt) != "" {
			cliPrompt += "\n\n" + note
		} else {
			cliPrompt = note
		}
	}
	res, invErr := p.router.Invoke(turnCtx, InvokeRequest{
		Role:           req.Role,
		Profile:        req.Profile,
		WorkDir:        absWork,
		Permission:     req.effectivePermission(),
		Prompt:         cliPrompt,
		Attachments:    req.Attachments,
		AllowedScope:   req.AllowedScope,
		DiagnosticLog:  req.DiagnosticLog,
		OnEvent:        req.OnEvent,
		IdleTimeout:    req.IdleTimeout,
		CeilingTimeout: req.CeilingTimeout,
		SessionID:      resumeID,
		PersistSession: true,
	})

	p.mu.Lock()
	if cur := p.cli[key]; cur == rec {
		if res.SessionID != "" {
			cur.sessionID = res.SessionID
		}
		if res.Version != "" {
			cur.version = res.Version
		}
		if invErr == nil {
			cur.turns++
		} else if turnCtx.Err() == nil && resumeID != "" {
			// resume 失败（非主动取消）时清空失效的 sessionID，避免后续轮次反复失败。
			cur.sessionID = ""
		}
	}
	p.mu.Unlock()

	return res, invErr
}

func (p *SessionPool) Cancel(sessionKey string) bool {
	key := strings.TrimSpace(sessionKey)
	p.mu.Lock()
	sess := p.acp[key]
	cliCancel := p.busy[key]
	p.mu.Unlock()

	if sess != nil {
		sess.stateMu.Lock()
		cancel := sess.activeCancel
		sess.stateMu.Unlock()
		if cancel != nil {
			cancel()
			return true
		}
	}
	if cliCancel != nil {
		cliCancel()
		return true
	}
	return false
}

func (p *SessionPool) Close(ctx context.Context, sessionKey string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	key := strings.TrimSpace(sessionKey)
	p.mu.Lock()
	sess := p.acp[key]
	delete(p.acp, key)
	delete(p.cli, key)
	cliCancel := p.busy[key]
	delete(p.busy, key)
	p.mu.Unlock()

	if cliCancel != nil {
		cliCancel()
	}
	if sess != nil {
		sess.stateMu.Lock()
		cancel := sess.activeCancel
		sess.stateMu.Unlock()
		if cancel != nil {
			cancel()
		}
		sess.close(ctx)
	}
	return nil
}

func (p *SessionPool) CloseAll(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	p.mu.Lock()
	sessions := make([]*liveACPSession, 0, len(p.acp))
	for _, s := range p.acp {
		sessions = append(sessions, s)
	}
	cancels := make([]context.CancelFunc, 0, len(p.busy))
	for _, fn := range p.busy {
		cancels = append(cancels, fn)
	}
	p.acp = make(map[string]*liveACPSession)
	p.cli = make(map[string]*cliSessionRecord)
	p.busy = make(map[string]context.CancelFunc)
	p.mu.Unlock()

	for _, fn := range cancels {
		fn()
	}
	for _, s := range sessions {
		s.stateMu.Lock()
		cancel := s.activeCancel
		s.stateMu.Unlock()
		if cancel != nil {
			cancel()
		}
		s.close(ctx)
	}
}

func (p *SessionPool) Status(sessionKey string) SessionStatus {
	key := strings.TrimSpace(sessionKey)
	p.mu.Lock()
	sess := p.acp[key]
	rec := p.cli[key]
	_, cliBusy := p.busy[key]
	p.mu.Unlock()

	if sess != nil {
		sess.stateMu.Lock()
		busy := sess.busy
		turns := sess.turns
		sess.stateMu.Unlock()
		state := SessionIdle
		if busy {
			state = SessionBusy
		}
		return SessionStatus{
			SessionKey:  key,
			State:       state,
			ProfileID:   sess.profileID,
			SessionID:   string(sess.sessionID),
			Turns:       turns,
			Version:     sess.version,
			Containment: cloneContainmentInfo(sess.containment),
		}
	}
	if rec != nil {
		state := SessionIdle
		if cliBusy {
			state = SessionBusy
		}
		return SessionStatus{
			SessionKey: key,
			State:      state,
			ProfileID:  rec.profileID,
			SessionID:  rec.sessionID,
			Turns:      rec.turns,
			Version:    rec.version,
		}
	}
	return SessionStatus{SessionKey: key, State: SessionClosed}
}
