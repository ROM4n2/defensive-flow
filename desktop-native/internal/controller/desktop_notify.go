package controller

import (
	"slices"
	"strings"
	"sync"
)

// NotifyKind 标识后台桌面原生通知的事件类别。
type NotifyKind string

const (
	NotifyPermission      NotifyKind = "permission"
	NotifyConfluence      NotifyKind = "confluence"
	NotifyInteractiveWait NotifyKind = "interactive_wait"
	NotifyTurnDone        NotifyKind = "turn_done"
	NotifyTurnError       NotifyKind = "turn_error"
)

// NotifyEvent 描述一条可供原生通知系统呈现与点击路由的事件。
type NotifyEvent struct {
	ID        string
	Kind      NotifyKind
	SessionID string
	LaneID    string
	TabID     string
	Title     string
	Subtitle  string
	Body      string
	Silent    bool
}

// NotificationCoordinator 实现对标 Alma ux31_approval_notify 的基线抑制、聚焦抑制与自动撤回逻辑。
type NotificationCoordinator struct {
	mu       sync.Mutex
	baseline map[string]bool
	active   map[string]bool
}

// NewNotificationCoordinator 创建空的桌面通知协调器。
func NewNotificationCoordinator() *NotificationCoordinator {
	return &NotificationCoordinator{
		baseline: make(map[string]bool),
		active:   make(map[string]bool),
	}
}

// MarkBaseline 将首次连接/加载时已存在的待处理 ID 记为静默基线，避免重连轰炸。
func (c *NotificationCoordinator) MarkBaseline(ids []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			c.baseline[id] = true
		}
	}
}

// ShouldNotify 判断当前事件是否应弹出 OS 通知；已展示、在基线中或用户正聚焦查看同一泳道时返回 false。
func (c *NotificationCoordinator) ShouldNotify(ev NotifyEvent, winFocused bool, activeSessionID, activeLane string) bool {
	id := strings.TrimSpace(ev.ID)
	if id == "" {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.baseline[id] || c.active[id] {
		return false
	}
	if winFocused && ev.SessionID != "" && ev.SessionID == activeSessionID {
		lane := ev.LaneID
		if lane == "" {
			lane = "main"
		}
		curLane := activeLane
		if curLane == "" {
			curLane = "main"
		}
		if lane == curLane {
			return false
		}
	}
	c.active[id] = true
	return true
}

// SettleActive 返回指定前缀下已不再存活（已处理/取消）的活跃通知 ID，并从内部表移除。
func (c *NotificationCoordinator) SettleActive(prefix string, liveIDs []string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var dismiss []string
	for id := range c.active {
		if prefix != "" && !strings.HasPrefix(id, prefix) {
			continue
		}
		if !slices.Contains(liveIDs, id) {
			dismiss = append(dismiss, id)
			delete(c.active, id)
		}
	}
	for id := range c.baseline {
		if prefix != "" && !strings.HasPrefix(id, prefix) {
			continue
		}
		if !slices.Contains(liveIDs, id) {
			delete(c.baseline, id)
		}
	}
	return dismiss
}

// Clear 移除单条通知的活跃/基线记录。
func (c *NotificationCoordinator) Clear(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.active, id)
	delete(c.baseline, id)
}

// ComputeTaskbar 根据全局运行态与窗口焦点状态返回任务栏进度模式与是否闪烁提醒。
func ComputeTaskbar(anyWorking, anyNeedsInput, winFocused bool) (state string, flash bool) {
	if anyNeedsInput {
		return "paused", !winFocused
	}
	if anyWorking {
		return "indeterminate", false
	}
	return "none", false
}
