package controller

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (c *WorkbenchController) stopPermissionSubscription() {
	c.mu.Lock()
	stop := c.permStop
	c.permStop = nil
	c.permSessionID = ""
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// EnsurePermissionSubscription 确保订阅指定会话的 ACP 交互式权限审批请求。
func (c *WorkbenchController) EnsurePermissionSubscription(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || c.isClosed() {
		return
	}
	c.mu.Lock()
	if c.closed || c.permSessionID == sid {
		c.mu.Unlock()
		return
	}
	prevStop := c.permStop
	ch, unsub := c.svc.SubscribePermissionPrompts(sid)
	c.permSessionID = sid
	c.permStop = unsub
	c.wg.Add(1)
	c.mu.Unlock()

	if prevStop != nil {
		prevStop()
	}
	if initial := c.svc.ListPendingPermissions(sid); len(initial) > 0 {
		cp := workflow.ClonePermissionPrompts(initial)
		c.post(func() {
			if c.cb.OnPermissionsUpdated != nil {
				c.cb.OnPermissionsUpdated(sid, cp)
			}
		})
	}
	go func() {
		defer c.wg.Done()
		defer unsub()
		for {
			select {
			case <-c.stopCh:
				return
			case list, ok := <-ch:
				if !ok {
					return
				}
				c.mu.Lock()
				stillActive := c.permSessionID == sid && !c.closed
				c.mu.Unlock()
				if !stillActive {
					return
				}
				cp := workflow.ClonePermissionPrompts(list)
				c.post(func() {
					if c.cb.OnPermissionsUpdated != nil {
						c.cb.OnPermissionsUpdated(sid, cp)
					}
				})
			}
		}
	}()
}

// RespondPermission 提交用户对指定 ACP 权限审批请求的决定（允许/拒绝/取消）。
func (c *WorkbenchController) RespondPermission(reqID, optionID string, cancelled bool) error {
	if err := c.svc.RespondPermission(reqID, optionID, cancelled); err != nil {
		ae := toAppError("executor", err)
		c.emitNotice(ae.Message)
		return ae
	}
	return nil
}
