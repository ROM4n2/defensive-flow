package main

import (
	"context"
	"fmt"
	"maps"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type runtimeWiring struct {
	st     *views.UIState
	ctrl   *controller.WorkbenchController
	guard      *closeGuard
	postFn     atomic.Pointer[func(func())]
	copyTextFn func(string)
	pickDirFn  func(string) (string, error)

	mu              sync.Mutex
	targetSessionID string
	selectSeq       uint64
	closed          bool
	closeOnce       sync.Once
	wg              sync.WaitGroup

	projectSeq      atomic.Uint64
	graphSeq        atomic.Uint64
	wtDiffSeq       atomic.Uint64
	compareDiffSeq  atomic.Uint64
	commitDetailSeq atomic.Uint64
	searchSeq       atomic.Uint64
	mentionFileSeq  atomic.Uint64
	dfsSeq          atomic.Uint64
	dfsTomlSeq      atomic.Uint64
	dfsMu           sync.Mutex
	dfsInFlight     bool
	dfsDirty        bool
	dfsDirtyRepo    string
	dfsDirtyEpoch   uint64
	acceptSeq       atomic.Uint64
	acceptLogSeq    atomic.Uint64
	handoffListSeq  atomic.Uint64
	handoffModalSeq atomic.Uint64
	agentsSeq       atomic.Uint64
	agentsInFlight  atomic.Int32
	diagSeq         atomic.Uint64
	diagInFlight    atomic.Int32
	themeSeq        atomic.Uint64
	themeInFlight   atomic.Int32
	controlsSeq     atomic.Uint64
	controlsOpSeq   atomic.Uint64
	voiceGen        atomic.Uint64
	voiceMu         sync.Mutex
	activeRecID     string
	voiceTickStop   func()
	speechDLcancel  context.CancelFunc
	themePersistMu  sync.Mutex
	termMu            sync.Mutex
	termSeq           atomic.Uint64
	termQuoteSeq      atomic.Uint64
	newTermPaneFn     func(cfg terminalPaneConfig) (views.TerminalPane, error)
	newConnTermPaneFn func(conn app.InteractiveViewerConn, onToggleDrawer func()) (views.TerminalPane, error)
	termUnsubs        map[string]func()

	queueSeq             atomic.Uint64
	draftStashSeq        atomic.Uint64
	steerBypassPause     sync.Map
	attSeq               atomic.Uint64
	notifyTurnSeq        atomic.Uint64
	pasteDedup           *controller.PasteDeduplicator
	readClipboardImageFn func() []byte
	readClipboardFilesFn func() ([]string, error)
	pickAttachmentsFn    func(title string) ([]string, error)
	notifyCoord          *controller.NotificationCoordinator
	notifier             desktopNotifier
	notifyMu             sync.Mutex
	permBaselineSeen     map[string]bool
	lastTribNotifySig    map[string]string

	inputHistory          *controller.InputHistory
	lastFocusRefreshNs    atomic.Int64
	captureWindowBoundsFn func() workflow.WindowLayoutConfig
	layoutPersistOnce     sync.Once
	skipLayoutPersist     bool
	navRT                 navRuntime
	sessionSearchRT       sessionSearchRuntime
	saveFileFn            func(title, defaultName string) (string, error)
	openExternalURLFn     func(safeURL string)
	pendingLineMu         sync.Mutex
	pendingLineKey        string
	pendingLineNum        int
	quota                 *quotaRuntime
	sideChat              *SideChatWiringBundle
}

func (w *runtimeWiring) resetInspectorForRepo(repo string) {
	w.resetReviewAndPRForRepo()
	w.graphSeq.Add(1)
	w.wtDiffSeq.Add(1)
	w.compareDiffSeq.Add(1)
	w.commitDetailSeq.Add(1)
	w.searchSeq.Add(1)
	w.mentionFileSeq.Add(1)
	w.dfsSeq.Add(1)
	w.dfsMu.Lock()
	w.dfsDirty = false
	w.dfsDirtyRepo = ""
	w.dfsDirtyEpoch = 0
	w.dfsMu.Unlock()
	w.dfsTomlSeq.Add(1)
	w.st.ResetMentionFiles(repo)
	w.st.DFS.ResetForRepo(repo)
	w.st.ReviewQueue.Reset()
	w.st.Inspector.ResetForRepo(repo)
}

func newRuntimeWiring(st *views.UIState, guard *closeGuard, initialPost func(func())) *runtimeWiring {
	w := &runtimeWiring{
		st:           st,
		guard:        guard,
		pasteDedup:   controller.NewPasteDeduplicator(controller.DefaultPasteDedupWindow, nil),
		notifyCoord:  controller.NewNotificationCoordinator(),
		inputHistory: controller.NewInputHistory(),
		navRT:        navRuntime{nav: controller.NewNavHistory()},
	}
	if initialPost != nil {
		fn := initialPost
		w.postFn.Store(&fn)
	}
	w.initMarkdownOptions()
	w.quota = newQuotaRuntime(w, st.Quota)
	return w
}

func (w *runtimeWiring) setPost(fn func(func())) {
	if fn == nil {
		return
	}
	cp := fn
	w.postFn.Store(&cp)
	if w.ctrl != nil {
		w.ctrl.SetPost(w.post)
	}
}

func (w *runtimeWiring) post(fn func()) {
	if fn == nil || w.isClosed() {
		return
	}
	if p := w.postFn.Load(); p != nil && *p != nil {
		(*p)(fn)
		return
	}
	fn()
}

func (w *runtimeWiring) runAsync(fn func()) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.wg.Add(1)
	w.mu.Unlock()
	go func() {
		defer w.wg.Done()
		defer func() {
			if r := recover(); r != nil && w.ctrl != nil {
				msg := views.RedactSensitiveText(fmt.Sprint(r))
				stack := views.RedactSensitiveText(string(debug.Stack()))
				w.ctrl.RecordClientDiag("runtime.async_panic", "async_error", msg, stack)
			}
		}()
		fn()
	}()
}

