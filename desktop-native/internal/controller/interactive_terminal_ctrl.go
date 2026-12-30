package controller

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// StartInteractiveCommand 在指定目录以受控 ConPTY 方式启动可人工接管的交互命令。
func (c *WorkbenchController) StartInteractiveCommand(req app.StartInteractiveCommandRequest) (workflow.InteractiveTerminalSnapshot, error) {
	snap, err := c.svc.StartInteractiveCommand(c.ctx, req)
	if err != nil {
		ae := toAppError("env", err)
		c.emitErr(ae)
		return snap, ae
	}
	return snap, nil
}

// ListInteractiveTerminals 返回当前托管的受控交互终端列表。
func (c *WorkbenchController) ListInteractiveTerminals() []workflow.InteractiveTerminalSnapshot {
	return c.svc.ListInteractiveTerminals()
}

// InspectInteractiveTerminal 返回指定受控交互终端的状态快照。
func (c *WorkbenchController) InspectInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error) {
	return c.svc.InspectInteractiveTerminal(id)
}

// TakeOverInteractiveTerminal 将键盘输入归属切换为人工。
func (c *WorkbenchController) TakeOverInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error) {
	snap, err := c.svc.TakeOverInteractiveTerminal(id)
	if err != nil {
		ae := toAppError("env", err)
		c.emitErr(ae)
		return snap, ae
	}
	return snap, nil
}

// HandBackInteractiveTerminal 将键盘输入归属交回 Agent。
func (c *WorkbenchController) HandBackInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error) {
	snap, err := c.svc.HandBackInteractiveTerminal(id)
	if err != nil {
		ae := toAppError("env", err)
		c.emitErr(ae)
		return snap, ae
	}
	return snap, nil
}

// CancelInteractiveTerminal 显式取消并回收受控交互终端进程树。
func (c *WorkbenchController) CancelInteractiveTerminal(id string) (workflow.InteractiveTerminalSnapshot, error) {
	snap, err := c.svc.CancelInteractiveTerminal(id)
	if err != nil {
		ae := toAppError("env", err)
		c.emitErr(ae)
		return snap, ae
	}
	return snap, nil
}

// AttachInteractiveViewer 获取仅解绑不杀进程的受控视图连接。
func (c *WorkbenchController) AttachInteractiveViewer(id string) (app.InteractiveViewerConn, workflow.InteractiveTerminalSnapshot, error) {
	return c.svc.AttachInteractiveViewer(id)
}

// SubscribeInteractiveTerminal 订阅受控交互终端状态变更。
func (c *WorkbenchController) SubscribeInteractiveTerminal(id string) (<-chan workflow.InteractiveTerminalSnapshot, func(), error) {
	return c.svc.SubscribeInteractiveTerminal(id)
}
