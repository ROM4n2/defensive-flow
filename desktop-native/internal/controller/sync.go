package controller

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (c *WorkbenchController) post(fn func()) {
	if fn == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	postFn := c.cb.Post
	c.mu.Unlock()
	if postFn != nil {
		postFn(fn)
	}
}

func (c *WorkbenchController) emitErr(err *app.AppError) {
	if err == nil {
		return
	}
	norm := app.NormalizeAppError(err)
	c.post(func() {
		if c.cb.OnError != nil {
			c.cb.OnError(norm)
		}
	})
}

func (c *WorkbenchController) emitNotice(msg string) {
	c.post(func() {
		if c.cb.OnNotice != nil {
			c.cb.OnNotice(msg)
		}
	})
}

func (c *WorkbenchController) emitSessionUpdated(v app.SessionView) {
	if v.Session.ID == "" {
		return
	}
	c.post(func() {
		if c.cb.OnSessionUpdated != nil {
			c.cb.OnSessionUpdated(v)
		}
	})
}

func (c *WorkbenchController) emitTributaryUpdated(tv app.TributaryView) {
	if tv.Tributary.ID == "" {
		return
	}
	c.post(func() {
		if c.cb.OnTributaryUpdated != nil {
			c.cb.OnTributaryUpdated(tv)
		}
	})
}

// SeedSnapshot 写入指定会话的初始权威快照供后续增量调和比较。
func (c *WorkbenchController) SeedSnapshot(snap workflow.SessionSnapshot) {
	if snap.SessionID == "" {
		return
	}
	cp := workflow.CloneSnapshot(snap)
	c.mu.Lock()
	if !c.closed {
		c.snapshots[snap.SessionID] = cp
	}
	c.mu.Unlock()
}

// storeSnapshotIfNewer 单调写入快照（拒绝较旧 StateVersion 回滚）并返回当前最新副本。
func (c *WorkbenchController) storeSnapshotIfNewer(snap workflow.SessionSnapshot) workflow.SessionSnapshot {
	if snap.SessionID == "" {
		return workflow.SessionSnapshot{}
	}
	cp := workflow.CloneSnapshot(snap)
	c.mu.Lock()
	defer c.mu.Unlock()
	if cur, ok := c.snapshots[snap.SessionID]; ok && snap.StateVersion < cur.StateVersion {
		return workflow.CloneSnapshot(cur)
	}
	if !c.closed {
		c.snapshots[snap.SessionID] = cp
	}
	return workflow.CloneSnapshot(cp)
}

// LoadSessionSnapshot 只读拉取并单调缓存会话权威快照，同时确保订阅 state_version 增量流。
func (c *WorkbenchController) LoadSessionSnapshot(sessionID string) (workflow.SessionSnapshot, error) {
	sid := strings.TrimSpace(sessionID)
	c.ensureStateSubscription(sid)
	snap, err := c.svc.GetSessionSnapshot(c.ctx, sid)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return workflow.SessionSnapshot{}, ae
	}
	cp := c.storeSnapshotIfNewer(snap)
	c.post(func() {
		if c.cb.OnSnapshot != nil {
			c.cb.OnSnapshot(cp)
		}
	})
	return cp, nil
}

func (c *WorkbenchController) ensureStateSubscription(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if _, exists := c.stateSubs[sid]; exists {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	ch, unsub := c.svc.SubscribeStateEvents(sid)
	done := make(chan struct{})

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		unsub()
		return
	}
	if _, exists := c.stateSubs[sid]; exists {
		c.mu.Unlock()
		unsub()
		return
	}
	c.stateSubs[sid] = func() {
		unsub()
		close(done)
	}
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer c.wg.Done()
		for {
			select {
			case <-c.stopCh:
				return
			case <-done:
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				c.dispatchStateDelta(ev)
			}
		}
	}()
}

func (c *WorkbenchController) stopStateSubscription(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	c.mu.Lock()
	stop := c.stateSubs[sid]
	delete(c.stateSubs, sid)
	delete(c.snapshots, sid)
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (c *WorkbenchController) stopAllStateSubscriptions() []func() {
	c.mu.Lock()
	stops := make([]func(), 0, len(c.stateSubs))
	for id, fn := range c.stateSubs {
		stops = append(stops, fn)
		delete(c.stateSubs, id)
	}
	c.mu.Unlock()
	return stops
}

func (c *WorkbenchController) dispatchStateDelta(ev workflow.StateDeltaEvent) {
	sid := strings.TrimSpace(ev.SessionID)
	if sid == "" {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	cur, ok := c.snapshots[sid]
	if !ok || cur.SessionID == "" {
		c.mu.Unlock()
		c.triggerResync(sid)
		return
	}
	out := workflow.ApplyStateDelta(cur, ev)
	if out.Action == workflow.DeltaApply || out.StaleAttemptDropped {
		c.snapshots[sid] = workflow.CloneSnapshot(out.Snapshot)
	}
	snapCopy := workflow.CloneSnapshot(out.Snapshot)
	needsResync := out.NeedsResync
	shouldEmit := out.Action == workflow.DeltaApply || out.StaleAttemptDropped
	c.mu.Unlock()

	if shouldEmit {
		c.post(func() {
			if c.cb.OnSnapshot != nil {
				c.cb.OnSnapshot(snapCopy)
			}
		})
	}
	if needsResync {
		c.triggerResync(sid)
	}
}

func (c *WorkbenchController) triggerResync(sessionID string) {
	c.mu.Lock()
	if c.closed || c.resyncInFlight[sessionID] {
		c.mu.Unlock()
		return
	}
	c.resyncInFlight[sessionID] = true
	c.wg.Add(1)
	c.mu.Unlock()

	go func() {
		defer func() {
			c.mu.Lock()
			delete(c.resyncInFlight, sessionID)
			c.mu.Unlock()
			c.wg.Done()
		}()
		fresh, err := c.svc.GetSessionSnapshot(c.ctx, sessionID)
		if err != nil {
			if !c.isClosed() {
				c.emitErr(toAppError("evidence", err))
			}
			return
		}
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return
		}
		if cur, ok := c.snapshots[sessionID]; ok && fresh.StateVersion < cur.StateVersion {
			c.mu.Unlock()
			return
		}
		c.snapshots[sessionID] = workflow.CloneSnapshot(fresh)
		cp := workflow.CloneSnapshot(fresh)
		c.mu.Unlock()
		c.post(func() {
			if c.cb.OnSnapshot != nil {
				c.cb.OnSnapshot(cp)
			}
		})
	}()
}
