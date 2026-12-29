package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type controlsWireBackend struct {
	*wireFakeBackend
	mu         sync.Mutex
	warmCalls  []string
	warmBlock  chan struct{}
	warmDelay  map[string]chan struct{}
	warmSnap   map[string]workflow.SessionControlsSnapshot
	setOptErr  error
	setOptSnap workflow.SessionControlsSnapshot
	callCount  atomic.Int32
	respReqID  string
	respOptID  string
	respCancel bool
}

func (b *controlsWireBackend) WarmSessionControls(_ context.Context, sid, lane, _ string) (workflow.SessionControlsSnapshot, error) {
	b.callCount.Add(1)
	b.mu.Lock()
	b.warmCalls = append(b.warmCalls, sid+":"+lane)
	gate := b.warmDelay[sid]
	snap := b.warmSnap[sid]
	b.mu.Unlock()
	if gate != nil {
		<-gate
	}
	return snap, nil
}

func (b *controlsWireBackend) SetSessionConfigOption(_ context.Context, _, _, _, _ string) (workflow.SessionControlsSnapshot, error) {
	if b.setOptErr != nil {
		return workflow.SessionControlsSnapshot{}, b.setOptErr
	}
	return b.setOptSnap, nil
}

func (b *controlsWireBackend) RespondPermission(reqID, optionID string, cancelled bool) error {
	b.mu.Lock()
	b.respReqID = reqID
	b.respOptID = optionID
	b.respCancel = cancelled
	b.mu.Unlock()
	return nil
}

func TestWireControlsWarmOrderingAndRollback(t *testing.T) {
	fb := newWireFakeBackend()
	fb.sessions["s1"] = app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "D:/repo/a", ProfileID: "agy-acp"}}
	fb.sessions["s2"] = app.SessionView{Session: app.SessionRecord{ID: "s2", Repo: "D:/repo/a", ProfileID: "opencode-acp"}}
	b := &controlsWireBackend{
		wireFakeBackend: fb,
		warmDelay: map[string]chan struct{}{
			"s1": make(chan struct{}),
		},
		warmSnap: map[string]workflow.SessionControlsSnapshot{
			"s1": {SessionKey: "s1", ProfileID: "agy-acp", Connected: true, Commands: []workflow.SlashCommand{{Name: "old-cmd", Source: "agent"}}},
			"s2": {SessionKey: "s2", ProfileID: "opencode-acp", Connected: true, Commands: []workflow.SlashCommand{{Name: "review", Source: "agent"}}},
		},
	}

	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) {
		qMu.Lock()
		queue = append(queue, fn)
		qMu.Unlock()
	}
	drain := func() {
		for {
			qMu.Lock()
			if len(queue) == 0 {
				qMu.Unlock()
				return
			}
			fns := queue
			queue = nil
			qMu.Unlock()
			for _, fn := range fns {
				fn()
			}
		}
	}

	st := views.NewUIState()
	guard := &closeGuard{}
	w := newRuntimeWiring(st, guard, postUI)
	w.ctrl = controller.NewWorkbenchController(b, w.callbacks(nil))
	defer w.close()
	defer w.ctrl.Close()

	acts := w.actions()
	acts.OnSelectSession("s1")
	acts.OnSelectSession("s2")
	drain()

	waitCond(t, func() bool {
		drain()
		cur := st.Controls.Snapshot.Peek()
		return cur.Connected && cur.ProfileID == "opencode-acp"
	})
	// Release slow s1 warm response; stale s1 must NOT overwrite s2.
	close(b.warmDelay["s1"])
	time.Sleep(40 * time.Millisecond)
	drain()

	cur := st.Controls.Snapshot.Peek()
	if !cur.Connected || cur.ProfileID != "opencode-acp" || len(cur.Commands) != 1 || cur.Commands[0].Name != "review" {
		t.Fatalf("stale s1 overwrote s2 controls: %+v", cur)
	}

	// Failed SetSessionConfigOption rolls back previous snapshot.
	b.setOptErr = errors.New("busy")
	acts.OnSetConfigOption("model", "bad-model")
	waitCond(t, func() bool {
		drain()
		return !st.Controls.Busy.Peek() && st.Controls.Error.Peek() != ""
	})
	if got := st.Controls.Snapshot.Peek(); got.ProfileID != "opencode-acp" || len(got.Commands) != 1 {
		t.Fatalf("expected rollback to previous snapshot on error, got %+v", got)
	}

	// Stale profile notification on the same session/lane must be ignored.
	w.applyControlsUpdate("s2", "main", workflow.SessionControlsSnapshot{
		SessionKey: "s2",
		LaneID:     "main",
		ProfileID:  "agy-acp",
		Connected:  true,
	})
	if got := st.Controls.Snapshot.Peek(); got.ProfileID != "opencode-acp" {
		t.Fatalf("expected stale profile controls update ignored, got %+v", got)
	}

	// Cross-session permission update is ignored; active session update applies and responds.
	w.applyPermissionsUpdate("s1", []workflow.PermissionPrompt{{RequestID: "perm-stale", SessionKey: "s1", Title: "stale"}})
	if len(st.Controls.PendingPermissions.Peek()) != 0 {
		t.Fatalf("expected stale session permission update ignored")
	}
	w.applyPermissionsUpdate("s2", []workflow.PermissionPrompt{{RequestID: "perm-ok", SessionKey: "s2", Title: "edit"}})
	if got := st.Controls.PendingPermissions.Peek(); len(got) != 1 || got[0].RequestID != "perm-ok" {
		t.Fatalf("expected active session permission update applied, got %+v", got)
	}
	acts.OnRespondPermission("perm-ok", "allow-once", false)
	waitCond(t, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.respReqID == "perm-ok" && b.respOptID == "allow-once" && !b.respCancel
	})
}
