package app

import (
	"context"
	"strings"
	"sync"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const stateDeltaBufferCap = 64

type tributaryLiveState struct {
	attemptID       string
	executorExited  bool
	executorOutcome string
	lastLifecycle   *workflow.LifecycleEvent
	verifying       bool
}

type stateEventBus struct {
	mu       sync.Mutex
	nextSub  uint64
	versions map[string]uint64
	subs     map[string]map[uint64]chan workflow.StateDeltaEvent
	live     map[string]*tributaryLiveState
}

func newStateEventBus() *stateEventBus {
	return &stateEventBus{
		versions: make(map[string]uint64),
		subs:     make(map[string]map[uint64]chan workflow.StateDeltaEvent),
		live:     make(map[string]*tributaryLiveState),
	}
}

func cloneLifecycleEvent(ev *workflow.LifecycleEvent) *workflow.LifecycleEvent {
	if ev == nil {
		return nil
	}
	cp := *ev
	if ev.ElapsedMs != nil {
		v := *ev.ElapsedMs
		cp.ElapsedMs = &v
	}
	if ev.Usage != nil {
		u := *ev.Usage
		if ev.Usage.InputTokens != nil {
			v := *ev.Usage.InputTokens
			u.InputTokens = &v
		}
		if ev.Usage.OutputTokens != nil {
			v := *ev.Usage.OutputTokens
			u.OutputTokens = &v
		}
		if ev.Usage.TotalTokens != nil {
			v := *ev.Usage.TotalTokens
			u.TotalTokens = &v
		}
		if ev.Usage.CostUSD != nil {
			v := *ev.Usage.CostUSD
			u.CostUSD = &v
		}
		cp.Usage = &u
	}
	return &cp
}

func (s *Service) currentStateVersion(sessionID string, diskFloor uint64) uint64 {
	if s.stateBus == nil {
		return diskFloor
	}
	s.stateBus.mu.Lock()
	defer s.stateBus.mu.Unlock()
	v := s.stateBus.versions[sessionID]
	if diskFloor > v {
		v = diskFloor
		s.stateBus.versions[sessionID] = v
	}
	return v
}

func (s *Service) nextStateVersion(sessionID string) uint64 {
	if s.stateBus == nil {
		return 1
	}
	var diskFloor uint64
	sessionDir, dirErr := s.sessionDirPath(sessionID)
	if dirErr == nil {
		mu := s.sessionFileMu(sessionID)
		mu.Lock()
		rec, recErr := loadSessionRecord(sessionDir)
		if recErr == nil {
			diskFloor = rec.LastStateVersion
		}
		s.stateBus.mu.Lock()
		next := s.stateBus.versions[sessionID]
		if diskFloor > next {
			next = diskFloor
		}
		next++
		s.stateBus.versions[sessionID] = next
		s.stateBus.mu.Unlock()
		if recErr == nil {
			rec.LastStateVersion = next
			_ = saveSessionRecord(sessionDir, rec)
		}
		mu.Unlock()
		return next
	}
	s.stateBus.mu.Lock()
	defer s.stateBus.mu.Unlock()
	next := s.stateBus.versions[sessionID] + 1
	s.stateBus.versions[sessionID] = next
	return next
}

// SubscribeStateEvents 订阅指定会话的权威状态增量事件（带单调 state_version，慢订阅者非阻塞丢弃以触发客户端重拉）。
func (s *Service) SubscribeStateEvents(sessionID string) (<-chan workflow.StateDeltaEvent, func()) {
	ch := make(chan workflow.StateDeltaEvent, stateDeltaBufferCap)
	if s == nil || s.stateBus == nil || !validSessionID(strings.TrimSpace(sessionID)) {
		close(ch)
		return ch, func() {}
	}
	sid := strings.TrimSpace(sessionID)
	s.stateBus.mu.Lock()
	s.stateBus.nextSub++
	subID := s.stateBus.nextSub
	if s.stateBus.subs[sid] == nil {
		s.stateBus.subs[sid] = make(map[uint64]chan workflow.StateDeltaEvent)
	}
	s.stateBus.subs[sid][subID] = ch
	s.stateBus.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			s.stateBus.mu.Lock()
			if m := s.stateBus.subs[sid]; m != nil {
				delete(m, subID)
				if len(m) == 0 {
					delete(s.stateBus.subs, sid)
				}
			}
			s.stateBus.mu.Unlock()
		})
	}
	return ch, unsub
}

func (s *Service) broadcastStateDelta(ev workflow.StateDeltaEvent) {
	if s == nil || s.stateBus == nil {
		return
	}
	s.stateBus.mu.Lock()
	m := s.stateBus.subs[ev.SessionID]
	targets := make([]chan workflow.StateDeltaEvent, 0, len(m))
	for _, ch := range m {
		targets = append(targets, ch)
	}
	s.stateBus.mu.Unlock()
	for _, ch := range targets {
		select {
		case ch <- ev:
		default:
			// 队列满时不阻塞权威写路径；后续事件号跳跃会触发客户端自动只读全量重拉。
		}
	}
}

