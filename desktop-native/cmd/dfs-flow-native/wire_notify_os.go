package main

import (
	"sync"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/egoist/mygo"
)

// desktopNotifier 抽象 OS 原生通知与任务栏状态更新，便于无头测试与 --self-test 零副作用隔离。
type desktopNotifier interface {
	Show(ev controller.NotifyEvent, onClick func())
	Dismiss(id string)
	CloseAll()
	IsFocused() bool
	FocusWindow()
	SetTaskbar(state string, flash bool)
}

type mygoDesktopNotifier struct {
	win *mygo.Window

	mu     sync.Mutex
	active map[string]*mygo.Notification
}

func newMyGoDesktopNotifier(win *mygo.Window) *mygoDesktopNotifier {
	return &mygoDesktopNotifier{
		win:    win,
		active: make(map[string]*mygo.Notification),
	}
}

func (n *mygoDesktopNotifier) IsFocused() bool {
	if n == nil || n.win == nil || n.win.IsDestroyed() {
		return false
	}
	return n.win.IsFocused()
}

func (n *mygoDesktopNotifier) FocusWindow() {
	if n == nil || n.win == nil || n.win.IsDestroyed() {
		return
	}
	if n.win.IsMinimized() {
		n.win.Restore()
	}
	n.win.Show()
	n.win.Focus()
	n.win.FlashFrame(false)
}

func (n *mygoDesktopNotifier) SetTaskbar(state string, flash bool) {
	if n == nil || n.win == nil || n.win.IsDestroyed() {
		return
	}
	switch state {
	case "paused":
		n.win.SetProgressBar(mygo.ProgressBar{State: mygo.ProgressPaused, Value: 1})
	case "indeterminate":
		n.win.SetProgressBar(mygo.ProgressBar{State: mygo.ProgressIndeterminate})
	default:
		n.win.SetProgressBar(mygo.ProgressBar{State: mygo.ProgressNone})
	}
	n.win.FlashFrame(flash)
}

func (n *mygoDesktopNotifier) Show(ev controller.NotifyEvent, onClick func()) {
	if n == nil || ev.ID == "" {
		return
	}
	notif := mygo.NewNotification(mygo.NotificationOptions{
		ID:       ev.ID,
		Title:    ev.Title,
		Subtitle: ev.Subtitle,
		Body:     ev.Body,
		Silent:   ev.Silent,
		Group:    ev.SessionID,
	})
	if onClick != nil {
		notif.OnClick(onClick)
	}
	n.mu.Lock()
	if prev := n.active[ev.ID]; prev != nil {
		prev.Close()
	}
	n.active[ev.ID] = notif
	n.mu.Unlock()
	_ = notif.Show()
}

func (n *mygoDesktopNotifier) Dismiss(id string) {
	n.mu.Lock()
	notif := n.active[id]
	delete(n.active, id)
	n.mu.Unlock()
	if notif != nil {
		notif.Close()
	}
}

func (n *mygoDesktopNotifier) CloseAll() {
	n.mu.Lock()
	list := make([]*mygo.Notification, 0, len(n.active))
	for _, notif := range n.active {
		list = append(list, notif)
	}
	n.active = make(map[string]*mygo.Notification)
	n.mu.Unlock()
	for _, notif := range list {
		notif.Close()
	}
}
