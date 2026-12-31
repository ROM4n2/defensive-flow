package controller

import (
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// MaxQueuedPerLane 限制单个泳道排队追问的最大条数。
const MaxQueuedPerLane = 8

const (
	// QueueModeNormal 表示常规尾插追问，等待当前轮次自然结束。
	QueueModeNormal = ""
	// QueueModeSteer 表示高优先级纠偏消息，仅在安全边界允许中止时抢占队头。
	QueueModeSteer = "steer"
)

// QueuedPrompt 描述忙碌期暂存等待本轮结束后自动发出的追问条目。
type QueuedPrompt struct {
	ID              string
	Text            string
	Mode            string
	OverrideProfile string
	Attachments     []workflow.PromptAttachment
}

// CanSafeCancelForSteer 校验 #27 安全边界：存在活跃工具调用或待审批权限请求时禁止中止当前轮次。
func CanSafeCancelForSteer(hasActiveTool, hasPendingPerm bool) bool {
	return !hasActiveTool && !hasPendingPerm
}

// EnqueueSteerPrompt 将纠偏消息插入队头（优先于常规排队条目），受 MaxQueuedPerLane 上限保护。
func EnqueueSteerPrompt(q LaneQueueState, item QueuedPrompt) (LaneQueueState, bool) {
	item.Text = strings.TrimSpace(item.Text)
	if item.Text == "" && len(item.Attachments) == 0 {
		return q, false
	}
	if len(q.Items) >= MaxQueuedPerLane {
		return q, false
	}
	next := CloneLaneQueue(q)
	item.Mode = QueueModeSteer
	item.Attachments = workflow.ClonePromptAttachments(item.Attachments)
	next.Items = slices.Insert(next.Items, 0, item)
	return next, true
}

// LaneQueueState 保存单个泳道的排队列表及暂停状态。
type LaneQueueState struct {
	Items       []QueuedPrompt
	Paused      bool
	PauseReason string
}

// CloneLaneQueue 返回泳道队列状态的深拷贝（含附件字节）。
func CloneLaneQueue(in LaneQueueState) LaneQueueState {
	out := LaneQueueState{
		Paused:      in.Paused,
		PauseReason: in.PauseReason,
	}
	if len(in.Items) > 0 {
		out.Items = make([]QueuedPrompt, len(in.Items))
		for i, it := range in.Items {
			cp := it
			cp.Attachments = workflow.ClonePromptAttachments(it.Attachments)
			out.Items[i] = cp
		}
	}
	return out
}

// EnqueuePrompt 将新条目追加到泳道队列末尾；超限或内容为空时拒绝。
func EnqueuePrompt(q LaneQueueState, item QueuedPrompt) (LaneQueueState, bool) {
	item.Text = strings.TrimSpace(item.Text)
	if item.Text == "" && len(item.Attachments) == 0 {
		return q, false
	}
	if len(q.Items) >= MaxQueuedPerLane {
		return q, false
	}
	next := CloneLaneQueue(q)
	item.Attachments = workflow.ClonePromptAttachments(item.Attachments)
	next.Items = append(next.Items, item)
	return next, true
}

// RemoveQueuedPrompt 删除指定 ID 的排队条目；队列清空时自动解除暂停态。
func RemoveQueuedPrompt(q LaneQueueState, id string) (LaneQueueState, QueuedPrompt, bool) {
	idx := slices.IndexFunc(q.Items, func(it QueuedPrompt) bool { return it.ID == id })
	if idx < 0 {
		return q, QueuedPrompt{}, false
	}
	next := CloneLaneQueue(q)
	removed := next.Items[idx]
	next.Items = slices.Delete(next.Items, idx, idx+1)
	if len(next.Items) == 0 {
		next.Paused = false
		next.PauseReason = ""
	}
	return next, removed, true
}

// ShiftNextQueuedPrompt 在未暂停且队头存在时弹出下一条待发消息。
func ShiftNextQueuedPrompt(q LaneQueueState) (LaneQueueState, QueuedPrompt, bool) {
	if q.Paused || len(q.Items) == 0 {
		return q, QueuedPrompt{}, false
	}
	next := CloneLaneQueue(q)
	head := next.Items[0]
	next.Items = slices.Delete(next.Items, 0, 1)
	if len(next.Items) == 0 {
		next.Paused = false
		next.PauseReason = ""
	}
	return next, head, true
}

// PauseLaneQueue 在错误、取消或待审批时暂停自动出队，避免误发覆盖现场。
func PauseLaneQueue(q LaneQueueState, reason string) LaneQueueState {
	if len(q.Items) == 0 {
		return q
	}
	next := CloneLaneQueue(q)
	next.Paused = true
	next.PauseReason = strings.TrimSpace(reason)
	return next
}

// ResumeLaneQueue 清除暂停标记，允许继续出队。
func ResumeLaneQueue(q LaneQueueState) LaneQueueState {
	next := CloneLaneQueue(q)
	next.Paused = false
	next.PauseReason = ""
	return next
}

// MoveQueuedPrompt 按相对偏移量交换排队条目顺序（如 delta=-1 上移，+1 下移）。
func MoveQueuedPrompt(q LaneQueueState, id string, delta int) (LaneQueueState, bool) {
	if delta == 0 || len(q.Items) < 2 {
		return q, false
	}
	idx := slices.IndexFunc(q.Items, func(it QueuedPrompt) bool { return it.ID == id })
	if idx < 0 {
		return q, false
	}
	target := idx + delta
	if target < 0 || target >= len(q.Items) {
		return q, false
	}
	next := CloneLaneQueue(q)
	next.Items[idx], next.Items[target] = next.Items[target], next.Items[idx]
	return next, true
}

// MoveQueuedPromptTo 将 srcID 条目移动到 dstID 当前所在索引位置（供原生拖拽排序复用）。
func MoveQueuedPromptTo(q LaneQueueState, srcID, dstID string) (LaneQueueState, bool) {
	if srcID == "" || dstID == "" || srcID == dstID || len(q.Items) < 2 {
		return q, false
	}
	srcIdx := slices.IndexFunc(q.Items, func(it QueuedPrompt) bool { return it.ID == srcID })
	dstIdx := slices.IndexFunc(q.Items, func(it QueuedPrompt) bool { return it.ID == dstID })
	if srcIdx < 0 || dstIdx < 0 || srcIdx == dstIdx {
		return q, false
	}
	next := CloneLaneQueue(q)
	item := next.Items[srcIdx]
	next.Items = slices.Delete(next.Items, srcIdx, srcIdx+1)
	next.Items = slices.Insert(next.Items, dstIdx, item)
	return next, true
}
