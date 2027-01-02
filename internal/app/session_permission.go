package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const permissionSubBufferCap = 16

type pendingPermission struct {
	sessionID string
	prompt    workflow.PermissionPrompt
	replyCh   chan workflow.PermissionDecision
}

type permissionApprovalHub struct {
	nextSeq atomic.Uint64

	mu      sync.Mutex
	nextSub uint64
	pending map[string]*pendingPermission
	order   []string
	subs    map[string]map[uint64]chan []workflow.PermissionPrompt
	allSubs map[uint64]chan []workflow.PermissionPrompt
}

func newPermissionApprovalHub() *permissionApprovalHub {
	return &permissionApprovalHub{
		pending: make(map[string]*pendingPermission),
		subs:    make(map[string]map[uint64]chan []workflow.PermissionPrompt),
		allSubs: make(map[uint64]chan []workflow.PermissionPrompt),
	}
}

func (h *permissionApprovalHub) listAllLocked() []workflow.PermissionPrompt {
	var out []workflow.PermissionPrompt
	for _, id := range h.order {
		if p := h.pending[id]; p != nil {
			out = append(out, workflow.ClonePermissionPrompt(p.prompt))
		}
	}
	return out
}

func (h *permissionApprovalHub) snapshotAllAndTargetsLocked() ([]workflow.PermissionPrompt, []chan []workflow.PermissionPrompt) {
	list := h.listAllLocked()
	targets := make([]chan []workflow.PermissionPrompt, 0, len(h.allSubs))
	for _, ch := range h.allSubs {
		targets = append(targets, ch)
	}
	return list, targets
}

func (h *permissionApprovalHub) listLocked(sessionID string) []workflow.PermissionPrompt {
	sid := strings.TrimSpace(sessionID)
	var out []workflow.PermissionPrompt
	for _, id := range h.order {
		if p := h.pending[id]; p != nil && p.sessionID == sid {
			out = append(out, workflow.ClonePermissionPrompt(p.prompt))
		}
	}
	return out
}

func (h *permissionApprovalHub) snapshotAndTargetsLocked(sessionID string) ([]workflow.PermissionPrompt, []chan []workflow.PermissionPrompt) {
	sid := strings.TrimSpace(sessionID)
	list := h.listLocked(sid)
	m := h.subs[sid]
	targets := make([]chan []workflow.PermissionPrompt, 0, len(m))
	for _, ch := range m {
		targets = append(targets, ch)
	}
	return list, targets
}

func broadcastPermissions(list []workflow.PermissionPrompt, targets []chan []workflow.PermissionPrompt) {
	for _, ch := range targets {
		item := workflow.ClonePermissionPrompts(list)
		select {
		case ch <- item:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- item:
			default:
			}
		}
	}
}

func (h *permissionApprovalHub) Request(ctx context.Context, sessionID, laneID string, prompt workflow.PermissionPrompt) (workflow.PermissionDecision, error) {
	if h == nil {
		return workflow.PermissionDecision{Cancelled: true}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	sid := strings.TrimSpace(sessionID)
	lane := normalizeLaneID(laneID)
	reqID := fmt.Sprintf("perm-%d", h.nextSeq.Add(1))
	cp := workflow.ClonePermissionPrompt(prompt)
	cp.RequestID = reqID
	cp.SessionKey = sid
	cp.LaneID = lane
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = time.Now().UTC()
	}
	entry := &pendingPermission{
		sessionID: sid,
		prompt:    cp,
		replyCh:   make(chan workflow.PermissionDecision, 1),
	}

	h.mu.Lock()
	h.pending[reqID] = entry
	h.order = append(h.order, reqID)
	list, targets := h.snapshotAndTargetsLocked(sid)
	allList, allTargets := h.snapshotAllAndTargetsLocked()
	h.mu.Unlock()
	broadcastPermissions(list, targets)
	broadcastPermissions(allList, allTargets)

	defer func() {
		h.mu.Lock()
		if _, exists := h.pending[reqID]; exists {
			delete(h.pending, reqID)
			h.order = slices.DeleteFunc(h.order, func(id string) bool { return id == reqID })
			list, targets = h.snapshotAndTargetsLocked(sid)
			allList, allTargets = h.snapshotAllAndTargetsLocked()
		} else {
			targets = nil
			allTargets = nil
		}
		h.mu.Unlock()
		if len(targets) > 0 {
			broadcastPermissions(list, targets)
		}
		if len(allTargets) > 0 {
			broadcastPermissions(allList, allTargets)
		}
	}()

	select {
	case dec := <-entry.replyCh:
		dec.RequestID = reqID
		return dec, nil
	case <-ctx.Done():
		return workflow.PermissionDecision{RequestID: reqID, Cancelled: true}, ctx.Err()
	}
}

func (h *permissionApprovalHub) List(sessionID string) []workflow.PermissionPrompt {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.listLocked(sessionID)
}

