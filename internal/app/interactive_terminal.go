package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	interactiveReplayCapBytes      = 64 * 1024
	interactiveAgentOutputCapBytes = 32 * 1024
	interactiveDefaultHumanWait    = 10 * time.Minute
	interactiveViewerBufCap        = 64
	interactiveSnapshotBufCap      = 16
	interactiveHandbackNotice      = "\n[人工接管已完成，原始键盘输入未记入上下文]\n"
)

var (
	// ErrInputOwnedByHuman 表示当前终端键盘归属为人工，Agent 禁止写入。
	ErrInputOwnedByHuman = errors.New("interactive terminal: input is currently owned by human")
	// ErrInteractiveTerminalNotFound 表示指定 ID 的受控交互终端不存在。
	ErrInteractiveTerminalNotFound = errors.New("interactive terminal: session not found")
	// ErrInteractiveTerminalClosed 表示受控交互终端已进入终态。
	ErrInteractiveTerminalClosed = errors.New("interactive terminal: session already finished")
)

// StartInteractiveCommandRequest 描述显式启用的受控交互终端命令请求。
type StartInteractiveCommandRequest struct {
	SessionID        string                      `json:"session_id,omitempty"`
	TributaryID      string                      `json:"tributary_id,omitempty"`
	TaskTitle        string                      `json:"task_title,omitempty"`
	WorktreeDir      string                      `json:"worktree_dir"`
	Command          []string                    `json:"command"`
	Env              []string                    `json:"env,omitempty"`
	InitialOwner     workflow.TerminalInputOwner `json:"initial_owner,omitempty"`
	WaitPromptMarker string                      `json:"wait_prompt_marker,omitempty"`
	WaitReason       string                      `json:"wait_reason,omitempty"`
	IdleTimeout      time.Duration               `json:"idle_timeout,omitempty"`
	HumanWaitTimeout time.Duration               `json:"human_wait_timeout,omitempty"`
	CeilingTimeout   time.Duration               `json:"ceiling_timeout,omitempty"`
	Cols             int                         `json:"cols,omitempty"`
	Rows             int                         `json:"rows,omitempty"`
}

// InteractiveViewerConn 是提供给桌面端 MyGo terminal.Options.Conn 的受控连接。
// Close() 仅解绑 UI 观察者，绝不杀死底层 ConPTY 进程；Write() 仅在归属为 human 时透传字节。
type InteractiveViewerConn interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
}

type interactiveTerminalManager struct {
	starter proc.PTYStarter
	mu      sync.Mutex
	seq     atomic.Uint64
	items   map[string]*interactiveTerminalEntry
}

func newInteractiveTerminalManager(starter proc.PTYStarter) *interactiveTerminalManager {
	if starter == nil {
		starter = proc.NewOSPTYStarter()
	}
	return &interactiveTerminalManager{
		starter: starter,
		items:   make(map[string]*interactiveTerminalEntry),
	}
}

type interactiveViewer struct {
	entry     *interactiveTerminalEntry
	id        uint64
	ch        chan []byte
	pending   []byte
	closed    bool
	closeOnce sync.Once
	mu        sync.Mutex
}

type interactiveTerminalEntry struct {
	id         string
	pty        proc.PTYProcess
	waitMarker string
	defaultHW  time.Duration

	mu              sync.Mutex
	snap            workflow.InteractiveTerminalSnapshot
	replay          ringBytes
	agentBuf        ringBytes
	markerTail      string
	cancelledByUser bool
	timedOutByHW    bool
	hwTimer         *time.Timer
	nextViewerID    uint64
	viewers         map[uint64]*interactiveViewer
	nextSubID       uint64
	subs            map[uint64]chan workflow.InteractiveTerminalSnapshot
	resumeCh        chan struct{}
	drainDone       chan struct{}
	done            chan struct{}
}

type ringBytes struct {
	cap int
	buf []byte
}

func (r *ringBytes) append(p []byte) {
	if r.cap <= 0 || len(p) == 0 {
		return
	}
	if len(p) >= r.cap {
		r.buf = append(r.buf[:0], p[len(p)-r.cap:]...)
		return
	}
	overflow := len(r.buf) + len(p) - r.cap
	if overflow > 0 {
		copy(r.buf, r.buf[overflow:])
		r.buf = r.buf[:len(r.buf)-overflow]
	}
	r.buf = append(r.buf, p...)
}

