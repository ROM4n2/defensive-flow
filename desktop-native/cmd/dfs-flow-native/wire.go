package main

import (
	"encoding/json"
	"maps"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type runtimeWiring struct {
	st     *views.UIState
	ctrl   *controller.WorkbenchController
	guard  *closeGuard
	postFn atomic.Pointer[func(func())]

	mu              sync.Mutex
	targetSessionID string
	selectSeq       uint64
	closed          bool
	closeOnce       sync.Once
	wg              sync.WaitGroup

	projectSeq atomic.Uint64
}

func newRuntimeWiring(st *views.UIState, guard *closeGuard, initialPost func(func())) *runtimeWiring {
	w := &runtimeWiring{st: st, guard: guard}
	if initialPost != nil {
		fn := initialPost
		w.postFn.Store(&fn)
	}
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
		if w.ctrl != nil {
			w.ctrl.Close()
		}
		w.wg.Wait()
	})
}

func (w *runtimeWiring) callbacks(pickDir func(title string) (string, error)) controller.ControllerCallbacks {
	return controller.ControllerCallbacks{
		Post:          w.post,
		PickDirectory: pickDir,
		OnProjects: func(res app.ListProjectsResult) {
			w.st.LoadingProjects.Set(false)
			w.st.Projects.Set(res.Projects)
		},
		OnSessions: func(list []app.SessionSummary) {
			w.st.Sessions.Set(list)
		},
		OnAgents: func(agents []app.AgentAvailability) {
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
		OnSessionUpdated: func(v app.SessionView) {
			if w.targetSession() != v.Session.ID {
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
		},
		OnLaneStream: func(laneKey string, ls controller.LaneStreamState) {
			w.st.SetLaneStream(laneKey, ls)
		},
		OnSnapshot: func(snap workflow.SessionSnapshot) {
			if snap.SessionID != w.targetSession() {
				return
			}
			w.st.Snapshot.Set(snap)
		},
		OnError: func(ae *app.AppError) {
			w.st.LastError.Set(ae)
		},
		OnNotice: func(msg string) {
			w.st.StatusNotice.Set(msg)
		},
	}
}

func seedSelfTestState(st *views.UIState) error {
	var sv app.SessionView
	raw := `{
		"session":{"id":"sess-selftest","repo":"D:/sample/dfs-flow","repo_name":"dfs-flow","title":"Wave M1 自检","profile_id":"claude-code"},
		"runtime_status":{"turns":1,"containment":{"mode":"tool-policy","sandbox":"read-only","mcp_attached":true}},
		"tributaries":[{
			"id":"t-1","session_id":"sess-selftest","title":"核心控制器","worker_profile":"codex-cli","status":"running",
			"worktree_path":"D:/sample/wt-t1","worktree_branch":"dfs-flow/t-1",
			"acceptance":{"has_spec":true,"has_evidence":true,"counts":{"passed":2,"failed":0}}
		}],
		"messages":[
			{"id":"m1","sender":"user","content":"开始原生桌面自检"},
			{"id":"m2","sender":"assistant","profile_id":"claude-code","content":"**自检正常**：主河道与流式 Markdown 已挂载。","thinking":"验证组件树","tools":[{"kind":"tool_call","title":"probe","status":"ok"}]}
		]
	}`
	if err := json.Unmarshal([]byte(raw), &sv); err != nil {
		return err
	}
	var agents []app.AgentAvailability
	if err := json.Unmarshal([]byte(`[
		{"profile":{"id":"claude-code","roles":["planner"]},"available":true},
		{"profile":{"id":"codex-cli","roles":["builder"]},"available":true}
	]`), &agents); err != nil {
		return err
	}
	st.Projects.Set([]app.ProjectGroup{{Repo: sv.Session.Repo, RepoName: sv.Session.RepoName, Registered: true}})
	st.Sessions.Set([]app.SessionSummary{{ID: sv.Session.ID, Repo: sv.Session.Repo, RepoName: sv.Session.RepoName, Title: sv.Session.Title, ProfileID: sv.Session.ProfileID, UpdatedAt: time.Now()}})
	st.Agents.Set(agents)
	st.SelectedProfile.Set("claude-code")
	st.WorkerProfile.Set("codex-cli")
	st.ActiveSession.Set(&sv)
	st.Snapshot.Set(workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion, SessionID: sv.Session.ID,
		StateVersion: 1, MainPhase: workflow.PhaseIdle,
		Tributaries: []workflow.TributarySnapshot{}, PendingActions: []workflow.PendingAction{},
	})
	st.SetLaneStream("sess-selftest:main", controller.LaneStreamState{
		SessionID: sv.Session.ID, LaneID: "main", MessageID: "live-st", ProfileID: "claude-code",
		Text: "流式 **中文** 自检\n```go\npackage main",
	})
	return nil
}
