package views

import (
	"maps"
	"sync"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// DeliveryActions 封装汇流、独立验收、守卫审批、异常恢复与交接的意图回调。
type DeliveryActions struct {
	OnInspectConfluenceDiff    func(card app.ConfluenceCard)
	OnInspectWorkerDiff        func(card app.WorkerDispatchCard)
	OnOpenAcceptance           func(sessionID, tribID, title string)
	OnRefreshAcceptance        func(sessionID, tribID string, specVersion int)
	OnVerifyAcceptance         func(sessionID, tribID string)
	OnConfirmManualCriterion   func(sessionID, tribID, criterionID, candidateSHA string, specVersion int)
	OnReadCriterionLog         func(sessionID, tribID, criterionID string, specVersion int)
	OnResolveGuardApproval     func(tribID string, action workflow.PendingAction, allow bool)
	OnReconcileTributary       func(tribID string)
	OnClaimRecoveredCandidate  func(tribID, attemptID string)
	OnAbandonAttempt           func(tribID, attemptID string)
	OnListHandoffs             func(sessionID, tribID string)
	OnExportAndPreviewHandoff  func(sessionID, tribID, targetProfile string)
	OnImportOfflineHandoff     func(sessionID, tribID string)
	OnPreviewHandoffByID       func(sessionID, tribID, handoffID string)
	OnAcceptHandoff            func(sessionID, tribID, handoffID, envelopePath, targetProfile string, confirmed bool, expectedSHA string)
	OnRevokeHandoff            func(sessionID, tribID, handoffID string)
	OnFeedSystemicSuggestion   func(card app.ConfluenceCard)
	OnCopySystemicIssueDraft   func(card app.ConfluenceCard)
	OnCheckSystemicDuplicates  func(card app.ConfluenceCard)
}

// HandoffPreviewState 持有当前打开的交接只读预览弹窗上下文。
type HandoffPreviewState struct {
	SessionID    string
	TribID       string
	EnvelopePath string
	Envelope     *workflow.HandoffEnvelope
	Preview      workflow.HandoffPreview
}

// DeliveryState 集中持有验收抽屉、引用徽标、验证展开态、交接预览与守卫/恢复忙碌状态。
type DeliveryState struct {
	AcceptanceOpen        *ui.Signal[bool]
	AcceptanceSessionID   *ui.Signal[string]
	AcceptanceTribID      *ui.Signal[string]
	AcceptanceTitle       *ui.Signal[string]
	AcceptanceView        *ui.Signal[*app.AcceptanceView]
	AcceptanceLoading     *ui.Signal[bool]
	AcceptanceBusy        *ui.Signal[string]
	AcceptanceError       *ui.Signal[string]
	AcceptanceLog         *ui.Signal[*app.AcceptanceCriterionLogView]
	AcceptanceLogLoading  *ui.Signal[string]
	AcceptanceLogQuery    *ui.Signal[string]
	AcceptanceSpecVersion *ui.Signal[int]

	DraftQuotes    *ui.Signal[map[string][]controller.EvidenceQuote]
	VerifyExpanded *ui.Signal[map[string]bool]
	BusyKeys       *ui.Signal[map[string]bool]

	// Wave M2 M4：交接菜单与只读预览弹窗状态。
	HandoffMenuOpen      *ui.Signal[bool]
	HandoffMenuSessionID *ui.Signal[string]
	HandoffMenuTribID    *ui.Signal[string]
	HandoffMenuWorker    *ui.Signal[string]
	HandoffLoadingList   *ui.Signal[bool]
	HandoffBusy           *ui.Signal[bool]
	HandoffEnvelopes      *ui.Signal[[]workflow.HandoffEnvelope]
	HandoffLedger         *ui.Signal[*workflow.HandoffLedger]
	HandoffPreviewOpen    *ui.Signal[bool]
	HandoffPreview        *ui.Signal[*HandoffPreviewState]
	HandoffTargetProfile  *ui.Signal[string]
	HandoffConfirmed      *ui.Signal[bool]
	RecoveryExpanded      *ui.Signal[map[string]bool]

	SystemicDupOpen      *ui.Signal[bool]
	SystemicDupBusy      *ui.Signal[bool]
	SystemicDupQuery     *ui.Signal[string]
	SystemicDupRepo      *ui.Signal[string]
	SystemicDupAvailable *ui.Signal[bool]
	SystemicDupNote      *ui.Signal[string]
	SystemicDupError     *ui.Signal[string]
	SystemicDupHits      *ui.Signal[[]app.SystemicIssueHit]

	edMu          sync.Mutex
	logEditor     *cachedEditorEntry
	verifyEditors map[string]*cachedEditorEntry
}

// NewDeliveryState 创建初始化完备的交付状态容器。
func NewDeliveryState() *DeliveryState {
	return &DeliveryState{
		AcceptanceOpen:        ui.NewSignal(false),
		AcceptanceSessionID:   ui.NewSignal(""),
		AcceptanceTribID:      ui.NewSignal(""),
		AcceptanceTitle:       ui.NewSignal(""),
		AcceptanceView:        ui.NewSignalFunc[*app.AcceptanceView](nil, nil),
		AcceptanceLoading:     ui.NewSignal(false),
		AcceptanceBusy:        ui.NewSignal(""),
		AcceptanceError:       ui.NewSignal(""),
		AcceptanceLog:         ui.NewSignalFunc[*app.AcceptanceCriterionLogView](nil, nil),
		AcceptanceLogLoading:  ui.NewSignal(""),
		AcceptanceLogQuery:    ui.NewSignal(""),
		AcceptanceSpecVersion: ui.NewSignal(0),
		DraftQuotes:           ui.NewSignalFunc(map[string][]controller.EvidenceQuote{}, nil),
		VerifyExpanded:        ui.NewSignalFunc(map[string]bool{}, nil),
		BusyKeys:              ui.NewSignalFunc(map[string]bool{}, nil),
		HandoffMenuOpen:       ui.NewSignal(false),
		HandoffMenuSessionID:  ui.NewSignal(""),
		HandoffMenuTribID:     ui.NewSignal(""),
		HandoffMenuWorker:     ui.NewSignal(""),
		HandoffLoadingList:    ui.NewSignal(false),
		HandoffBusy:           ui.NewSignal(false),
		HandoffEnvelopes:      ui.NewSignalFunc([]workflow.HandoffEnvelope{}, nil),
		HandoffLedger:         ui.NewSignalFunc[*workflow.HandoffLedger](nil, nil),
		HandoffPreviewOpen:    ui.NewSignal(false),
		HandoffPreview:        ui.NewSignalFunc[*HandoffPreviewState](nil, nil),
		HandoffTargetProfile:  ui.NewSignal(""),
		HandoffConfirmed:      ui.NewSignal(false),
		RecoveryExpanded:      ui.NewSignalFunc(map[string]bool{}, nil),
		SystemicDupOpen:       ui.NewSignal(false),
		SystemicDupBusy:       ui.NewSignal(false),
		SystemicDupQuery:      ui.NewSignal(""),
		SystemicDupRepo:       ui.NewSignal(""),
		SystemicDupAvailable:  ui.NewSignal(false),
		SystemicDupNote:       ui.NewSignal(""),
		SystemicDupError:      ui.NewSignal(""),
		SystemicDupHits:       ui.NewSignalFunc([]app.SystemicIssueHit(nil), nil),
		verifyEditors:         make(map[string]*cachedEditorEntry),
	}
}

// OpenHandoffPreview 原子装载交接预览，始终重置 HandoffConfirmed=false（由 canSubmit 放行免签场景）。
func (d *DeliveryState) OpenHandoffPreview(ps HandoffPreviewState) {
	defaultTarget := ""
	if ps.Envelope != nil {
		defaultTarget = ps.Envelope.Target.ExecutorProfile
	}
	d.HandoffPreview.Set(&ps)
	d.HandoffTargetProfile.Set(defaultTarget)
	d.HandoffConfirmed.Set(false)
	d.HandoffPreviewOpen.Set(true)
}

// UpdateHandoffPreview 在后端拒收并返回新预览时原位更新，并强制重置人工确认勾选为 false。
func (d *DeliveryState) UpdateHandoffPreview(sessionID, tribID string, preview workflow.HandoffPreview) {
	cur := d.HandoffPreview.Peek()
	if cur == nil || cur.SessionID != sessionID || cur.TribID != tribID {
		return
	}
	next := *cur
	next.Preview = preview
	d.HandoffPreview.Set(&next)
	d.HandoffConfirmed.Set(false)
}

// SetBusy 更新单条操作忙碌键。
func (d *DeliveryState) SetBusy(key string, busy bool) {
	setBoolEntry(d.BusyKeys, key, busy)
}

// AddQuote 追加一条引用来源徽标（按 ID 去重）；新增返回 true，已存在返回 false。
func (d *DeliveryState) AddQuote(laneKey string, q controller.EvidenceQuote) bool {
	cur := d.DraftQuotes.Peek()
	next := make(map[string][]controller.EvidenceQuote, len(cur)+1)
	maps.Copy(next, cur)
	list := append([]controller.EvidenceQuote(nil), cur[laneKey]...)
	for _, existing := range list {
		if existing.ID != "" && existing.ID == q.ID {
			return false
		}
	}
	list = append(list, q)
	next[laneKey] = list
	d.DraftQuotes.Set(next)
	return true
}

// PruneSessionQuotes 删除指定会话下的全部残留引用徽标。
func (d *DeliveryState) PruneSessionQuotes(sessionID string) {
	prefix := sessionID + ":"
	cur := d.DraftQuotes.Peek()
	changed := false
	next := make(map[string][]controller.EvidenceQuote, len(cur))
	for k, v := range cur {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			changed = true
			continue
		}
		next[k] = v
	}
	if changed {
		d.DraftQuotes.Set(next)
	}
}

