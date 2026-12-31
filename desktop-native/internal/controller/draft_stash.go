package controller

import (
	"slices"
	"strings"
	"time"
)

// MaxDraftStashPerLane 限制每个泳道暂存草稿栈的最大容量。
const MaxDraftStashPerLane = 12

// StashedDraft 描述用户通过 Alt+S 或暂存菜单临时保存的一条输入草稿。
type StashedDraft struct {
	ID        string
	Text      string
	CreatedAt time.Time
}

// PushDraftStash 将非空草稿压入暂存栈顶；超出容量时淘汰最旧条目。
func PushDraftStash(list []StashedDraft, item StashedDraft) ([]StashedDraft, bool) {
	item.Text = strings.TrimSpace(item.Text)
	if item.Text == "" {
		return list, false
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now()
	}
	next := make([]StashedDraft, 0, min(len(list)+1, MaxDraftStashPerLane))
	next = append(next, item)
	for _, old := range list {
		if len(next) >= MaxDraftStashPerLane {
			break
		}
		next = append(next, old)
	}
	return next, true
}

// TakeDraftStash 取出指定暂存草稿；若当前输入框有非空内容则原子互换回原位置，避免丢失。
func TakeDraftStash(list []StashedDraft, id, currentDraft string, swapID string, now time.Time) (next []StashedDraft, restored string, swapped bool, ok bool) {
	idx := slices.IndexFunc(list, func(d StashedDraft) bool { return d.ID == id })
	if idx < 0 {
		return list, "", false, false
	}
	restored = list[idx].Text
	next = slices.Clone(list)
	next = slices.Delete(next, idx, idx+1)
	if cur := strings.TrimSpace(currentDraft); cur != "" {
		if now.IsZero() {
			now = time.Now()
		}
		if swapID == "" {
			swapID = id
		}
		next, _ = PushDraftStash(next, StashedDraft{ID: swapID, Text: cur, CreatedAt: now})
		swapped = true
	}
	return next, restored, swapped, true
}

// DeleteDraftStash 删除指定 ID 的暂存草稿。
func DeleteDraftStash(list []StashedDraft, id string) ([]StashedDraft, bool) {
	idx := slices.IndexFunc(list, func(d StashedDraft) bool { return d.ID == id })
	if idx < 0 {
		return list, false
	}
	next := slices.Clone(list)
	return slices.Delete(next, idx, idx+1), true
}
