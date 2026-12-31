package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) attachSteerStashActions(acts *views.ComposerMediaActions) {
	acts.OnSteerPrompt = w.steerPrompt
	acts.OnStashDraft = w.stashDraft
	acts.OnTakeStashedDraft = w.takeStashedDraft
	acts.OnDeleteStashedDraft = w.deleteStashedDraft
}

func (w *runtimeWiring) laneHasActiveTool(laneKey string) bool {
	ls := w.st.Streams.Peek()[laneKey]
	for _, t := range ls.Tools {
		st := strings.ToLower(strings.TrimSpace(t.Status))
		if st == "" || st == "pending" || st == "running" || st == "in_progress" {
			return true
		}
	}
	return false
}

func (w *runtimeWiring) steerPrompt(laneKey, message, overrideProfile string, atts []workflow.PromptAttachment) {
	if laneKey == "" {
		return
	}
	id := fmt.Sprintf("q-%d", w.queueSeq.Add(1))
	q := w.st.Media.QueueForLanePeek(laneKey)
	next, ok := controller.EnqueueSteerPrompt(q, controller.QueuedPrompt{
		ID:              id,
		Text:            message,
		OverrideProfile: overrideProfile,
		Attachments:     atts,
	})
	if !ok {
		if len(q.Items) >= controller.MaxQueuedPerLane {
			w.st.StatusNotice.Set(fmt.Sprintf("待发送队列已满（最多 %d 条）", controller.MaxQueuedPerLane))
		}
		return
	}
	w.st.Media.SetQueueForLane(laneKey, next)

	sessionID, laneID := splitLaneKey(laneKey)
	hasTool := w.laneHasActiveTool(laneKey)
	hasPerm := w.targetSession() == sessionID && len(w.st.Controls.PendingPermissions.Peek()) > 0
	if !controller.CanSafeCancelForSteer(hasTool, hasPerm) {
		w.st.StatusNotice.Set("已置顶纠偏；当前存在活跃工具或待审批请求，将在本轮安全收尾后优先发出")
		return
	}
	w.steerBypassPause.Store(laneKey, true)
	w.st.StatusNotice.Set("正在安全中止当前输出并优先发送纠偏指令")
	w.runAsync(func() {
		if laneID == "main" {
			_ = w.ctrl.CancelSessionTurn(sessionID)
			return
		}
		_ = w.ctrl.CancelTributaryTurn(sessionID, laneID)
	})
}

func (w *runtimeWiring) consumeSteerBypass(laneKey string) bool {
	_, loaded := w.steerBypassPause.LoadAndDelete(laneKey)
	return loaded
}

func (w *runtimeWiring) stashDraft(laneKey string) {
	if laneKey == "" || w.st.Media == nil {
		return
	}
	_, laneID := splitLaneKey(laneKey)
	draftSig := w.st.DraftMain
	if laneID != "main" {
		draftSig = w.st.DraftTrib
	}
	text := draftSig.Peek()
	id := fmt.Sprintf("stash-%d", w.draftStashSeq.Add(1))
	next, ok := controller.PushDraftStash(w.st.Media.StashedForLanePeek(laneKey), controller.StashedDraft{
		ID:        id,
		Text:      text,
		CreatedAt: time.Now(),
	})
	if !ok {
		return
	}
	w.st.Media.SetStashedForLane(laneKey, next)
	draftSig.Set("")
	w.st.StatusNotice.Set("已暂存当前草稿（Alt+S 可随时恢复）")
}

func (w *runtimeWiring) takeStashedDraft(laneKey, itemID string) {
	if laneKey == "" || w.st.Media == nil {
		return
	}
	_, laneID := splitLaneKey(laneKey)
	draftSig := w.st.DraftMain
	if laneID != "main" {
		draftSig = w.st.DraftTrib
	}
	swapID := fmt.Sprintf("stash-%d", w.draftStashSeq.Add(1))
	next, restored, swapped, ok := controller.TakeDraftStash(w.st.Media.StashedForLanePeek(laneKey), itemID, draftSig.Peek(), swapID, time.Now())
	if !ok {
		return
	}
	w.st.Media.SetStashedForLane(laneKey, next)
	draftSig.Set(restored)
	if swapped {
		w.st.StatusNotice.Set("已恢复暂存草稿，原输入内容已互换存回暂存箱")
	}
}

func (w *runtimeWiring) deleteStashedDraft(laneKey, itemID string) {
	if laneKey == "" || w.st.Media == nil {
		return
	}
	next, ok := controller.DeleteDraftStash(w.st.Media.StashedForLanePeek(laneKey), itemID)
	if ok {
		w.st.Media.SetStashedForLane(laneKey, next)
	}
}