// RemoveQuote 移除指定泳道下的单条引用徽标。
func (d *DeliveryState) RemoveQuote(laneKey, quoteID string) {
	cur := d.DraftQuotes.Peek()
	list := cur[laneKey]
	if len(list) == 0 {
		return
	}
	var filtered []controller.EvidenceQuote
	for _, q := range list {
		if q.ID != quoteID {
			filtered = append(filtered, q)
		}
	}
	next := make(map[string][]controller.EvidenceQuote, len(cur))
	maps.Copy(next, cur)
	if len(filtered) == 0 {
		delete(next, laneKey)
	} else {
		next[laneKey] = filtered
	}
	d.DraftQuotes.Set(next)
}

// ClearQuotes 清空指定泳道的引用徽标（如发送消息后）。
func (d *DeliveryState) ClearQuotes(laneKey string) {
	cur := d.DraftQuotes.Peek()
	if len(cur[laneKey]) == 0 {
		return
	}
	next := make(map[string][]controller.EvidenceQuote, len(cur))
	maps.Copy(next, cur)
	delete(next, laneKey)
	d.DraftQuotes.Set(next)
}

// ToggleVerifyExpanded 切换单条验证结果卡输出展开状态。
func (d *DeliveryState) ToggleVerifyExpanded(key string, defaultOpen bool) {
	cur := d.VerifyExpanded.Peek()
	open, ok := cur[key]
	if !ok {
		open = defaultOpen
	}
	next := cloneBoolMap(cur)
	next[key] = !open
	d.VerifyExpanded.Set(next)
}

