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

// WaveAActions 封装 Wave A（排队追问队列与多模态附件粘贴/选择/拖放）的视图意图回调。
type WaveAActions struct {
	OnEnqueuePrompt     func(laneKey, message, overrideProfile string, attachments []workflow.PromptAttachment)
	OnRemoveQueued      func(laneKey, itemID string)
	OnEditQueued        func(laneKey, itemID string)
	OnResumeQueue       func(laneKey string)
	OnPasteClipboard    func(laneKey, pastedText string) bool
	OnPickAttachments   func(laneKey string)
	OnRemoveAttachment  func(laneKey, attID string)
	OnDropFiles         func(paths []string)
}

// WaveAState 持有按泳道隔离的待发队列、待发附件以及图片缩略图解码缓存。
type WaveAState struct {
	QueueByLane       *ui.Signal[map[string]controller.LaneQueueState]
	AttachmentsByLane *ui.Signal[map[string][]workflow.PromptAttachment]

	thumbMu sync.Mutex
	thumbs  map[string]ui.ImageSource
}

// NewWaveAState 创建初始化完备的 WaveAState。
func NewWaveAState() *WaveAState {
	return &WaveAState{
		QueueByLane:       ui.NewSignalFunc(map[string]controller.LaneQueueState{}, nil),
		AttachmentsByLane: ui.NewSignalFunc(map[string][]workflow.PromptAttachment{}, nil),
		thumbs:            make(map[string]ui.ImageSource),
	}
}

// QueueForLane 返回指定泳道当前排队状态（响应式读取）。
func (w *WaveAState) QueueForLane(laneKey string) controller.LaneQueueState {
	if w == nil {
		return controller.LaneQueueState{}
	}
	return w.QueueByLane.Get()[laneKey]
}

// QueueForLanePeek 返回指定泳道当前排队状态（非响应式）。
func (w *WaveAState) QueueForLanePeek(laneKey string) controller.LaneQueueState {
	if w == nil {
		return controller.LaneQueueState{}
	}
	return w.QueueByLane.Peek()[laneKey]
}

// SetQueueForLane 更新指定泳道队列状态（为空时删除键保持信号 map 精简）。
func (w *WaveAState) SetQueueForLane(laneKey string, q controller.LaneQueueState) {
	if w == nil || laneKey == "" {
		return
	}
	next := make(map[string]controller.LaneQueueState, len(w.QueueByLane.Peek())+1)
	maps.Copy(next, w.QueueByLane.Peek())
	if len(q.Items) == 0 {
		delete(next, laneKey)
	} else {
		next[laneKey] = controller.CloneLaneQueue(q)
	}
	w.QueueByLane.Set(next)
}

// AttachmentsForLane 返回指定泳道待发附件列表（响应式读取）。
func (w *WaveAState) AttachmentsForLane(laneKey string) []workflow.PromptAttachment {
	if w == nil {
		return nil
	}
	return w.AttachmentsByLane.Get()[laneKey]
}

// AttachmentsForLanePeek 返回指定泳道待发附件列表（非响应式）。
func (w *WaveAState) AttachmentsForLanePeek(laneKey string) []workflow.PromptAttachment {
	if w == nil {
		return nil
	}
	return workflow.ClonePromptAttachments(w.AttachmentsByLane.Peek()[laneKey])
}

// SetAttachmentsForLane 替换指定泳道待发附件列表；空切片会清除键与已失效缩略图。
func (w *WaveAState) SetAttachmentsForLane(laneKey string, atts []workflow.PromptAttachment) {
	if w == nil || laneKey == "" {
		return
	}
	prev := w.AttachmentsByLane.Peek()
	next := make(map[string][]workflow.PromptAttachment, len(prev)+1)
	maps.Copy(next, prev)
	oldAtts := prev[laneKey]
	if len(atts) == 0 {
		delete(next, laneKey)
	} else {
		next[laneKey] = workflow.ClonePromptAttachments(atts)
	}
	w.AttachmentsByLane.Set(next)
	w.pruneUnusedThumbs(oldAtts, atts)
}

// ClearAttachmentsForLane 清空指定泳道附件并返回被取走的深拷贝。
func (w *WaveAState) ClearAttachmentsForLane(laneKey string) []workflow.PromptAttachment {
	if w == nil || laneKey == "" {
		return nil
	}
	taken := w.AttachmentsForLanePeek(laneKey)
	if len(taken) > 0 {
		w.SetAttachmentsForLane(laneKey, nil)
	}
	return taken
}

// PruneSession 删除已移除会话下所有泳道的队列与附件缓存。
func (w *WaveAState) PruneSession(sessionID string) {
	if w == nil || sessionID == "" {
		return
	}
	prefix := sessionID + ":"
	qNext := maps.Clone(w.QueueByLane.Peek())
	qChanged := false
	for k := range qNext {
		if strings.HasPrefix(k, prefix) {
			delete(qNext, k)
			qChanged = true
		}
	}
	if qChanged {
		w.QueueByLane.Set(qNext)
	}

	aPrev := w.AttachmentsByLane.Peek()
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
		w.AttachmentsByLane.Set(aNext)
		w.pruneUnusedThumbs(dropped, nil)
	}
}

func (w *WaveAState) imageThumb(att workflow.PromptAttachment) ui.ImageSource {
	if w == nil || att.ID == "" || len(att.Data) == 0 {
		return nil
	}
	w.thumbMu.Lock()
	if src, ok := w.thumbs[att.ID]; ok {
		w.thumbMu.Unlock()
		return src
	}
	w.thumbMu.Unlock()
	src, err := ui.DecodeImage(att.Data)
	if err != nil {
		return nil
	}
	w.thumbMu.Lock()
	if w.thumbs == nil {
		w.thumbs = make(map[string]ui.ImageSource)
	}
	w.thumbs[att.ID] = src
	w.thumbMu.Unlock()
	return src
}

func (w *WaveAState) pruneUnusedThumbs(oldAtts, newAtts []workflow.PromptAttachment) {
	if w == nil || len(oldAtts) == 0 {
		return
	}
	keep := func(id string) bool {
		return slices.ContainsFunc(newAtts, func(a workflow.PromptAttachment) bool { return a.ID == id })
	}
	w.thumbMu.Lock()
	for _, a := range oldAtts {
		if a.ID != "" && !keep(a.ID) {
			delete(w.thumbs, a.ID)
		}
	}
	w.thumbMu.Unlock()
}
