package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) composerMediaActions() views.ComposerMediaActions {
	acts := views.ComposerMediaActions{
		OnEnqueuePrompt: func(laneKey, message, overrideProfile string, atts []workflow.PromptAttachment) {
			w.enqueuePrompt(laneKey, message, overrideProfile, atts)
		},
		OnRemoveQueued: func(laneKey, itemID string) {
			q := w.st.Media.QueueForLanePeek(laneKey)
			next, _, ok := controller.RemoveQueuedPrompt(q, itemID)
			if ok {
				w.st.Media.SetQueueForLane(laneKey, next)
			}
		},
		OnEditQueued: func(laneKey, itemID string) {
			w.editQueuedPrompt(laneKey, itemID)
		},
		OnMoveQueued: func(laneKey, itemID string, delta int) {
			q := w.st.Media.QueueForLanePeek(laneKey)
			if next, ok := controller.MoveQueuedPrompt(q, itemID, delta); ok {
				w.st.Media.SetQueueForLane(laneKey, next)
			}
		},
		OnReorderQueued: func(laneKey, srcID, dstID string) {
			q := w.st.Media.QueueForLanePeek(laneKey)
			if next, ok := controller.MoveQueuedPromptTo(q, srcID, dstID); ok {
				w.st.Media.SetQueueForLane(laneKey, next)
			}
		},
		OnSendQueuedNow: func(laneKey, itemID string) {
			w.sendQueuedNow(laneKey, itemID)
		},
		OnResumeQueue: func(laneKey string) {
			w.resumeLaneQueue(laneKey)
		},
		OnPasteClipboard: func(laneKey, pastedText string) bool {
			return w.handleClipboardPaste(laneKey, pastedText)
		},
		OnPickAttachments: func(laneKey string) {
			w.pickAttachmentFiles(laneKey)
		},
		OnRemoveAttachment: func(laneKey, attID string) {
			w.removeLaneAttachment(laneKey, attID)
		},
		OnRemoveSnippet: func(laneKey, snippetID string) {
			w.removeLaneSnippet(laneKey, snippetID)
		},
		OnExpandSnippetToDraft: func(laneKey, snippetID string) {
			w.expandLaneSnippetToDraft(laneKey, snippetID)
		},
		OnDropFiles: func(paths []string) {
			w.handleWindowFileDrop(paths)
		},
	}
	w.attachSteerStashActions(&acts)
	return acts
}

func splitLaneKey(laneKey string) (sessionID, laneID string) {
	sid, lane, ok := strings.Cut(laneKey, ":")
	if !ok {
		return laneKey, "main"
	}
	if lane == "" {
		lane = "main"
	}
	return sid, lane
}

func (w *runtimeWiring) currentLaneKey() string {
	cur := w.st.ActiveSession.Peek()
	if cur == nil {
		return ""
	}
	lane := w.st.ActiveLane.Peek()
	if lane == "" {
		lane = "main"
	}
	return cur.Session.ID + ":" + lane
}