func (r *ringBytes) snapshot() []byte {
	if len(r.buf) == 0 {
		return nil
	}
	cp := make([]byte, len(r.buf))
	copy(cp, r.buf)
	return cp
}

func (m *interactiveTerminalManager) CloseAll() {
	m.mu.Lock()
	list := make([]*interactiveTerminalEntry, 0, len(m.items))
	for _, e := range m.items {
		list = append(list, e)
	}
	m.mu.Unlock()
	for _, e := range list {
		_ = e.cancel()
	}
}

func (m *interactiveTerminalManager) get(id string) (*interactiveTerminalEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[strings.TrimSpace(id)]
	if !ok {
		return nil, ErrInteractiveTerminalNotFound
	}
	return e, nil
}

func (e *interactiveTerminalEntry) snapshotLocked() workflow.InteractiveTerminalSnapshot {
	return workflow.CloneInteractiveTerminalSnapshot(e.snap)
}

func (e *interactiveTerminalEntry) notifyLocked() {
	snap := e.snapshotLocked()
	for _, ch := range e.subs {
		select {
		case ch <- workflow.CloneInteractiveTerminalSnapshot(snap):
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- workflow.CloneInteractiveTerminalSnapshot(snap):
			default:
			}
		}
	}
}

func (e *interactiveTerminalEntry) armHumanWaitLocked(waitTimeout time.Duration) {
	if e.hwTimer != nil {
		e.hwTimer.Stop()
		e.hwTimer = nil
	}
	if waitTimeout <= 0 {
		waitTimeout = e.defaultHW
	}
	if waitTimeout <= 0 {
		waitTimeout = interactiveDefaultHumanWait
	}
	e.snap.HumanWaitDeadline = time.Now().UTC().Add(waitTimeout)
	e.hwTimer = time.AfterFunc(waitTimeout, func() {
		e.onHumanWaitExpired()
	})
}

func (e *interactiveTerminalEntry) disarmHumanWaitLocked() {
	if e.hwTimer != nil {
		e.hwTimer.Stop()
		e.hwTimer = nil
	}
	e.snap.HumanWaitDeadline = time.Time{}
}

func (e *interactiveTerminalEntry) onHumanWaitExpired() {
	e.mu.Lock()
	if workflow.IsInteractiveTerminalFinal(e.snap.Phase) {
		e.mu.Unlock()
		return
	}
	e.timedOutByHW = true
	e.snap.Phase = workflow.InteractivePhaseTimedOut
	e.snap.Succeeded = false
	e.snap.Error = proc.ErrHumanWaitTimeout.Error()
	e.snap.UpdatedAt = time.Now().UTC()
	e.disarmHumanWaitLocked()
	e.notifyLocked()
	e.mu.Unlock()
	_ = e.pty.Terminate(2 * time.Second)
}

func (e *interactiveTerminalEntry) drainLoop() {
	if e.drainDone != nil {
		defer close(e.drainDone)
	}
	buf := make([]byte, 4096)
	for {
		n, err := e.pty.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			e.handleOutput(chunk)
		}
		if err != nil {
			break
		}
	}
	e.closeViewers()
}

func (e *interactiveTerminalEntry) handleOutput(chunk []byte) {
	e.mu.Lock()
	e.replay.append(chunk)
	if e.snap.Owner == workflow.TerminalOwnerAgent && !workflow.IsInteractiveTerminalFinal(e.snap.Phase) {
		e.agentBuf.append(chunk)
		if e.waitMarker != "" && e.snap.Phase != workflow.InteractivePhaseAwaitingHuman {
			e.markerTail += string(chunk)
			if len(e.markerTail) > 2048 {
				e.markerTail = e.markerTail[len(e.markerTail)-2048:]
			}
			if strings.Contains(e.markerTail, e.waitMarker) {
				e.markerTail = ""
				e.snap.Phase = workflow.InteractivePhaseAwaitingHuman
				if e.snap.WaitReason == "" {
					e.snap.WaitReason = "命令等待人工按键或确认"
				}
				e.snap.UpdatedAt = time.Now().UTC()
				e.pty.PauseIdle()
				e.armHumanWaitLocked(e.defaultHW)
				e.notifyLocked()
			}
		}
	}
	viewers := make([]*interactiveViewer, 0, len(e.viewers))
	for _, v := range e.viewers {
		viewers = append(viewers, v)
	}
	e.mu.Unlock()

	for _, v := range viewers {
		v.push(chunk)
	}
}

