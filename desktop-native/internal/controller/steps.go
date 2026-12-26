package controller

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type activeStep struct {
	curKey    string
	finished  bool
	cancel    context.CancelCauseFunc
	done      chan struct{}
	closeOnce sync.Once
}

func (a *activeStep) finish() {
	a.closeOnce.Do(func() {
		close(a.done)
	})
}

// StepTracker 按会话与泳道键维护运行中步骤的取消句柄，支持单飞防重入、
// StartTributary 临时键原子重键及关闭前 CancelAllAndWait 回收。
type StepTracker struct {
	parent context.Context
	mu     sync.Mutex
	active map[string]*activeStep
	seq    atomic.Uint64
}

// NewStepTracker 创建一个以 context.Background() 为父上下文的步骤跟踪器。
func NewStepTracker() *StepTracker {
	return NewStepTrackerWithContext(context.Background())
}

// NewStepTrackerWithContext 创建一个派生自 parent 的步骤跟踪器；
// parent 取消后不再接收新步骤，并联动取消所有已登记子步骤。
func NewStepTrackerWithContext(parent context.Context) *StepTracker {
	if parent == nil {
		parent = context.Background()
	}
	return &StepTracker{
		parent: parent,
		active: make(map[string]*activeStep),
	}
}

// MainKey 返回会话主河道步骤键。
func MainKey(sessionID string) string {
	return "session:" + strings.TrimSpace(sessionID) + ":main"
}

// TributaryKey 返回指定支流步骤键。
func TributaryKey(sessionID, tribID string) string {
	return "session:" + strings.TrimSpace(sessionID) + ":trib:" + strings.TrimSpace(tribID)
}

// Start 为固定键单飞登记一个活动步骤；若父上下文已取消或该键忙则返回 ok=false。
func (t *StepTracker) Start(key string) (context.Context, context.CancelCauseFunc, func(), bool) {
	ctx, cancel := context.WithCancelCause(t.parent)
	entry := &activeStep{curKey: key, cancel: cancel, done: make(chan struct{})}
	t.mu.Lock()
	if t.parent.Err() != nil {
		t.mu.Unlock()
		cancel(t.parent.Err())
		return nil, nil, nil, false
	}
	if _, busy := t.active[key]; busy {
		t.mu.Unlock()
		cancel(nil)
		return nil, nil, nil, false
	}
	t.active[key] = entry
	t.mu.Unlock()

	done := func() {
		cancel(nil)
		t.mu.Lock()
		if !entry.finished {
			entry.finished = true
			if t.active[entry.curKey] == entry {
				delete(t.active, entry.curKey)
			}
		}
		t.mu.Unlock()
		entry.finish()
	}
	return ctx, cancel, done, true
}

// StartLaunch 先以临时键登记支流启动步骤，待 OnStarted 获知 tribID 后原子重键为 TributaryKey。
// 若父上下文已取消则返回 ok=false。
func (t *StepTracker) StartLaunch(sessionID string) (context.Context, context.CancelCauseFunc, func(string), func(), string, bool) {
	sid := strings.TrimSpace(sessionID)
	id := t.seq.Add(1)
	activeKey := fmt.Sprintf("session:%s:trib_launch:%d", sid, id)
	ctx, cancel := context.WithCancelCause(t.parent)
	entry := &activeStep{curKey: activeKey, cancel: cancel, done: make(chan struct{})}

	t.mu.Lock()
	if t.parent.Err() != nil {
		t.mu.Unlock()
		cancel(t.parent.Err())
		return nil, nil, nil, nil, "", false
	}
	t.active[activeKey] = entry
	t.mu.Unlock()

	rekey := func(tribID string) {
		tid := strings.TrimSpace(tribID)
		if tid == "" {
			return
		}
		nextKey := TributaryKey(sid, tid)
		t.mu.Lock()
		if entry.finished {
			t.mu.Unlock()
			return
		}
		oldKey := entry.curKey
		if t.active[oldKey] == entry {
			delete(t.active, oldKey)
		}
		entry.curKey = nextKey
		t.active[nextKey] = entry
		t.mu.Unlock()
	}

	done := func() {
		cancel(nil)
		t.mu.Lock()
		if !entry.finished {
			entry.finished = true
			if t.active[entry.curKey] == entry {
				delete(t.active, entry.curKey)
			}
		}
		t.mu.Unlock()
		entry.finish()
	}
	return ctx, cancel, rekey, done, activeKey, true
}

// HasActiveSteps 返回当前是否存在正在执行的步骤。
func (t *StepTracker) HasActiveSteps() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.active) > 0
}

// Cancel 取消指定键对应的活动步骤，若存在返回 true。
func (t *StepTracker) Cancel(key string) bool {
	t.mu.Lock()
	entry := t.active[key]
	t.mu.Unlock()
	if entry == nil {
		return false
	}
	entry.cancel(context.Canceled)
	return true
}

// CancelByPrefix 取消所有键以 prefix 开头的活动步骤并返回取消数量。
func (t *StepTracker) CancelByPrefix(prefix string) int {
	t.mu.Lock()
	var targets []*activeStep
	for key, entry := range t.active {
		if strings.HasPrefix(key, prefix) {
			targets = append(targets, entry)
		}
	}
	t.mu.Unlock()
	for _, entry := range targets {
		entry.cancel(context.Canceled)
	}
	return len(targets)
}

// CancelAll 非阻塞取消所有当前活动步骤。
func (t *StepTracker) CancelAll() {
	t.mu.Lock()
	entries := make([]*activeStep, 0, len(t.active))
	for _, entry := range t.active {
		entries = append(entries, entry)
	}
	t.mu.Unlock()
	for _, entry := range entries {
		entry.cancel(context.Canceled)
	}
}

// CancelAllAndWait 取消所有活动步骤并在超时内等待它们结束。
func (t *StepTracker) CancelAllAndWait(timeout time.Duration) bool {
	t.mu.Lock()
	entries := make([]*activeStep, 0, len(t.active))
	for _, entry := range t.active {
		entries = append(entries, entry)
	}
	t.mu.Unlock()

	for _, entry := range entries {
		entry.cancel(context.Canceled)
	}
	if len(entries) == 0 {
		return true
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for _, entry := range entries {
		select {
		case <-entry.done:
		case <-timer.C:
			return false
		}
	}
	return true
}
