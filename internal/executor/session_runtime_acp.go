package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type liveACPSession struct {
	turnMu sync.Mutex

	key            string
	profileID      string
	workDir        string
	role           workflow.Role
	guardMode      workflow.GuardMode
	permission     PermissionMode
	mcpSig         string
	version        string
	imageSupported bool
	forkSupported  bool
	mcpCaps        acp.McpCapabilities
	sessionID      acp.SessionId
	containment    *RuntimeContainmentInfo

	proc       proc.Process
	conn       *acp.ClientSideConnection
	client     *acpClient
	stderrDone chan struct{}
	stderrTail *redactedTailBuffer

	stateMu      sync.Mutex
	busy         bool
	turns        int
	activeCancel context.CancelFunc
	diagMu       sync.Mutex
	diagWriter   io.Writer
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
		Role:               req.Role,
		Profile:            req.Profile,
		WorkDir:            absWork,
		Permission:         perm,
		Prompt:             req.Prompt,
		AllowedScope:       req.AllowedScope,
		DiagnosticLog:      req.DiagnosticLog,
		OnEvent:            req.OnEvent,
		IdleTimeout:        req.IdleTimeout,
		CeilingTimeout:     req.CeilingTimeout,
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
		// 区分超时与用户取消：超时按失败上报，仅主动取消按 cancelled 分类；会话健康时保留长连接。
		if turnErr := turnCtx.Err(); turnErr != nil && !sess.isDead() {
			cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
			cErr := sess.conn.Cancel(cancelCtx, acp.CancelNotification{SessionId: sess.sessionID})
			cancel()
			sess.client.flushPending()
			res := sess.client.result(sess.version, string(sess.sessionID))
			// 宿主已显式发送 ACP CancelNotification，未关闭的 in_progress 压缩态应按 cancelled 收尾。
			res.Compaction = sess.client.finalizeCompaction(true)
			label := "acp prompt cancelled"
			if errors.Is(turnErr, context.DeadlineExceeded) {
				label = "acp prompt timed out"
			}
			if cErr != nil || sess.isDead() {
				p.evictACP(key, sess)
				return res, appendStderrTail(fmt.Errorf("%s: %w", label, turnErr), sess.stderrTailString())
			}
			return res, fmt.Errorf("%s: %w", label, turnErr)
		}
		res := sess.client.result(sess.version, string(sess.sessionID))
		res.Compaction = sess.client.finalizeCompaction(false)
		p.evictACP(key, sess)
		return res, appendStderrTail(fmt.Errorf("acp prompt: %w", promptErr), sess.stderrTailString())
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

func (s *liveACPSession) stderrTailString() string {
	if s == nil {
		return ""
	}
	return s.stderrTail.String()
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
