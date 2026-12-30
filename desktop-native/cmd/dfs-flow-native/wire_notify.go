package main

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) emitDesktopNotification(ev controller.NotifyEvent) {
	if w.notifier == nil || w.notifyCoord == nil {
		return
	}
	focused := w.notifier.IsFocused()
	curSession := w.targetSession()
	curLane := w.st.ActiveLane.Peek()
	if !w.notifyCoord.ShouldNotify(ev, focused, curSession, curLane) {
		return
	}
	w.notifier.Show(ev, func() {
		w.post(func() {
			w.notifier.FocusWindow()
			w.navigateFromNotification(ev)
		})
	})
}

func (w *runtimeWiring) navigateFromNotification(ev controller.NotifyEvent) {
	if ev.Kind == controller.NotifyInteractiveWait && ev.TabID != "" {
		w.st.Terminal.ActiveTabID.Set(ev.TabID)
		w.st.Terminal.Collapsed.Set(false)
		return
	}
	if ev.SessionID != "" && w.targetSession() != ev.SessionID {
		if acts := w.actions(); acts.OnSelectSession != nil {
			acts.OnSelectSession(ev.SessionID)
		}
	}
	if ev.LaneID != "" {
		w.st.SwitchLane(ev.LaneID)
		if ev.LaneID != "main" {
			if acts := w.actions(); acts.OnSelectLane != nil {
				acts.OnSelectLane(ev.LaneID)
			}
		}
	}
}

func (w *runtimeWiring) notifyPermissionUpdates(sessionID string, prompts []workflow.PermissionPrompt) {
	if w.notifyCoord == nil || sessionID == "" {
		return
	}
	prefix := "perm:" + sessionID + ":"
	liveIDs := make([]string, 0, len(prompts))
	for _, p := range prompts {
		liveIDs = append(liveIDs, prefix+p.RequestID)
	}
	// 首次观测到某会话的审批列表仅建立静默基线，避免重连重放旧卡片。
	w.notifyMu.Lock()
	seen := w.permBaselineSeen[sessionID]
	if !seen {
		if w.permBaselineSeen == nil {
			w.permBaselineSeen = make(map[string]bool)
		}
		w.permBaselineSeen[sessionID] = true
	}
	w.notifyMu.Unlock()
	if !seen {
		w.notifyCoord.MarkBaseline(liveIDs)
		w.refreshTaskbarIndicator()
		return
	}
	for _, id := range w.notifyCoord.SettleActive(prefix, liveIDs) {
		if w.notifier != nil {
			w.notifier.Dismiss(id)
		}
	}
	for _, p := range prompts {
		title := p.Title
		if title == "" {
			title = "Agent 请求执行权限"
		}
		lane := p.LaneID
		if lane == "" {
			lane = "main"
		}
		w.emitDesktopNotification(controller.NotifyEvent{
			ID:        prefix + p.RequestID,
			Kind:      controller.NotifyPermission,
			SessionID: sessionID,
			LaneID:    lane,
			Title:     "需要权限审批",
			Subtitle:  title,
			Body:      "点击返回 dfs-flow 审批或拒绝该请求",
		})
	}
	w.refreshTaskbarIndicator()
}

func (w *runtimeWiring) notifyTributaryUpdate(tv app.TributaryView) {
	if w.notifyCoord == nil {
		return
	}
	tr := tv.Tributary
	key := tr.SessionID + ":" + tr.ID
	sig := tr.Status + "|" + tr.ConfluenceTier
	w.notifyMu.Lock()
	prev := w.lastTribNotifySig[key]
	if w.lastTribNotifySig == nil {
		w.lastTribNotifySig = make(map[string]string)
	}
	w.lastTribNotifySig[key] = sig
	w.notifyMu.Unlock()
	if prev == sig {
		return
	}
	switch {
	case tr.ConfluenceTier == "L2" || tr.Status == "needs_attention" || tr.Status == "error":
		w.emitDesktopNotification(controller.NotifyEvent{
			ID:        "trib:" + key + ":" + sig,
			Kind:      controller.NotifyConfluence,
			SessionID: tr.SessionID,
			LaneID:    tr.ID,
			Title:     "支流需要关注：" + tr.Title,
			Subtitle:  fmt.Sprintf("%s · %s", tr.ConfluenceTier, tr.Status),
			Body:      "点击查看支流详情与汇流建议",
		})
	case tr.Status == "completed" && prev != "":
		w.emitDesktopNotification(controller.NotifyEvent{
			ID:        "trib:" + key + ":done",
			Kind:      controller.NotifyTurnDone,
			SessionID: tr.SessionID,
			LaneID:    tr.ID,
			Title:     "支流已完成：" + tr.Title,
			Body:      "点击查看 Diff 与验收结果",
			Silent:    true,
		})
	}
	w.refreshTaskbarIndicator()
}

