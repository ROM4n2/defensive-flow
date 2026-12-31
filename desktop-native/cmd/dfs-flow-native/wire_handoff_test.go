package main

import (
	"context"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestWireM3AcceptHandoffSkipsInspectWhenSessionSwitched(t *testing.T) {
	base := newWireFakeBackend()
	base.sessions["s1"] = app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "D:/r"}}
	var inspected []string
	var mu sync.Mutex
	fb := &handoffInspectSpy{
		wireFakeBackend: base,
		onInspect: func(id string) {
			mu.Lock()
			inspected = append(inspected, id)
			mu.Unlock()
		},
	}

	var qMu sync.Mutex
	var queue []func()
	postUI := func(fn func()) { qMu.Lock(); queue = append(queue, fn); qMu.Unlock() }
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
	w := newRuntimeWiring(st, &closeGuard{}, postUI)
	w.setTargetSession("s2") // user switched away from s1 before acceptHandoff completed
	w.ctrl = controller.NewWorkbenchController(fb, w.callbacks(nil))
	defer w.close()

	w.acceptHandoffAsync("s1", "t1", "h1", "", "codex-cli", true, "sha")
	waitCond(t, func() bool {
		drain()
		return !st.Delivery.HandoffBusy.Peek()
	})
	w.wg.Wait()
	drain()

	mu.Lock()
	defer mu.Unlock()
	if len(inspected) != 0 {
		t.Fatalf("acceptHandoffAsync must not call InspectSession after target switch, got %v", inspected)
	}
}

type handoffInspectSpy struct {
	*wireFakeBackend
	onInspect func(string)
}

func (s *handoffInspectSpy) InspectSession(id string) (app.SessionView, error) {
	if s.onInspect != nil {
		s.onInspect(id)
	}
	return s.wireFakeBackend.InspectSession(id)
}

func (s *handoffInspectSpy) AcceptHandoffEnvelope(context.Context, app.AcceptHandoffRequest) (app.AcceptHandoffResult, error) {
	return app.AcceptHandoffResult{}, nil
}