func (s *Service) setTributaryVerifying(sessionID, tribID string, active bool) {
	if s == nil || s.stateBus == nil {
		return
	}
	key := tributaryRuntimeKey(sessionID, tribID)
	s.stateBus.mu.Lock()
	st := s.stateBus.live[key]
	if st == nil {
		st = &tributaryLiveState{}
		s.stateBus.live[key] = st
	}
	st.verifying = active
	s.stateBus.mu.Unlock()
	s.publishSessionDelta(sessionID, tribID, workflow.StateDeltaTributaryChanged)
}

func (s *Service) currentAuthoritativeAttemptID(sessionID, tribID string) string {
	tribDir, err := s.tributaryDirPath(sessionID, tribID)
	if err != nil {
		return ""
	}
	if cp, cErr := evidence.LoadAttemptCheckpoint(tribDir); cErr == nil && cp.AttemptID != "" {
		return cp.AttemptID
	}
	if rec, rErr := loadTributaryRecord(tribDir); rErr == nil && rec.CurrentAttemptID != "" {
		return rec.CurrentAttemptID
	}
	return ""
}

// RecordTributaryLifecycle 记录归一化执行器生命周期事件；自动拦截被取代旧 attempt_id 的迟到事件。
func (s *Service) RecordTributaryLifecycle(sessionID, tribID string, ev workflow.LifecycleEvent) bool {
	if s == nil || s.stateBus == nil {
		return false
	}
	currentAttempt := s.currentAuthoritativeAttemptID(sessionID, tribID)
	key := tributaryRuntimeKey(sessionID, tribID)
	s.stateBus.mu.Lock()
	st := s.stateBus.live[key]
	if currentAttempt == "" && st != nil {
		currentAttempt = st.attemptID
	}
	if workflow.IsStaleAttemptEvent(currentAttempt, ev.AttemptID) {
		s.stateBus.mu.Unlock()
		return false
	}
	if st == nil {
		st = &tributaryLiveState{}
		s.stateBus.live[key] = st
	}
	if ev.AttemptID != "" && ev.AttemptID != st.attemptID {
		st.attemptID = ev.AttemptID
		st.executorExited = false
		st.executorOutcome = ""
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = s.now()
	}
	st.lastLifecycle = cloneLifecycleEvent(&ev)
	switch ev.Kind {
	case workflow.LifecycleExited:
		st.executorExited = true
		st.executorOutcome = "exited"
	case workflow.LifecycleFailed:
		st.executorExited = true
		st.executorOutcome = "failed"
	case workflow.LifecycleCancelled:
		st.executorExited = true
		st.executorOutcome = "cancelled"
	}
	s.stateBus.mu.Unlock()

	ver := s.nextStateVersion(sessionID)
	s.broadcastStateDelta(workflow.StateDeltaEvent{
		SessionID:    sessionID,
		StateVersion: ver,
		Kind:         workflow.StateDeltaLifecycle,
		TributaryID:  tribID,
		AttemptID:    ev.AttemptID,
		Lifecycle:    cloneLifecycleEvent(&ev),
		Timestamp:    s.now(),
	})
	return true
}

func (s *Service) hasStateSubscribers(sessionID string) bool {
	if s == nil || s.stateBus == nil {
		return false
	}
	s.stateBus.mu.Lock()
	n := len(s.stateBus.subs[sessionID])
	s.stateBus.mu.Unlock()
	return n > 0
}

func (s *Service) publishSessionDelta(sessionID, tribID string, kind workflow.StateDeltaKind) {
	sid := strings.TrimSpace(sessionID)
	if s == nil || s.stateBus == nil || !validSessionID(sid) {
		return
	}
	ver := s.nextStateVersion(sid)
	if !s.hasStateSubscribers(sid) {
		return
	}
	ev := workflow.StateDeltaEvent{
		SessionID:    sid,
		StateVersion: ver,
		Kind:         kind,
		TributaryID:  strings.TrimSpace(tribID),
		Timestamp:    s.now(),
	}
	if snap, err := s.GetSessionSnapshot(context.Background(), sid); err == nil {
		ev.PendingActions = workflow.PendingActionsDelta(snap.PendingActions)
		for i := range snap.Tributaries {
			if snap.Tributaries[i].TributaryID == tribID {
				cp := snap.Tributaries[i]
				ev.Tributary = &cp
				ev.AttemptID = cp.AttemptID
				ev.CandidateSHA = cp.CandidateSHA
				break
			}
		}
	}
	ev.StateVersion = ver
	s.broadcastStateDelta(ev)
}

func (s *Service) liveSnapshot(sessionID, tribID string) (tributaryLiveState, bool) {
	if s == nil || s.stateBus == nil {
		return tributaryLiveState{}, false
	}
	key := tributaryRuntimeKey(sessionID, tribID)
	s.stateBus.mu.Lock()
	defer s.stateBus.mu.Unlock()
	st := s.stateBus.live[key]
	if st == nil {
		return tributaryLiveState{}, false
	}
	return tributaryLiveState{
		attemptID:       st.attemptID,
		executorExited:  st.executorExited,
		executorOutcome: st.executorOutcome,
		lastLifecycle:   cloneLifecycleEvent(st.lastLifecycle),
		verifying:       st.verifying,
	}, true
}
