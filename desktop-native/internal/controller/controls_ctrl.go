package controller

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func controlsSubKey(sessionID, laneID string) string {
	lane := strings.TrimSpace(laneID)
	if lane == "" {
		lane = "main"
	}
	return strings.TrimSpace(sessionID) + ":" + lane
}

func (c *WorkbenchController) emitControls(sessionID, laneID string, snap workflow.SessionControlsSnapshot) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	if laneID == "" {
		laneID = "main"
	}
	cp := workflow.CloneSessionControls(snap)
	cp.LaneID = laneID
	c.post(func() {
		if c.cb.OnControlsUpdated != nil {
			c.cb.OnControlsUpdated(sessionID, laneID, cp)
		}
	})
}

func (c *WorkbenchController) stopControlsSubscription() {
	c.mu.Lock()
	stop := c.controlsStop
	c.controlsStop = nil
	c.controlsKey = ""
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (c *WorkbenchController) ensureControlsSubscription(sessionID, laneID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || c.isClosed() {
		return
	}
	lane := strings.TrimSpace(laneID)
	if lane == "" {
		lane = "main"
	}
	subKey := controlsSubKey(sid, lane)

	c.mu.Lock()
	if c.closed || c.controlsKey == subKey {
		c.mu.Unlock()
		return
	}
	prevStop := c.controlsStop
	ch, unsub := c.svc.SubscribeSessionControls(sid, lane)
	c.controlsKey = subKey
	c.controlsStop = unsub
	c.wg.Add(1)
	c.mu.Unlock()

	if prevStop != nil {
		prevStop()
	}
	go func() {
		defer c.wg.Done()
		defer unsub()
		for {
			select {
			case <-c.stopCh:
				return
			case snap, ok := <-ch:
				if !ok {
					return
				}
				c.mu.Lock()
				stillActive := c.controlsKey == subKey && !c.closed
				c.mu.Unlock()
				if !stillActive {
					return
				}
				c.emitControls(sid, lane, snap)
			}
		}
	}()
}

// WarmSessionControls 后台静默连接指定会话/泳道的 ACP 长连接并订阅原生控制更新。
func (c *WorkbenchController) WarmSessionControls(sessionID, laneID, profileOverride string) (workflow.SessionControlsSnapshot, error) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return workflow.SessionControlsSnapshot{}, nil
	}
	lane := strings.TrimSpace(laneID)
	if lane == "" {
		lane = "main"
	}
	c.ensureControlsSubscription(sid, lane)
	snap, err := c.svc.WarmSessionControls(c.ctx, sid, lane, profileOverride)
	if err != nil {
		return workflow.SessionControlsSnapshot{}, toAppError("executor", err)
	}
	c.emitControls(sid, lane, snap)
	return snap, nil
}

// SetSessionConfigOption 动态切换当前会话/泳道的 ACP 配置项（如 model / thought_level / mode）。
func (c *WorkbenchController) SetSessionConfigOption(sessionID, laneID, configID, value string) (workflow.SessionControlsSnapshot, error) {
	sid := strings.TrimSpace(sessionID)
	lane := strings.TrimSpace(laneID)
	if lane == "" {
		lane = "main"
	}
	snap, err := c.svc.SetSessionConfigOption(c.ctx, sid, lane, configID, value)
	if err != nil {
		ae := toAppError("executor", err)
		c.emitNotice(ae.Message)
		return snap, ae
	}
	c.emitControls(sid, lane, snap)
	return snap, nil
}

// SetSessionMode 动态切换当前会话/泳道的 ACP 模式。
func (c *WorkbenchController) SetSessionMode(sessionID, laneID, modeID string) (workflow.SessionControlsSnapshot, error) {
	sid := strings.TrimSpace(sessionID)
	lane := strings.TrimSpace(laneID)
	if lane == "" {
		lane = "main"
	}
	snap, err := c.svc.SetSessionMode(c.ctx, sid, lane, modeID)
	if err != nil {
		ae := toAppError("executor", err)
		c.emitNotice(ae.Message)
		return snap, ae
	}
	c.emitControls(sid, lane, snap)
	return snap, nil
}
