package views

import (
	"runtime"
	"sync"
	"sync/atomic"
	"weak"

	"github.com/egoist/mygo/ui"
)

// 检查器稳定字符串标签 ID 常量（禁止以下标作为持久或跨回调真源）。
const (
	InspectorTabGraph    = "graph"
	InspectorTabDiff     = "diff"
	InspectorTabFiles    = "files"
	InspectorTabSideChat = "side_chat"
	InspectorTabPreview  = "preview"
	InspectorTabTerminal = "terminal"
)

// InspectorTabSpec 描述检查器顶部的一个可见标签项。
type InspectorTabSpec struct {
	ID    string
	Label string
}

// InspectorTabState 独立承载检查器扩展标签状态与动态 SegIndex 映射，避免膨胀 state_inspector.go。
type InspectorTabState struct {
	ActiveTabID     *ui.Signal[string]
	SegIndex        *ui.Signal[int]
	PreviewVisible  *ui.Signal[bool]
	TerminalVisible *ui.Signal[bool]

	mu               sync.Mutex
	lastSyncedLegacy atomic.Int64
	lastNonTermTab   string
}

var (
	inspectorTabsMu  sync.Mutex
	inspectorTabsMap = make(map[weak.Pointer[InspectorState]]*InspectorTabState)
)

// NormalizeInspectorTabID 归一化检查器标签 ID，未知值回退为 "graph"。
func NormalizeInspectorTabID(id string) string {
	switch id {
	case InspectorTabGraph, InspectorTabDiff, InspectorTabFiles,
		InspectorTabSideChat, InspectorTabPreview, InspectorTabTerminal:
		return id
	default:
		return InspectorTabGraph
	}
}

func legacyTabID(idx int) string {
	switch idx {
	case 1:
		return InspectorTabDiff
	case 2:
		return InspectorTabFiles
	default:
		return InspectorTabGraph
	}
}

func legacyTabIndex(id string) int {
	switch id {
	case InspectorTabDiff:
		return 1
	case InspectorTabFiles:
		return 2
	case InspectorTabGraph:
		return 0
	default:
		return -1
	}
}

// TabsState 返回与指定 InspectorState 绑定的扩展标签状态（惰性创建，随宿主 GC 自动回收）。
func (is *InspectorState) TabsState() *InspectorTabState {
	if is == nil {
		return nil
	}
	wp := weak.Make(is)
	inspectorTabsMu.Lock()
	if ts := inspectorTabsMap[wp]; ts != nil {
		inspectorTabsMu.Unlock()
		return ts
	}
	initID := InspectorTabGraph
	initIdx := 0
	if legacy := is.ActiveTab.Peek(); legacy >= 0 && legacy <= 2 {
		initID = legacyTabID(legacy)
		initIdx = legacy
	}
	ts := &InspectorTabState{
		ActiveTabID:     ui.NewSignal(initID),
		SegIndex:        ui.NewSignal(initIdx),
		PreviewVisible:  ui.NewSignal(false),
		TerminalVisible: ui.NewSignal(false),
		lastNonTermTab:  initID,
	}
	ts.lastSyncedLegacy.Store(int64(initIdx))
	inspectorTabsMap[wp] = ts
	inspectorTabsMu.Unlock()
	runtime.AddCleanup(is, func(key weak.Pointer[InspectorState]) {
		inspectorTabsMu.Lock()
		delete(inspectorTabsMap, key)
		inspectorTabsMu.Unlock()
	}, wp)
	return ts
}

// LastSyncedLegacy 返回最近一次由 TabsState 同步的 legacy ActiveTab 下标。
func (ts *InspectorTabState) LastSyncedLegacy() int {
	return int(ts.lastSyncedLegacy.Load())
}

// FallbackTab 返回离开按需标签（预览/终端）后应回退的常驻标签 ID。
func (ts *InspectorTabState) FallbackTab() string {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.lastNonTermTab == "" || ts.lastNonTermTab == InspectorTabTerminal || ts.lastNonTermTab == InspectorTabPreview {
		return InspectorTabGraph
	}
	return ts.lastNonTermTab
}

// VisibleTabsFor 按需生成检查器顶部可见标签有序列表，保留原长标签以兼容既有断言。
func VisibleTabsFor(activeID string, previewVisible, terminalVisible bool) []InspectorTabSpec {
	tabs := make([]InspectorTabSpec, 0, 6)
	tabs = append(tabs,
		InspectorTabSpec{ID: InspectorTabGraph, Label: "Git Graph"},
		InspectorTabSpec{ID: InspectorTabDiff, Label: "改动 Diff"},
		InspectorTabSpec{ID: InspectorTabFiles, Label: "项目文件"},
		InspectorTabSpec{ID: InspectorTabSideChat, Label: "旁聊"},
	)
	if previewVisible || activeID == InspectorTabPreview {
		tabs = append(tabs, InspectorTabSpec{ID: InspectorTabPreview, Label: "预览"})
	}
	if terminalVisible || activeID == InspectorTabTerminal {
		tabs = append(tabs, InspectorTabSpec{ID: InspectorTabTerminal, Label: "终端"})
	}
	return tabs
}