func (e *interactiveTerminalEntry) waitLoop() {
	defer close(e.done)
	res, err := e.pty.Wait()
	if e.drainDone != nil {
		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-e.drainDone:
		case <-timer.C:
		}
		timer.Stop()
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.disarmHumanWaitLocked()
	e.snap.ExitCode = res.ExitCode
	e.snap.Exited = res.Exited
	e.snap.UpdatedAt = time.Now().UTC()

	switch {
	case e.cancelledByUser:
		e.snap.Phase = workflow.InteractivePhaseCancelled
		e.snap.Succeeded = false
		if e.snap.Error == "" {
			e.snap.Error = "用户已取消交互终端进程"
		}
	case e.timedOutByHW || res.Fault == proc.FaultHumanWaitTimeout:
		e.snap.Phase = workflow.InteractivePhaseTimedOut
		e.snap.Succeeded = false
		if e.snap.Error == "" {
			e.snap.Error = proc.ErrHumanWaitTimeout.Error()
		}
	case res.Fault == proc.FaultCancelled:
		e.snap.Phase = workflow.InteractivePhaseCancelled
		e.snap.Succeeded = false
		if err != nil {
			e.snap.Error = err.Error()
		}
	case res.Fault == proc.FaultIdleTimeout || res.Fault == proc.FaultCeilingTimeout:
		e.snap.Phase = workflow.InteractivePhaseTimedOut
		e.snap.Succeeded = false
		if err != nil {
			e.snap.Error = err.Error()
		}
	case res.Fault != proc.FaultNone || !res.Exited:
		e.snap.Phase = workflow.InteractivePhaseFailed
		e.snap.Succeeded = false
		if err != nil {
			e.snap.Error = err.Error()
		}
	default:
		e.snap.Phase = workflow.InteractivePhaseExited
		e.snap.Succeeded = res.ExitCode == 0
		if err != nil && res.ExitCode != 0 {
			e.snap.Error = err.Error()
		}
	}
	e.notifyLocked()
}

func (e *interactiveTerminalEntry) closeViewers() {
	e.mu.Lock()
	viewers := make([]*interactiveViewer, 0, len(e.viewers))
	for _, v := range e.viewers {
		viewers = append(viewers, v)
	}
	e.viewers = map[uint64]*interactiveViewer{}
	e.mu.Unlock()
	for _, v := range viewers {
		v.closeLocal()
	}
}

func (e *interactiveTerminalEntry) cancel() error {
	e.mu.Lock()
	if workflow.IsInteractiveTerminalFinal(e.snap.Phase) {
		e.mu.Unlock()
		return nil
	}
	e.cancelledByUser = true
	e.snap.Phase = workflow.InteractivePhaseCancelled
	e.snap.Succeeded = false
	e.snap.Error = "用户已取消交互终端进程"
	e.snap.UpdatedAt = time.Now().UTC()
	e.disarmHumanWaitLocked()
	e.notifyLocked()
	e.mu.Unlock()
	return e.pty.Terminate(2 * time.Second)
}

func (v *interactiveViewer) push(chunk []byte) {
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return
	}
	select {
	case v.ch <- chunk:
	default:
		// UI 慢读取时丢弃最旧块，绝不阻塞 ConPTY drain 协程。
		select {
		case <-v.ch:
		default:
		}
		select {
		case v.ch <- chunk:
		default:
		}
	}
	v.mu.Unlock()
}

func (v *interactiveViewer) closeLocal() {
	v.closeOnce.Do(func() {
		v.mu.Lock()
		v.closed = true
		close(v.ch)
		v.mu.Unlock()
	})
}

func (v *interactiveViewer) Read(p []byte) (int, error) {
	v.mu.Lock()
	if len(v.pending) > 0 {
		n := copy(p, v.pending)
		v.pending = v.pending[n:]
		v.mu.Unlock()
		return n, nil
	}
	ch := v.ch
	v.mu.Unlock()

	chunk, ok := <-ch
	if !ok {
		return 0, io.EOF
	}
	n := copy(p, chunk)
	if n < len(chunk) {
		v.mu.Lock()
		v.pending = append(v.pending, chunk[n:]...)
		v.mu.Unlock()
	}
	return n, nil
}