func (w *runtimeWiring) notifyInteractiveAwaitingHuman(termID string, snap workflow.InteractiveTerminalSnapshot) {
	if w.notifyCoord == nil || termID == "" {
		return
	}
	id := "iterm:" + termID
	if snap.Phase != workflow.InteractivePhaseAwaitingHuman {
		for _, d := range w.notifyCoord.SettleActive(id, nil) {
			if w.notifier != nil {
				w.notifier.Dismiss(d)
			}
		}
		w.refreshTaskbarIndicator()
		return
	}
	title := snap.TaskTitle
	if title == "" {
		title = termID
	}
	body := snap.WaitReason
	if body == "" {
		body = "交互终端等待人工按键或确认，点击接管键盘"
	}
	w.emitDesktopNotification(controller.NotifyEvent{
		ID:     id,
		Kind:   controller.NotifyInteractiveWait,
		TabID:  "interactive:" + termID,
		Title:  "交互终端等待接管：" + title,
		Body:   body,
		Silent: false,
	})
	w.refreshTaskbarIndicator()
}

func (w *runtimeWiring) notifyTurnFinished(sessionID, laneID string, failed bool, errText string) {
	if w.notifyCoord == nil {
		return
	}
	kind := controller.NotifyTurnDone
	title := "本轮回复已完成"
	body := "点击返回会话查看结果"
	silent := true
	if failed {
		kind = controller.NotifyTurnError
		title = "本轮执行未完成"
		body = errText
		if body == "" {
			body = "请返回会话查看错误或继续发送队列"
		}
		silent = false
	}
	w.emitDesktopNotification(controller.NotifyEvent{
		ID:        fmt.Sprintf("turn:%s:%s:%d", sessionID, laneID, w.notifyTurnSeq.Add(1)),
		Kind:      kind,
		SessionID: sessionID,
		LaneID:    laneID,
		Title:     title,
		Body:      body,
		Silent:    silent,
	})
	w.refreshTaskbarIndicator()
}

func (w *runtimeWiring) refreshTaskbarIndicator() {
	if w.notifier == nil {
		return
	}
	anyNeedsInput := len(w.st.Controls.PendingPermissions.Peek()) > 0
	if !anyNeedsInput {
		for _, t := range w.st.Terminal.Tabs.Peek() {
			if t.Interactive != nil && t.Interactive.Phase == workflow.InteractivePhaseAwaitingHuman {
				anyNeedsInput = true
				break
			}
		}
	}
	if !anyNeedsInput {
		if sv := w.st.ActiveSession.Peek(); sv != nil {
			for _, tr := range sv.Tributaries {
				if tr.ConfluenceTier == "L2" || tr.Status == "needs_attention" || tr.Status == "error" {
					anyNeedsInput = true
					break
				}
			}
		}
	}
	anyWorking := false
	for _, v := range w.st.MainSending.Peek() {
		if v {
			anyWorking = true
			break
		}
	}
	if !anyWorking {
		for _, v := range w.st.TribSending.Peek() {
			if v {
				anyWorking = true
				break
			}
		}
	}
	st, flash := controller.ComputeTaskbar(anyWorking, anyNeedsInput, w.notifier.IsFocused())
	w.notifier.SetTaskbar(st, flash)
}
