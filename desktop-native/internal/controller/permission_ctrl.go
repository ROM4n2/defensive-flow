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

func (c *WorkbenchController) stopGlobalPermissionSubscription() {
	c.mu.Lock()
	stop := c.allPermStop
	c.allPermStop = nil
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func groupPermissionsBySession(list []workflow.PermissionPrompt) map[string][]workflow.PermissionPrompt {
	out := make(map[string][]workflow.PermissionPrompt)
	for _, p := range list {
		sid := strings.TrimSpace(p.SessionKey)
		if sid == "" {
			continue
		}
		out[sid] = append(out[sid], workflow.ClonePermissionPrompt(p))
	}
	return out
}

// StartGlobalPermissionSubscription 启动跨全部会话的 ACP 权限审批汇总订阅（幂等）。
func (c *WorkbenchController) StartGlobalPermissionSubscription() {
	if c.isClosed() {
		return
	}
	c.mu.Lock()
	if c.closed || c.allPermStop != nil {
		c.mu.Unlock()
		return
	}
	ch, unsub := c.svc.SubscribeAllPermissionPrompts()
	c.allPermStop = unsub
	c.wg.Add(1)
	c.mu.Unlock()

	if initial := c.svc.ListAllPendingPermissions(); len(initial) > 0 {
		grouped := groupPermissionsBySession(initial)
		c.post(func() {
			if c.cb.OnAllPermissionsUpdated != nil {
				c.cb.OnAllPermissionsUpdated(grouped)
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
				if c.isClosed() {
					return
				}
				grouped := groupPermissionsBySession(list)
				c.post(func() {
					if c.cb.OnAllPermissionsUpdated != nil {
						c.cb.OnAllPermissionsUpdated(grouped)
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
