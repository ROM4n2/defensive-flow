package views

import (
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/egoist/mygo/ui"
)

// ReviewQueueActions 封装 Diff 行内批注队列的回填与一键发送意图回调。
type ReviewQueueActions struct {
	OnFillReviewToComposer func(bundle string)
	OnSendReviewBundle     func(bundle string)
}

// ReviewQueueState 持有右侧 Diff 面板的暂存批注队列与当前展开的行内批注输入上下文。
type ReviewQueueState struct {
	Comments        *ui.Signal[[]controller.DiffReviewComment]
	QueueExpanded   *ui.Signal[bool]
	ComposerPath    *ui.Signal[string]
	ComposerStart   *ui.Signal[int]
	ComposerEnd     *ui.Signal[int]
	ComposerSHA     *ui.Signal[string]
	ComposerSnippet *ui.Signal[string]
	ComposerText    *ui.Signal[string]
}

// NewReviewQueueState 创建初始化完备的 ReviewQueueState。
func NewReviewQueueState() *ReviewQueueState {
	return &ReviewQueueState{
		Comments:        ui.NewSignalFunc([]controller.DiffReviewComment(nil), nil),
		QueueExpanded:   ui.NewSignal(true),
		ComposerPath:    ui.NewSignal(""),
		ComposerStart:   ui.NewSignal(0),
		ComposerEnd:     ui.NewSignal(0),
		ComposerSHA:     ui.NewSignal(""),
		ComposerSnippet: ui.NewSignal(""),
		ComposerText:    ui.NewSignal(""),
	}
}

// Reset 在切换仓库时清空批注队列与行内输入框。
func (r *ReviewQueueState) Reset() {
	if r == nil {
		return
	}
	r.Comments.Set(nil)
	r.CloseComposer()
}

// OpenComposer 在指定文件卡片下展开行内批注输入条。
func (r *ReviewQueueState) OpenComposer(path string, start, end int, sha, snippet string) {
	if r == nil {
		return
	}
	r.ComposerPath.Set(path)
	r.ComposerStart.Set(start)
	r.ComposerEnd.Set(end)
	r.ComposerSHA.Set(sha)
	r.ComposerSnippet.Set(snippet)
	r.ComposerText.Set("")
}

// CloseComposer 收起并清空行内批注输入条。
func (r *ReviewQueueState) CloseComposer() {
	if r == nil {
		return
	}
	r.ComposerPath.Set("")
	r.ComposerStart.Set(0)
	r.ComposerEnd.Set(0)
	r.ComposerSHA.Set("")
	r.ComposerSnippet.Set("")
	r.ComposerText.Set("")
}

// AddComment 向批注队列追加一条有效批注。
func (r *ReviewQueueState) AddComment(c controller.DiffReviewComment) {
	if r == nil {
		return
	}
	r.Comments.Set(controller.AddDiffReviewComment(r.Comments.Peek(), c))
}

// RemoveComment 按 ID 移除指定批注。
func (r *ReviewQueueState) RemoveComment(id string) {
	if r == nil {
		return
	}
	r.Comments.Set(controller.RemoveDiffReviewComment(r.Comments.Peek(), id))
}
