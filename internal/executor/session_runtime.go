package executor

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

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
	SessionKey         string
	TributaryID        string
	AttemptID          string
	Role               workflow.Role
	Profile            AgentProfile
	WorkDir            string
	Permission         PermissionMode
	Prompt             string
	Attachments        []workflow.PromptAttachment
	AllowedScope       []string
	DiagnosticLog      io.Writer
	OnEvent            StreamHandler
	OnLifecycle        func(workflow.LifecycleEvent)
	OnControls         func(workflow.SessionControlsSnapshot)
	PermissionPrompter PermissionPrompter
	IdleTimeout        time.Duration
	CeilingTimeout     time.Duration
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
	SessionKey  string                  `json:"session_key"`
	State       SessionState            `json:"state"`
	ProfileID   string                  `json:"profile_id,omitempty"`
	SessionID   string                  `json:"session_id,omitempty"`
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