// Write 仅在输入归属为 human 且终端未终态时透传键盘输入；
// Agent 控制期内静默丢弃人类输入以维持只读观察语义（不报错断开终端视图）。
func (v *interactiveViewer) Write(p []byte) (int, error) {
	e := v.entry
	e.mu.Lock()
	allowed := e.snap.Owner == workflow.TerminalOwnerHuman && !workflow.IsInteractiveTerminalFinal(e.snap.Phase)
	e.mu.Unlock()
	if !allowed {
		return len(p), nil
	}
	return e.pty.Write(p)
}

func (v *interactiveViewer) Resize(cols, rows int) error {
	return v.entry.pty.Resize(cols, rows)
}

// Close 仅将当前 UI viewer 从广播表解绑，绝不杀死底层受控 ConPTY 进程。
func (v *interactiveViewer) Close() error {
	e := v.entry
	e.mu.Lock()
	delete(e.viewers, v.id)
	e.mu.Unlock()
	v.closeLocal()
	return nil
}

// StartInteractiveCommand 在指定 Worktree 目录启动显式选中的受控交互终端命令。
func (s *Service) StartInteractiveCommand(ctx context.Context, req StartInteractiveCommandRequest) (workflow.InteractiveTerminalSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(req.Command) == 0 || strings.TrimSpace(req.Command[0]) == "" {
		return workflow.InteractiveTerminalSnapshot{}, appErr("input", "必须提供显式交互命令", "", "", false)
	}
	dir := strings.TrimSpace(req.WorktreeDir)
	if dir == "" {
		return workflow.InteractiveTerminalSnapshot{}, appErr("input", "必须提供 Worktree 目录", "", "", false)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return workflow.InteractiveTerminalSnapshot{}, appErr("input", "Worktree 目录不可访问", dir, "", false)
	}
	owner := req.InitialOwner
	if owner != workflow.TerminalOwnerHuman {
		owner = workflow.TerminalOwnerAgent
	}
	phase := workflow.InteractivePhaseRunningAgent
	if owner == workflow.TerminalOwnerHuman {
		phase = workflow.InteractivePhaseHumanActive
	}
	hwTimeout := req.HumanWaitTimeout
	if hwTimeout <= 0 {
		hwTimeout = interactiveDefaultHumanWait
	}
	p, err := s.interactiveTerms.starter.StartPTY(ctx, proc.PTYSpec{
		Path:           req.Command[0],
		Args:           req.Command[1:],
		Dir:            dir,
		Env:            req.Env,
		Cols:           req.Cols,
		Rows:           req.Rows,
		IdleTimeout:    req.IdleTimeout,
		CeilingTimeout: req.CeilingTimeout,
	})
	if err != nil {
		return workflow.InteractiveTerminalSnapshot{}, appErr("environment", "启动受控交互终端失败", err.Error(), dir, false)
	}

	id := fmt.Sprintf("iterm-%d", s.interactiveTerms.seq.Add(1))
	now := s.now()
	entry := &interactiveTerminalEntry{
		id:         id,
		pty:        p,
		waitMarker: req.WaitPromptMarker,
		defaultHW:  hwTimeout,
		snap: workflow.InteractiveTerminalSnapshot{
			ID:          id,
			SessionID:   strings.TrimSpace(req.SessionID),
			TributaryID: strings.TrimSpace(req.TributaryID),
			TaskTitle:   strings.TrimSpace(req.TaskTitle),
			WorktreeDir: dir,
			Command:     append([]string(nil), req.Command...),
			PID:         p.PID(),
			Phase:       phase,
			Owner:       owner,
			WaitReason:  strings.TrimSpace(req.WaitReason),
			ExitCode:    -1,
			UpdatedAt:   now,
		},
		replay:   ringBytes{cap: interactiveReplayCapBytes},
		agentBuf: ringBytes{cap: interactiveAgentOutputCapBytes},
		viewers:  make(map[uint64]*interactiveViewer),
		subs:     make(map[uint64]chan workflow.InteractiveTerminalSnapshot),
		resumeCh:  make(chan struct{}),
		drainDone: make(chan struct{}),
		done:      make(chan struct{}),
	}
	if owner == workflow.TerminalOwnerHuman {
		entry.pty.PauseIdle()
		entry.mu.Lock()
		entry.armHumanWaitLocked(hwTimeout)
		entry.mu.Unlock()
	}

	s.interactiveTerms.mu.Lock()
	s.interactiveTerms.items[id] = entry
	s.interactiveTerms.mu.Unlock()

	go entry.drainLoop()
	go entry.waitLoop()

	entry.mu.Lock()
	snap := entry.snapshotLocked()
	entry.mu.Unlock()
	return snap, nil
}
