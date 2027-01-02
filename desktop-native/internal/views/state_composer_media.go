package views

import (
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

// ComposerMediaActions 封装输入框排队追问队列与多模态附件（粘贴/选择/拖放）意图回调。
type ComposerMediaActions struct {
	OnEnqueuePrompt      func(laneKey, message, overrideProfile string, attachments []workflow.PromptAttachment)
	OnSteerPrompt        func(laneKey, message, overrideProfile string, attachments []workflow.PromptAttachment)
	OnStashDraft         func(laneKey string)
	OnTakeStashedDraft   func(laneKey, itemID string)
	OnDeleteStashedDraft func(laneKey, itemID string)
	OnRemoveQueued       func(laneKey, itemID string)
	OnEditQueued       func(laneKey, itemID string)
	OnMoveQueued       func(laneKey, itemID string, delta int)
	OnReorderQueued    func(laneKey, srcID, dstID string)
	OnSendQueuedNow    func(laneKey, itemID string)
	OnResumeQueue      func(laneKey string)
	OnPasteClipboard   func(laneKey, pastedText string) bool
	OnPickAttachments  func(laneKey string)
	OnRemoveAttachment     func(laneKey, attID string)
	OnRemoveSnippet        func(laneKey, snippetID string)
	OnExpandSnippetToDraft func(laneKey, snippetID string)
	OnDropFiles            func(paths []string)
}

// ComposerMediaState 持有按泳道隔离的待发队列、待发附件以及图片缩略图解码缓存。
type ComposerMediaState struct {
	QueueByLane       *ui.Signal[map[string]controller.LaneQueueState]
	AttachmentsByLane *ui.Signal[map[string][]workflow.PromptAttachment]
	SnippetsByLane    *ui.Signal[map[string][]controller.PastedSnippet]
	ExpandedSnippetID *ui.Signal[string]
	DraftStashOpen    *ui.Signal[bool]
	DraftStashByLane  *ui.Signal[map[string][]controller.StashedDraft]

	thumbMu sync.Mutex
	thumbs  map[string]ui.ImageSource
}

// NewComposerMediaState 创建初始化完备的 ComposerMediaState。
func NewComposerMediaState() *ComposerMediaState {
	return &ComposerMediaState{
		QueueByLane:       ui.NewSignalFunc(map[string]controller.LaneQueueState{}, nil),
		AttachmentsByLane: ui.NewSignalFunc(map[string][]workflow.PromptAttachment{}, nil),
		SnippetsByLane:    ui.NewSignalFunc(map[string][]controller.PastedSnippet{}, nil),
		ExpandedSnippetID: ui.NewSignal(""),
		DraftStashOpen:    ui.NewSignal(false),
		DraftStashByLane:  ui.NewSignalFunc(map[string][]controller.StashedDraft{}, nil),
		thumbs:            make(map[string]ui.ImageSource),
	}
}

// StashedForLane 返回指定泳道的暂存草稿列表（响应式读取）。
func (m *ComposerMediaState) StashedForLane(laneKey string) []controller.StashedDraft {
	if m == nil {
		return nil
	}
	return m.DraftStashByLane.Get()[laneKey]
}

// StashedForLanePeek 返回指定泳道的暂存草稿列表（非响应式）。
func (m *ComposerMediaState) StashedForLanePeek(laneKey string) []controller.StashedDraft {
	if m == nil {
		return nil
	}
	return slices.Clone(m.DraftStashByLane.Peek()[laneKey])
}

// SetStashedForLane 更新指定泳道的暂存草稿列表。
func (m *ComposerMediaState) SetStashedForLane(laneKey string, items []controller.StashedDraft) {
	if m == nil || laneKey == "" {
		return
	}
	prev := m.DraftStashByLane.Peek()
	next := make(map[string][]controller.StashedDraft, len(prev)+1)
	maps.Copy(next, prev)
	if len(items) == 0 {
		delete(next, laneKey)
	} else {
		next[laneKey] = slices.Clone(items)
	}
	m.DraftStashByLane.Set(next)
}

// QueueForLane 返回指定泳道当前排队状态（响应式读取）。
func (m *ComposerMediaState) QueueForLane(laneKey string) controller.LaneQueueState {
	if m == nil {
		return controller.LaneQueueState{}
	}
	return m.QueueByLane.Get()[laneKey]
}

// QueueForLanePeek 返回指定泳道当前排队状态（非响应式）。
func (m *ComposerMediaState) QueueForLanePeek(laneKey string) controller.LaneQueueState {
	if m == nil {
		return controller.LaneQueueState{}
	}
	return m.QueueByLane.Peek()[laneKey]
}

// SetQueueForLane 更新指定泳道队列状态（为空时删除键保持信号 map 精简）。
func (m *ComposerMediaState) SetQueueForLane(laneKey string, q controller.LaneQueueState) {
	if m == nil || laneKey == "" {
		return
	}
	next := make(map[string]controller.LaneQueueState, len(m.QueueByLane.Peek())+1)
	maps.Copy(next, m.QueueByLane.Peek())
	if len(q.Items) == 0 {
		delete(next, laneKey)
	} else {
		next[laneKey] = controller.CloneLaneQueue(q)
	}
	m.QueueByLane.Set(next)
}

// AttachmentsForLane 返回指定泳道待发附件列表（响应式读取）。
func (m *ComposerMediaState) AttachmentsForLane(laneKey string) []workflow.PromptAttachment {
	if m == nil {
		return nil
	}
	return m.AttachmentsByLane.Get()[laneKey]
}

// AttachmentsForLanePeek 返回指定泳道待发附件列表（非响应式）。
func (m *ComposerMediaState) AttachmentsForLanePeek(laneKey string) []workflow.PromptAttachment {
	if m == nil {
		return nil
	}
	return workflow.ClonePromptAttachments(m.AttachmentsByLane.Peek()[laneKey])
}

// SetAttachmentsForLane 替换指定泳道待发附件列表；空切片会清除键与已失效缩略图。
func (m *ComposerMediaState) SetAttachmentsForLane(laneKey string, atts []workflow.PromptAttachment) {
	if m == nil || laneKey == "" {
		return
	}
	prev := m.AttachmentsByLane.Peek()
	next := make(map[string][]workflow.PromptAttachment, len(prev)+1)
	maps.Copy(next, prev)
	oldAtts := prev[laneKey]
	if len(atts) == 0 {
		delete(next, laneKey)
	} else {
		next[laneKey] = workflow.ClonePromptAttachments(atts)
	}
	m.AttachmentsByLane.Set(next)
	m.pruneUnusedThumbs(oldAtts, atts)
}

// ClearAttachmentsForLane 清空指定泳道附件并返回被取走的深拷贝。
func (m *ComposerMediaState) ClearAttachmentsForLane(laneKey string) []workflow.PromptAttachment {
	if m == nil || laneKey == "" {
		return nil
	}
	taken := m.AttachmentsForLanePeek(laneKey)
	if len(taken) > 0 {
		m.SetAttachmentsForLane(laneKey, nil)
	}
	return taken
}

// PruneSession 删除已移除会话下所有泳道的队列与附件缓存。
func (m *ComposerMediaState) PruneSession(sessionID string) {
	if m == nil || sessionID == "" {
		return
	}
	prefix := sessionID + ":"
	qNext := maps.Clone(m.QueueByLane.Peek())
	qChanged := false
	for k := range qNext {
		if strings.HasPrefix(k, prefix) {
			delete(qNext, k)
			qChanged = true
		}
	}
	if qChanged {
		m.QueueByLane.Set(qNext)
	}

	aPrev := m.AttachmentsByLane.Peek()
	aNext := maps.Clone(aPrev)
	aChanged := false
	var dropped []workflow.PromptAttachment
	for k, v := range aNext {
		if strings.HasPrefix(k, prefix) {
			dropped = append(dropped, v...)
			delete(aNext, k)
			aChanged = true
		}
	}
	if aChanged {
		m.AttachmentsByLane.Set(aNext)
		m.pruneUnusedThumbs(dropped, nil)
	}
	sNext := maps.Clone(m.SnippetsByLane.Peek())
	sChanged := false
	for k := range sNext {
		if strings.HasPrefix(k, prefix) {
			delete(sNext, k)
			sChanged = true
		}
	}
	if sChanged {
		m.SnippetsByLane.Set(sNext)
	}
}

// SnippetsForLane 返回指定泳道折叠的粘贴文本片段列表（响应式读取）。
func (m *ComposerMediaState) SnippetsForLane(laneKey string) []controller.PastedSnippet {
	if m == nil {
		return nil
	}
	return m.SnippetsByLane.Get()[laneKey]
}

// SnippetsForLanePeek 返回指定泳道折叠的粘贴文本片段列表（非响应式）。
func (m *ComposerMediaState) SnippetsForLanePeek(laneKey string) []controller.PastedSnippet {
	if m == nil {
		return nil
	}
	return slices.Clone(m.SnippetsByLane.Peek()[laneKey])
}

// SetSnippetsForLane 替换指定泳道的粘贴文本片段列表。
func (m *ComposerMediaState) SetSnippetsForLane(laneKey string, items []controller.PastedSnippet) {
	if m == nil || laneKey == "" {
		return
	}
	prev := m.SnippetsByLane.Peek()
	next := make(map[string][]controller.PastedSnippet, len(prev)+1)
	maps.Copy(next, prev)
	if len(items) == 0 {
		delete(next, laneKey)
	} else {
		next[laneKey] = slices.Clone(items)
	}
	m.SnippetsByLane.Set(next)
}

// ClearSnippetsForLane 清空并返回指定泳道挂接的全部粘贴文本片段。
func (m *ComposerMediaState) ClearSnippetsForLane(laneKey string) []controller.PastedSnippet {
	if m == nil {
		return nil
	}
	taken := m.SnippetsForLanePeek(laneKey)
	if len(taken) > 0 {
		m.SetSnippetsForLane(laneKey, nil)
		m.ExpandedSnippetID.Set("")
	}
	return taken
}

func (m *ComposerMediaState) imageThumb(att workflow.PromptAttachment) ui.ImageSource {
	if m == nil || att.ID == "" || len(att.Data) == 0 {
		return nil
	}
	m.thumbMu.Lock()
	if src, ok := m.thumbs[att.ID]; ok {
		m.thumbMu.Unlock()
		return src
	}
	m.thumbMu.Unlock()
	src, err := ui.DecodeImage(att.Data)
	if err != nil {
		return nil
	}
	m.thumbMu.Lock()
	if m.thumbs == nil {
		m.thumbs = make(map[string]ui.ImageSource)
	}
	m.thumbs[att.ID] = src
	m.thumbMu.Unlock()
	return src
}

func (m *ComposerMediaState) pruneUnusedThumbs(oldAtts, newAtts []workflow.PromptAttachment) {
	if m == nil || len(oldAtts) == 0 {
		return
	}
	keep := func(id string) bool {
		return slices.ContainsFunc(newAtts, func(a workflow.PromptAttachment) bool { return a.ID == id })
	}
	m.thumbMu.Lock()
	for _, a := range oldAtts {
		if a.ID != "" && !keep(a.ID) {
			delete(m.thumbs, a.ID)
		}
	}
	m.thumbMu.Unlock()
}