func (w *runtimeWiring) isClosed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closed
}

func (w *runtimeWiring) setTargetSession(id string) {
	w.mu.Lock()
	w.targetSessionID = id
	w.mu.Unlock()
}

func (w *runtimeWiring) beginSelect(target string) uint64 {
	w.mu.Lock()
	w.selectSeq++
	w.targetSessionID = target
	seq := w.selectSeq
	w.mu.Unlock()
	return seq
}

func (w *runtimeWiring) reserveSelect() uint64 {
	w.mu.Lock()
	w.selectSeq++
	seq := w.selectSeq
	w.mu.Unlock()
	return seq
}

func (w *runtimeWiring) claimTargetIfSeq(seq uint64, target string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.selectSeq != seq {
		return false
	}
	w.targetSessionID = target
	return true
}

func (w *runtimeWiring) isCurrentSeq(seq uint64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.selectSeq == seq
}

func (w *runtimeWiring) clearTargetIfMatch(sessionID string) (uint64, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.targetSessionID != sessionID {
		return 0, false
	}
	w.selectSeq++
	w.targetSessionID = ""
	return w.selectSeq, true
}

func (w *runtimeWiring) targetSession() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.targetSessionID
}

func (w *runtimeWiring) close() {
	w.closeOnce.Do(func() {
		w.mu.Lock()
		w.closed = true
		w.mu.Unlock()
		w.cancelActiveVoice()
		w.cancelSpeechDownload()
		w.cancelSessionSearch()
		w.persistCurrentLayout()
		w.closeAllTerminals()
		if w.notifier != nil {
			w.notifier.CloseAll()
		}
		if w.sideChat != nil && w.sideChat.Controller != nil {
			w.sideChat.Controller.Close()
		}
		if w.ctrl != nil {
			w.ctrl.Close()
		}
		w.wg.Wait()
	})
}

func (w *runtimeWiring) callbacks(pickDir func(title string) (string, error), pickEnv ...func(title string) (string, error)) controller.ControllerCallbacks {
	var pickEnvelope func(title string) (string, error)
	if len(pickEnv) > 0 {
		pickEnvelope = pickEnv[0]
	}
	return controller.ControllerCallbacks{
		Post:             w.post,
		PickDirectory:    pickDir,
		PickEnvelopeFile: pickEnvelope,
		OnProjects: func(res app.ListProjectsResult) {
			w.st.LoadingProjects.Set(false)
			w.st.Projects.Set(res.Projects)
			w.st.ArchivedProjects.Set(res.ArchivedProjects)
			w.syncSidebarExternalSessions()
		},
		OnSessions: func(list []app.SessionSummary) {
			w.st.Sessions.Set(list)
		},
		OnAgents: func(agents []app.AgentAvailability) {
			if w.agentsSeq.Load() > 0 {
				return
			}
			w.st.Agents.Set(agents)
			if w.st.WorkerProfile.Peek() == "" {
				for _, a := range agents {
					if a.Profile.SupportsRole("builder") {
						w.st.WorkerProfile.Set(a.Profile.ID)
						break
					}
				}
			}
		},
		OnSettings: func(ws app.WorkbenchSettings) {
			w.applySettingsCallback(ws)
		},
		OnSessionUpdated: func(v app.SessionView) {
			target := w.targetSession()
			if target == "" || v.Session.ID != target {
				return
			}
			cur := w.st.ActiveSession.Peek()
			cp := v
			w.st.ActiveSession.Set(&cp)
			if cur == nil || cur.Session.ID != v.Session.ID || w.st.SelectedProfile.Peek() == "" {
				w.st.SelectedProfile.Set(v.Session.ProfileID)
			}
		},
		OnTributaryUpdated: func(tv app.TributaryView) {
			target := w.targetSession()
			if target == "" || tv.Tributary.SessionID != target {
				return
			}
			prev := w.st.TributaryViews.Peek()
			next := make(map[string]app.TributaryView, len(prev)+1)
			maps.Copy(next, prev)
			next[tv.Tributary.ID] = tv
			w.st.TributaryViews.Set(next)
			w.notifyTributaryUpdate(tv)
		},
		OnLaneStream: func(laneKey string, ls controller.LaneStreamState) {
			w.st.SetLaneStream(laneKey, ls)
		},
		OnSnapshot: func(snap workflow.SessionSnapshot) {
			target := w.targetSession()
			if target == "" || snap.SessionID != target {
				return
			}
			w.st.Snapshot.Set(snap)
		},
		OnControlsUpdated:       w.applyControlsUpdate,
		OnPermissionsUpdated:    w.applyPermissionsUpdate,
		OnAllPermissionsUpdated: w.applyAllPermissionsUpdate,
		OnError: func(ae *app.AppError) {
			w.st.LastError.Set(ae)
		},
		OnNotice: func(msg string) {
			w.st.StatusNotice.Set(msg)
		},
	}
}