// LogEditorFor 返回用于万行命令日志的只读 editor.State（支持虚拟化、多行拖选、Ctrl+C 与 Find）。
func (d *DeliveryState) LogEditorFor(text, label string) *editor.State {
	d.edMu.Lock()
	defer d.edMu.Unlock()
	if d.logEditor == nil || d.logEditor.content != text {
		st := &editor.State{
			Buffer:      editor.NewBuffer(text),
			ReadOnly:    true,
			LineNumbers: editor.LineNumbersOn,
			NoFolding:   true,
			Label:       label,
		}
		d.logEditor = &cachedEditorEntry{state: st, content: text}
	}
	return d.logEditor.state
}

// VerifyEditorFor 返回用于 VerifyResultCardView 输出的只读 editor.State。
func (d *DeliveryState) VerifyEditorFor(key, output string) *editor.State {
	d.edMu.Lock()
	defer d.edMu.Unlock()
	ent := d.verifyEditors[key]
	if ent == nil || ent.content != output {
		st := &editor.State{
			Buffer:      editor.NewBuffer(output),
			ReadOnly:    true,
			LineNumbers: editor.LineNumbersOn,
			NoFolding:   true,
			Label:       "验证输出:" + key,
		}
		ent = &cachedEditorEntry{state: st, content: output}
		d.verifyEditors[key] = ent
	}
	return ent.state
}
