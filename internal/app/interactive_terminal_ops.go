package app

import (
	"context"
	"sort"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ListInteractiveTerminals 返回当前服务托管的全部受控交互终端快照（按 ID 稳定排序）。
func (s *Service) ListInteractiveTerminals() []workflow.InteractiveTerminalSnapshot {
	if s == nil || s.interactiveTerms == nil {
		return nil
	}
	s.interactiveTerms.mu.Lock()
	entries := make([]*interactiveTerminalEntry, 0, len(s.interactiveTerms.items))
	for _, e := range s.interactiveTerms.items {
		entries = append(entries, e)
	}
	s.interactiveTerms.mu.Unlock()

	out := make([]workflow.InteractiveTerminalSnapshot, 0, len(entries))
	for _, e := range entries {
		e.mu.Lock()
		out = append(out, e.snapshotLocked())
		e.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// InspectInteractiveTerminal 返回指定受控交互终端的只读状态快照。
func (s *Service) InspectInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error) {
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return workflow.InteractiveTerminalSnapshot{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.snapshotLocked(), nil
}

// AgentWriteInteractive 允许 Agent 在拥有输入归属且进程未终态时向 PTY 写入指令。
func (s *Service) AgentWriteInteractive(id string, p []byte) error {
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return err
	}
	e.mu.Lock()
	if workflow.IsInteractiveTerminalFinal(e.snap.Phase) {
		e.mu.Unlock()
		return ErrInteractiveTerminalClosed
	}
	if e.snap.Owner != workflow.TerminalOwnerAgent {
		e.mu.Unlock()
		return ErrInputOwnedByHuman
	}
	e.mu.Unlock()
	_, wErr := e.pty.Write(p)
	return wErr
}

// AgentVisibleOutput 返回仅在 Agent 归属期内采集的有界输出（绝不含人工原始键盘输入）。
func (s *Service) AgentVisibleOutput(id string) (string, error) {
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return string(e.agentBuf.snapshot()), nil
}

// RequestHumanTakeover 将受控终端切换为等待人工接管态，并暂停空闲卡死检测。
func (s *Service) RequestHumanTakeover(id, reason string, waitTimeout time.Duration) (workflow.InteractiveTerminalSnapshot, error) {
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return workflow.InteractiveTerminalSnapshot{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if workflow.IsInteractiveTerminalFinal(e.snap.Phase) {
		return e.snapshotLocked(), ErrInteractiveTerminalClosed
	}
	e.snap.Phase = workflow.InteractivePhaseAwaitingHuman
	if reason != "" {
		e.snap.WaitReason = reason
	}
	e.snap.UpdatedAt = s.now()
	e.pty.PauseIdle()
	e.armHumanWaitLocked(waitTimeout)
	e.notifyLocked()
	return e.snapshotLocked(), nil
}

// TakeOverInteractiveTerminal 将键盘输入归属权交给人工，阻断 Agent 写入并保持空闲暂停。
func (s *Service) TakeOverInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error) {
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return workflow.InteractiveTerminalSnapshot{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if workflow.IsInteractiveTerminalFinal(e.snap.Phase) {
		return e.snapshotLocked(), ErrInteractiveTerminalClosed
	}
	e.snap.Owner = workflow.TerminalOwnerHuman
	e.snap.Phase = workflow.InteractivePhaseHumanActive
	e.snap.UpdatedAt = s.now()
	e.pty.PauseIdle()
	if e.hwTimer == nil {
		e.armHumanWaitLocked(e.defaultHW)
	}
	e.notifyLocked()
	return e.snapshotLocked(), nil
}

// HandBackInteractiveTerminal 将键盘归属权明确交回 Agent，恢复空闲检测并写入非敏感边界提示。
func (s *Service) HandBackInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error) {
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return workflow.InteractiveTerminalSnapshot{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if workflow.IsInteractiveTerminalFinal(e.snap.Phase) {
		return e.snapshotLocked(), ErrInteractiveTerminalClosed
	}
	if e.snap.Owner == workflow.TerminalOwnerAgent && e.snap.Phase == workflow.InteractivePhaseResumedAgent {
		return e.snapshotLocked(), nil
	}
	e.disarmHumanWaitLocked()
	e.snap.Owner = workflow.TerminalOwnerAgent
	e.snap.Phase = workflow.InteractivePhaseResumedAgent
	e.snap.WaitReason = ""
	e.snap.UpdatedAt = s.now()
	e.agentBuf.append([]byte(interactiveHandbackNotice))
	e.pty.ResumeIdle()
	close(e.resumeCh)
	e.resumeCh = make(chan struct{})
	e.notifyLocked()
	return e.snapshotLocked(), nil
}

// CancelInteractiveTerminal 显式终止受控交互终端进程树，确保终态为 cancelled 且绝不误报成功。
func (s *Service) CancelInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error) {
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return workflow.InteractiveTerminalSnapshot{}, err
	}
	termErr := e.cancel()
	<-e.done
	e.mu.Lock()
	snap := e.snapshotLocked()
	e.mu.Unlock()
	return snap, termErr
}

// AttachInteractiveViewer 创建一个可安全挂载到 MyGo terminal.Options.Conn 的只读/受控视图连接。
// 连接建立时会预填充最近 64KB 环形回放缓冲；关闭该连接仅解绑视图，绝不杀死底层进程。
func (s *Service) AttachInteractiveViewer(id string) (InteractiveViewerConn, workflow.InteractiveTerminalSnapshot, error) {
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return nil, workflow.InteractiveTerminalSnapshot{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nextViewerID++
	vid := e.nextViewerID
	v := &interactiveViewer{
		entry:   e,
		id:      vid,
		ch:      make(chan []byte, interactiveViewerBufCap),
		pending: e.replay.snapshot(),
	}
	if workflow.IsInteractiveTerminalFinal(e.snap.Phase) {
		v.closed = true
		close(v.ch)
	} else {
		e.viewers[vid] = v
	}
	return v, e.snapshotLocked(), nil
}

// SubscribeInteractiveTerminal 订阅指定受控交互终端的状态快照变化。
func (s *Service) SubscribeInteractiveTerminal(id string) (<-chan workflow.InteractiveTerminalSnapshot, func(), error) {
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return nil, func() {}, err
	}
	ch := make(chan workflow.InteractiveTerminalSnapshot, interactiveSnapshotBufCap)
	e.mu.Lock()
	e.nextSubID++
	sid := e.nextSubID
	e.subs[sid] = ch
	ch <- e.snapshotLocked()
	e.mu.Unlock()

	unsub := func() {
		e.mu.Lock()
		if _, ok := e.subs[sid]; ok {
			delete(e.subs, sid)
			close(ch)
		}
		e.mu.Unlock()
	}
	return ch, unsub, nil
}

// WaitForAgentControl 阻塞直到终端归属为 Agent、进入终态或 ctx 取消。
func (s *Service) WaitForAgentControl(ctx context.Context, id string) (workflow.InteractiveTerminalSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return workflow.InteractiveTerminalSnapshot{}, err
	}
	for {
		e.mu.Lock()
		if e.snap.Owner == workflow.TerminalOwnerAgent || workflow.IsInteractiveTerminalFinal(e.snap.Phase) {
			snap := e.snapshotLocked()
			e.mu.Unlock()
			return snap, nil
		}
		resumed := e.resumeCh
		done := e.done
		e.mu.Unlock()

		select {
		case <-resumed:
		case <-done:
		case <-ctx.Done():
			return workflow.InteractiveTerminalSnapshot{}, ctx.Err()
		}
	}
}

// WaitInteractiveTerminal 等待受控交互终端到达终态并返回最终快照。
func (s *Service) WaitInteractiveTerminal(ctx context.Context, id string) (workflow.InteractiveTerminalSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	e, err := s.interactiveTerms.get(id)
	if err != nil {
		return workflow.InteractiveTerminalSnapshot{}, err
	}
	select {
	case <-e.done:
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.snapshotLocked(), nil
	case <-ctx.Done():
		return workflow.InteractiveTerminalSnapshot{}, ctx.Err()
	}
}