func (w *runtimeWiring) enqueuePrompt(laneKey, message, overrideProfile string, atts []workflow.PromptAttachment) {
	if laneKey == "" {
		return
	}
	id := fmt.Sprintf("q-%d", w.queueSeq.Add(1))
	q := w.st.Media.QueueForLanePeek(laneKey)
	next, ok := controller.EnqueuePrompt(q, controller.QueuedPrompt{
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
	w.st.StatusNotice.Set("已加入待发送队列，本轮完成后自动发出")
}

func (w *runtimeWiring) editQueuedPrompt(laneKey, itemID string) {
	q := w.st.Media.QueueForLanePeek(laneKey)
	next, item, ok := controller.RemoveQueuedPrompt(q, itemID)
	if !ok {
		return
	}
	w.st.Media.SetQueueForLane(laneKey, next)
	_, laneID := splitLaneKey(laneKey)
	draftSig := w.st.DraftMain
	if laneID != "main" {
		draftSig = w.st.DraftTrib
	}
	prev := strings.TrimSpace(draftSig.Peek())
	if prev != "" && item.Text != "" {
		draftSig.Set(item.Text + "\n\n" + prev)
	} else if item.Text != "" {
		draftSig.Set(item.Text)
	}
	if len(item.Attachments) > 0 {
		existing := w.st.Media.AttachmentsForLanePeek(laneKey)
		merged := append(workflow.ClonePromptAttachments(item.Attachments), existing...)
		if len(merged) > workflow.MaxAttachmentsPerTurn {
			merged = merged[:workflow.MaxAttachmentsPerTurn]
			w.st.StatusNotice.Set(fmt.Sprintf("附件数量超出上限，已保留前 %d 个", workflow.MaxAttachmentsPerTurn))
		}
		w.st.Media.SetAttachmentsForLane(laneKey, merged)
	}
}

func (w *runtimeWiring) sendQueuedNow(laneKey, itemID string) {
	sessionID, laneID := splitLaneKey(laneKey)
	if sessionID == "" {
		return
	}
	if laneID == "main" {
		if w.st.MainSending.Peek()[sessionID] {
			w.st.StatusNotice.Set("当前主河道正在执行中，请等待本轮完成后再发送队列消息")
			return
		}
	} else if w.st.TribSending.Peek()[laneKey] {
		w.st.StatusNotice.Set("当前支流正在执行中，请等待本轮完成后再发送队列消息")
		return
	}
	if w.targetSession() == sessionID && len(w.st.Controls.PendingPermissions.Peek()) > 0 {
		w.st.StatusNotice.Set("存在待审批权限请求，请先处理审批后再发送队列消息")
		return
	}
	q := w.st.Media.QueueForLanePeek(laneKey)
	nextQ, item, ok := controller.RemoveQueuedPrompt(q, itemID)
	if !ok {
		return
	}
	w.st.Media.SetQueueForLane(laneKey, nextQ)
	if laneID == "main" {
		w.sendMainWithAttachmentsAsync(sessionID, item.Text, item.OverrideProfile, item.Attachments)
		return
	}
	w.sendTributaryWithAttachmentsAsync(sessionID, laneID, item.Text, item.Attachments)
}

func (w *runtimeWiring) resumeLaneQueue(laneKey string) {
	q := w.st.Media.QueueForLanePeek(laneKey)
	if len(q.Items) == 0 {
		return
	}
	resumed := controller.ResumeLaneQueue(q)
	w.st.Media.SetQueueForLane(laneKey, resumed)
	sessionID, laneID := splitLaneKey(laneKey)
	if laneID == "main" {
		if w.st.MainSending.Peek()[sessionID] {
			return
		}
	} else if w.st.TribSending.Peek()[laneKey] {
		return
	}
	w.drainLaneQueue(sessionID, laneID, true, "")
}

func (w *runtimeWiring) drainLaneQueue(sessionID, laneID string, turnSucceeded bool, pauseReason string) {
	if sessionID == "" {
		return
	}
	if laneID == "" {
		laneID = "main"
	}
	laneKey := sessionID + ":" + laneID
	q := w.st.Media.QueueForLanePeek(laneKey)
	if len(q.Items) == 0 {
		return
	}
	if !turnSucceeded && !w.consumeSteerBypass(laneKey) {
		if pauseReason == "" {
			pauseReason = "上一轮未完成，队列已暂停"
		}
		w.st.Media.SetQueueForLane(laneKey, controller.PauseLaneQueue(q, pauseReason))
		return
	}
	if w.targetSession() == sessionID && len(w.st.Controls.PendingPermissions.Peek()) > 0 {
		w.st.Media.SetQueueForLane(laneKey, controller.PauseLaneQueue(q, "存在待审批请求，队列已暂停"))
		return
	}
	nextQ, head, ok := controller.ShiftNextQueuedPrompt(q)
	if !ok {
		return
	}
	w.st.Media.SetQueueForLane(laneKey, nextQ)
	if laneID == "main" {
		w.sendMainWithAttachmentsAsync(sessionID, head.Text, head.OverrideProfile, head.Attachments)
		return
	}
	w.sendTributaryWithAttachmentsAsync(sessionID, laneID, head.Text, head.Attachments)
}

func (w *runtimeWiring) appendAttachmentsToLane(laneKey string, items []workflow.PromptAttachment) int {
	if laneKey == "" || len(items) == 0 {
		return 0
	}
	cur := w.st.Media.AttachmentsForLanePeek(laneKey)
	room := workflow.MaxAttachmentsPerTurn - len(cur)
	if room <= 0 {
		w.st.StatusNotice.Set(fmt.Sprintf("单轮最多附加 %d 个图片或文件", workflow.MaxAttachmentsPerTurn))
		return 0
	}
	if len(items) > room {
		items = items[:room]
		w.st.StatusNotice.Set(fmt.Sprintf("已达上限，仅添加了前 %d 个附件", room))
	}
	cur = append(cur, items...)
	w.st.Media.SetAttachmentsForLane(laneKey, cur)
	return len(items)
}

func (w *runtimeWiring) removeLaneAttachment(laneKey, attID string) {
	cur := w.st.Media.AttachmentsForLanePeek(laneKey)
	if len(cur) == 0 {
		return
	}
	next := make([]workflow.PromptAttachment, 0, len(cur))
	for _, a := range cur {
		if a.ID != attID {
			next = append(next, a)
		}
	}
	w.st.Media.SetAttachmentsForLane(laneKey, next)
}

func (w *runtimeWiring) handleClipboardPaste(laneKey, pastedText string) bool {
	if laneKey == "" {
		return false
	}
	if collapsed, isText := w.tryCollapseClipboardTextPaste(laneKey, pastedText); isText {
		return collapsed
	}
	if w.readClipboardImageFn != nil {
		if raw := w.readClipboardImageFn(); len(raw) > 0 {
			if w.pasteDedup != nil && w.pasteDedup.IsDuplicate(laneKey, raw) {
				return true
			}
			att, err := controller.BuildImageAttachmentFromBytes(int64(w.attSeq.Add(1)), raw, "")
			if err != nil {
				w.st.StatusNotice.Set("粘贴图片失败：" + err.Error())
				return true
			}
			w.appendAttachmentsToLane(laneKey, []workflow.PromptAttachment{att})
			return true
		}
	}
	if w.readClipboardFilesFn != nil {
		if paths, err := w.readClipboardFilesFn(); err == nil && len(paths) > 0 {
			w.attachPathsToLane(laneKey, paths)
			return true
		}
	}
	return false
}

func (w *runtimeWiring) handleWindowFileDrop(paths []string) {
	if len(paths) == 0 {
		return
	}
	var dirs, files []string
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			dirs = append(dirs, p)
		} else {
			files = append(files, p)
		}
	}
	if len(dirs) > 0 {
		w.handleDroppedProjectDirs(dirs)
	}
	if len(files) == 0 {
		return
	}
	laneKey := w.currentLaneKey()
	if laneKey == "" {
		w.st.StatusNotice.Set("请先打开一个会话再拖入图片或文件")
		return
	}
	w.attachPathsToLane(laneKey, files)
}

func (w *runtimeWiring) pickAttachmentFiles(laneKey string) {
	if laneKey == "" || w.pickAttachmentsFn == nil {
		return
	}
	w.runAsync(func() {
		paths, err := w.pickAttachmentsFn("选择图片或文件附件")
		if err != nil || len(paths) == 0 {
			return
		}
		w.post(func() { w.attachPathsToLane(laneKey, paths) })
	})
}

func (w *runtimeWiring) attachPathsToLane(laneKey string, paths []string) {
	var added []workflow.PromptAttachment
	var firstErr string
	for _, p := range paths {
		att, err := controller.BuildAttachmentFromPath(int64(w.attSeq.Add(1)), p)
		if err != nil {
			if firstErr == "" {
				firstErr = err.Error()
			}
			continue
		}
		added = append(added, att)
	}
	count := w.appendAttachmentsToLane(laneKey, added)
	if firstErr != "" {
		w.st.StatusNotice.Set("部分文件未附加：" + firstErr)
	} else if count > 0 {
		w.st.StatusNotice.Set(fmt.Sprintf("已附加 %d 个文件/图片", count))
	}
}
