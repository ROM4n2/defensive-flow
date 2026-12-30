package controller

import (
	"strings"
	"sync"
)

const maxInputHistoryItems = 100

type inputHistoryNav struct {
	pos   int
	shown string
}

// InputHistory 维护按泳道隔离的输入框历史（对标 Alma composer_history.go，含首行/末行保护）。
type InputHistory struct {
	mu    sync.Mutex
	items map[string][]string
	nav   map[string]*inputHistoryNav
}

// NewInputHistory 创建空的输入框历史记录器。
func NewInputHistory() *InputHistory {
	return &InputHistory{
		items: make(map[string][]string),
		nav:   make(map[string]*inputHistoryNav),
	}
}

// Add 记录指定泳道已发送的一条消息（连续重复条目自动去重，并重置浏览游标）。
func (h *InputHistory) Add(laneKey, text string) {
	if h == nil || laneKey == "" {
		return
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.nav, laneKey)
	list := h.items[laneKey]
	if n := len(list); n > 0 && list[n-1] == trimmed {
		return
	}
	list = append(list, trimmed)
	if len(list) > maxInputHistoryItems {
		list = append([]string(nil), list[len(list)-maxInputHistoryItems:]...)
	}
	h.items[laneKey] = list
}

// Step 在无选区且符合首行/末行保护条件时，按 ↑/↓ 切换历史消息；否则返回 ("", false) 交由编辑器默认处理。
func (h *InputHistory) Step(laneKey string, isUp bool, text string, selStart, selEnd int) (string, bool) {
	if h == nil || laneKey == "" || selStart != selEnd {
		return "", false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	list := h.items[laneKey]
	if len(list) == 0 {
		return "", false
	}
	nav := h.nav[laneKey]
	browsing := nav != nil && text == nav.shown
	if !browsing {
		delete(h.nav, laneKey)
		if !isUp || text != "" {
			return "", false
		}
		pos := len(list) - 1
		shown := list[pos]
		h.nav[laneKey] = &inputHistoryNav{pos: pos, shown: shown}
		return shown, true
	}

	runes := []rune(text)
	caret := max(0, min(selStart, len(runes)))
	if isUp {
		if strings.ContainsRune(string(runes[:caret]), '\n') {
			return "", false
		}
		if nav.pos <= 0 {
			return "", false
		}
		nav.pos--
		nav.shown = list[nav.pos]
		return nav.shown, true
	}
	// Down: 仅光标位于末行时允许步进回较新消息或空草稿。
	if strings.ContainsRune(string(runes[caret:]), '\n') {
		return "", false
	}
	if nav.pos+1 >= len(list) {
		delete(h.nav, laneKey)
		return "", true
	}
	nav.pos++
	nav.shown = list[nav.pos]
	return nav.shown, true
}

// PruneSession 删除已移除会话下所有泳道的输入历史缓存。
func (h *InputHistory) PruneSession(sessionID string) {
	if h == nil || sessionID == "" {
		return
	}
	prefix := sessionID + ":"
	h.mu.Lock()
	defer h.mu.Unlock()
	for k := range h.items {
		if strings.HasPrefix(k, prefix) {
			delete(h.items, k)
		}
	}
	for k := range h.nav {
		if strings.HasPrefix(k, prefix) {
			delete(h.nav, k)
		}
	}
}