func (h *permissionApprovalHub) Respond(reqID, optionID string, cancelled bool) error {
	if h == nil {
		return appErr("input", "权限审批中心未初始化", reqID, "", false)
	}
	id := strings.TrimSpace(reqID)
	h.mu.Lock()
	entry := h.pending[id]
	if entry == nil {
		h.mu.Unlock()
		return appErr("input", "权限审批请求已过期或已处理", id, "", false)
	}
	delete(h.pending, id)
	h.order = slices.DeleteFunc(h.order, func(k string) bool { return k == id })
	list, targets := h.snapshotAndTargetsLocked(entry.sessionID)
	allList, allTargets := h.snapshotAllAndTargetsLocked()
	h.mu.Unlock()

	entry.replyCh <- workflow.PermissionDecision{
		RequestID: id,
		OptionID:  strings.TrimSpace(optionID),
		Cancelled: cancelled,
	}
	broadcastPermissions(list, targets)
	broadcastPermissions(allList, allTargets)
	return nil
}

func (h *permissionApprovalHub) ListAll() []workflow.PermissionPrompt {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.listAllLocked()
}

func (h *permissionApprovalHub) SubscribeAll() (<-chan []workflow.PermissionPrompt, func()) {
	ch := make(chan []workflow.PermissionPrompt, permissionSubBufferCap)
	if h == nil {
		close(ch)
		return ch, func() {}
	}
	h.mu.Lock()
	h.nextSub++
	subID := h.nextSub
	if h.allSubs == nil {
		h.allSubs = make(map[uint64]chan []workflow.PermissionPrompt)
	}
	h.allSubs[subID] = ch
	initList := h.listAllLocked()
	if len(initList) > 0 {
		ch <- initList
	}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.allSubs, subID)
			h.mu.Unlock()
		})
	}
}

func (h *permissionApprovalHub) Subscribe(sessionID string) (<-chan []workflow.PermissionPrompt, func()) {
	ch := make(chan []workflow.PermissionPrompt, permissionSubBufferCap)
	if h == nil || strings.TrimSpace(sessionID) == "" {
		close(ch)
		return ch, func() {}
	}
	sid := strings.TrimSpace(sessionID)
	h.mu.Lock()
	h.nextSub++
	subID := h.nextSub
	if h.subs[sid] == nil {
		h.subs[sid] = make(map[uint64]chan []workflow.PermissionPrompt)
	}
	h.subs[sid][subID] = ch
	initList := h.listLocked(sid)
	if len(initList) > 0 {
		// 刚创建的通道缓冲为 permissionSubBufferCap，持锁写入不会阻塞，可防止解锁后并发广播塞满。
		ch <- initList
	}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			if m := h.subs[sid]; m != nil {
				delete(m, subID)
				if len(m) == 0 {
					delete(h.subs, sid)
				}
			}
			h.mu.Unlock()
		})
	}
}

func (s *Service) mainRiverPermission() executor.PermissionMode {
	if s == nil {
		return executor.PermNativeShell
	}
	if ws, err := s.GetSettings(); err == nil && ws.ExperimentalMainReadOnly {
		return executor.PermReadOnly
	}
	return executor.PermNativeShell
}

// ListPendingPermissions 返回指定会话当前待用户审批的 ACP 权限请求列表。
func (s *Service) ListPendingPermissions(sessionID string) []workflow.PermissionPrompt {
	if s == nil || s.permHub == nil {
		return nil
	}
	return s.permHub.List(sessionID)
}

// RespondPermission 提交用户对指定 ACP 权限审批请求的决定（允许/拒绝/取消）。
func (s *Service) RespondPermission(reqID, optionID string, cancelled bool) error {
	if s == nil || s.permHub == nil {
		return appErr("input", "权限审批中心未初始化", reqID, "", false)
	}
	return s.permHub.Respond(reqID, optionID, cancelled)
}

// SubscribePermissionPrompts 订阅指定会话的待审批 ACP 权限请求变更。
func (s *Service) SubscribePermissionPrompts(sessionID string) (<-chan []workflow.PermissionPrompt, func()) {
	if s == nil || s.permHub == nil || !validSessionID(strings.TrimSpace(sessionID)) {
		ch := make(chan []workflow.PermissionPrompt)
		close(ch)
		return ch, func() {}
	}
	return s.permHub.Subscribe(sessionID)
}

// ListAllPendingPermissions 返回全部会话当前待用户审批的 ACP 权限请求列表。
func (s *Service) ListAllPendingPermissions() []workflow.PermissionPrompt {
	if s == nil || s.permHub == nil {
		return nil
	}
	return s.permHub.ListAll()
}

// SubscribeAllPermissionPrompts 订阅全部会话的待审批 ACP 权限请求变更。
func (s *Service) SubscribeAllPermissionPrompts() (<-chan []workflow.PermissionPrompt, func()) {
	if s == nil || s.permHub == nil {
		ch := make(chan []workflow.PermissionPrompt)
		close(ch)
		return ch, func() {}
	}
	return s.permHub.SubscribeAll()
}
