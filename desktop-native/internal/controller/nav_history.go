package controller

import (
	"slices"
	"strings"
	"sync"
)

const maxNavHistoryEntries = 64

// NavEntry 描述一次会话与泳道导航历史记录。
type NavEntry struct {
	SessionID string
	LaneID    string
}

func normalizeNavEntry(sessionID, laneID string) NavEntry {
	sid := strings.TrimSpace(sessionID)
	lane := strings.TrimSpace(laneID)
	if lane == "" {
		lane = "main"
	}
	return NavEntry{SessionID: sid, LaneID: lane}
}

// NavHistory 维护线程安全的会话/泳道后退前进栈与 Ctrl+Tab MRU 顺序（零 MyGo UI 依赖）。
type NavHistory struct {
	mu      sync.Mutex
	entries []NavEntry
	cursor  int
	mru     []string
}

// NewNavHistory 创建空的导航历史记录器。
func NewNavHistory() *NavHistory {
	return &NavHistory{cursor: -1}
}

// Visit 记录一次新的会话/泳道访问，截断前进栈并更新 MRU 列表。
func (h *NavHistory) Visit(sessionID, laneID string) {
	ent := normalizeNavEntry(sessionID, laneID)
	if ent.SessionID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.touchMRULocked(ent.SessionID)
	if h.cursor >= 0 && h.cursor < len(h.entries) && h.entries[h.cursor] == ent {
		return
	}
	if h.cursor < len(h.entries)-1 {
		h.entries = append([]NavEntry(nil), h.entries[:h.cursor+1]...)
	}
	h.entries = append(h.entries, ent)
	if len(h.entries) > maxNavHistoryEntries {
		drop := len(h.entries) - maxNavHistoryEntries
		h.entries = append([]NavEntry(nil), h.entries[drop:]...)
	}
	h.cursor = len(h.entries) - 1
}

// Back 后退一步并返回目标记录；无法后退时返回 false。
func (h *NavHistory) Back() (NavEntry, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cursor <= 0 || len(h.entries) == 0 {
		return NavEntry{}, false
	}
	h.cursor--
	ent := h.entries[h.cursor]
	h.touchMRULocked(ent.SessionID)
	return ent, true
}

// Forward 前进一步并返回目标记录；无法前进时返回 false。
func (h *NavHistory) Forward() (NavEntry, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cursor < 0 || h.cursor >= len(h.entries)-1 {
		return NavEntry{}, false
	}
	h.cursor++
	ent := h.entries[h.cursor]
	h.touchMRULocked(ent.SessionID)
	return ent, true
}

// CanBack 返回当前是否可以后退。
func (h *NavHistory) CanBack() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cursor > 0 && len(h.entries) > 0
}

// CanForward 返回当前是否可以前进。
func (h *NavHistory) CanForward() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cursor >= 0 && h.cursor < len(h.entries)-1
}

// CycleSession 按 MRU 优先顺序循环切换会话（delta=+1 下一条，-1 上一条）。
func (h *NavHistory) CycleSession(availableIDs []string, currentID string, delta int) (string, bool) {
	seen := make(map[string]bool, len(availableIDs))
	valid := make([]string, 0, len(availableIDs))
	for _, id := range availableIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		valid = append(valid, id)
	}
	if len(valid) == 0 {
		return "", false
	}
	if len(valid) == 1 {
		if strings.TrimSpace(currentID) == "" {
			return valid[0], true
		}
		return "", false
	}

	h.mu.Lock()
	mruCopy := slices.Clone(h.mru)
	h.mu.Unlock()

	ordered := make([]string, 0, len(valid))
	added := make(map[string]bool, len(valid))
	for _, id := range mruCopy {
		if seen[id] && !added[id] {
			added[id] = true
			ordered = append(ordered, id)
		}
	}
	for _, id := range valid {
		if !added[id] {
			added[id] = true
			ordered = append(ordered, id)
		}
	}

	step := delta
	if step == 0 {
		step = 1
	}
	cur := strings.TrimSpace(currentID)
	idx := slices.Index(ordered, cur)
	if idx < 0 {
		if step < 0 {
			return ordered[len(ordered)-1], true
		}
		return ordered[0], true
	}
	n := len(ordered)
	nextIdx := ((idx + step) % n + n) % n
	return ordered[nextIdx], true
}

// PruneSession 移除已删除会话的全部导航记录与 MRU 条目，合并相邻重复并修正游标。
func (h *NavHistory) PruneSession(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.mru = slices.DeleteFunc(h.mru, func(id string) bool { return id == sid })
	if len(h.entries) == 0 {
		h.cursor = -1
		return
	}
	kept := make([]NavEntry, 0, len(h.entries))
	newCursor := -1
	for i, ent := range h.entries {
		if ent.SessionID == sid {
			if i == h.cursor && len(kept) > 0 {
				newCursor = len(kept) - 1
			}
			continue
		}
		if len(kept) > 0 && kept[len(kept)-1] == ent {
			if i == h.cursor {
				newCursor = len(kept) - 1
			}
			continue
		}
		kept = append(kept, ent)
		if i == h.cursor {
			newCursor = len(kept) - 1
		}
	}
	h.entries = kept
	if len(kept) == 0 {
		h.cursor = -1
		return
	}
	if newCursor < 0 {
		newCursor = min(h.cursor, len(kept)-1)
		if newCursor < 0 {
			newCursor = 0
		}
	}
	h.cursor = newCursor
}

func (h *NavHistory) touchMRULocked(sessionID string) {
	h.mru = slices.DeleteFunc(h.mru, func(id string) bool { return id == sessionID })
	h.mru = append([]string{sessionID}, h.mru...)
}