// TabIndexIn 在可见标签切片中查找稳定 ID 的下标，不存在返回 -1。
func TabIndexIn(tabs []InspectorTabSpec, id string) int {
	for i, t := range tabs {
		if t.ID == id {
			return i
		}
	}
	return -1
}

// VisibleTabsPeek 非响应式读取当前可见标签列表。
func (ts *InspectorTabState) VisibleTabsPeek() []InspectorTabSpec {
	return VisibleTabsFor(
		NormalizeInspectorTabID(ts.ActiveTabID.Peek()),
		ts.PreviewVisible.Peek(),
		ts.TerminalVisible.Peek(),
	)
}

// ResolveActiveTabID 响应式读取当前生效标签 ID；兼容外部直接写 ActiveTab(0/1/2) 而不触发渲染期写信号。
func (ts *InspectorTabState) ResolveActiveTabID(is *InspectorState) string {
	activeID := NormalizeInspectorTabID(ts.ActiveTabID.Get())
	if is == nil {
		return activeID
	}
	legacy := is.ActiveTab.Get()
	if legacy >= 0 && legacy <= 2 && legacy != int(ts.lastSyncedLegacy.Load()) {
		return legacyTabID(legacy)
	}
	return activeID
}

// ResolveActiveTabIDPeek 非响应式读取当前生效标签 ID，供事件回调与构建闭包使用。
func (ts *InspectorTabState) ResolveActiveTabIDPeek(is *InspectorState) string {
	activeID := NormalizeInspectorTabID(ts.ActiveTabID.Peek())
	if is == nil {
		return activeID
	}
	legacy := is.ActiveTab.Peek()
	if legacy >= 0 && legacy <= 2 && legacy != int(ts.lastSyncedLegacy.Load()) {
		return legacyTabID(legacy)
	}
	return activeID
}

// SetActiveTab 同步写入稳定字符串 Tab ID、动态 SegIndex 与向后兼容的 ActiveTab(0/1/2 或 -1)。
func (ts *InspectorTabState) SetActiveTab(is *InspectorState, id string) {
	norm := NormalizeInspectorTabID(id)
	previewVis := ts.PreviewVisible.Peek()
	termVis := ts.TerminalVisible.Peek()
	if norm == InspectorTabPreview && !previewVis {
		previewVis = true
		ts.PreviewVisible.Set(true)
	}
	if norm == InspectorTabTerminal && !termVis {
		termVis = true
		ts.TerminalVisible.Set(true)
	}
	if norm != InspectorTabTerminal && norm != InspectorTabPreview {
		ts.mu.Lock()
		ts.lastNonTermTab = norm
		ts.mu.Unlock()
	}
	legacy := legacyTabIndex(norm)
	ts.lastSyncedLegacy.Store(int64(legacy))
	if is != nil {
		is.ActiveTab.Set(legacy)
	}
	ts.ActiveTabID.Set(norm)
	if idx := TabIndexIn(VisibleTabsFor(norm, previewVis, termVis), norm); idx >= 0 {
		ts.SegIndex.Set(idx)
	}
}

// SyncFromLegacyTab 在外部直接修改 InspectorState.ActiveTab(0/1/2) 后同步扩展标签状态。
func (ts *InspectorTabState) SyncFromLegacyTab(is *InspectorState, idx int) {
	if idx < 0 || idx > 2 || idx == int(ts.lastSyncedLegacy.Load()) {
		return
	}
	ts.SetActiveTab(is, legacyTabID(idx))
}

// SetPreviewVisible 控制按需「预览」标签显示，并重算动态 SegIndex。
func (ts *InspectorTabState) SetPreviewVisible(is *InspectorState, visible bool) {
	ts.PreviewVisible.Set(visible)
	cur := NormalizeInspectorTabID(ts.ActiveTabID.Peek())
	if !visible && cur == InspectorTabPreview {
		ts.SetActiveTab(is, ts.FallbackTab())
		return
	}
	if idx := TabIndexIn(ts.VisibleTabsPeek(), cur); idx >= 0 {
		ts.SegIndex.Set(idx)
	}
}

// SetTerminalVisible 控制按需「终端」标签显示，并重算动态 SegIndex。
func (ts *InspectorTabState) SetTerminalVisible(is *InspectorState, visible bool) {
	ts.TerminalVisible.Set(visible)
	cur := NormalizeInspectorTabID(ts.ActiveTabID.Peek())
	if !visible && cur == InspectorTabTerminal {
		ts.SetActiveTab(is, ts.FallbackTab())
		return
	}
	if idx := TabIndexIn(ts.VisibleTabsPeek(), cur); idx >= 0 {
		ts.SegIndex.Set(idx)
	}
}
