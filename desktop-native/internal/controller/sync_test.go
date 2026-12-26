package controller

import (
	"context"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestBackendInterfaceMatchesAppService(t *testing.T) {
	var _ Backend = (*app.Service)(nil)
}

func TestControllerStateSyncGapResyncAndClose(t *testing.T) {
	fb := newFakeBackend()
	fb.sessions["s1"] = app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "/repo"}}
	fb.snapshots["s1"] = workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		SessionID:      "s1",
		StateVersion:   1,
		MainPhase:      workflow.PhaseIdle,
		Tributaries:    []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{},
	}
	fb.resyncGate = make(chan struct{})

	var mu sync.Mutex
	var snaps []workflow.SessionSnapshot
	var streams []LaneStreamState
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{
		OnSnapshot: func(s workflow.SessionSnapshot) {
			mu.Lock()
			snaps = append(snaps, s)
			mu.Unlock()
		},
		OnLaneStream: func(_ string, st LaneStreamState) {
			mu.Lock()
			streams = append(streams, st)
			mu.Unlock()
		},
	})
	ctrl.SeedSnapshot(fb.snapshots["s1"])
	if _, err := ctrl.InspectSession("s1"); err != nil {
		t.Fatalf("InspectSession failed: %v", err)
	}

	fb.mu.Lock()
	ch := fb.deltaChans["s1"]
	fb.mu.Unlock()

	// Sequential delta v2 applied in order via workflow.ApplyStateDelta.
	ch <- workflow.StateDeltaEvent{
		SessionID:    "s1",
		StateVersion: 2,
		Kind:         workflow.StateDeltaTributaryChanged,
		TributaryID:  "t1",
		Tributary:    &workflow.TributarySnapshot{TributaryID: "t1", Title: "T1"},
	}
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(snaps) >= 1 && snaps[len(snaps)-1].StateVersion == 2
	})

	// Update server snapshot to v5 and send two gap deltas (v4, v5) while resync is gated.
	fb.mu.Lock()
	fb.snapshots["s1"] = workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		SessionID:      "s1",
		StateVersion:   5,
		MainPhase:      workflow.PhaseIdle,
		Tributaries:    []workflow.TributarySnapshot{{TributaryID: "t1", Title: "T1-fresh"}},
		PendingActions: []workflow.PendingAction{},
	}
	fb.mu.Unlock()

	ch <- workflow.StateDeltaEvent{SessionID: "s1", StateVersion: 4, Kind: workflow.StateDeltaTributaryChanged}
	ch <- workflow.StateDeltaEvent{SessionID: "s1", StateVersion: 5, Kind: workflow.StateDeltaTributaryChanged}
	waitFor(t, func() bool { return fb.resyncCalls.Load() == 1 })
	time.Sleep(25 * time.Millisecond)
	if got := fb.resyncCalls.Load(); got != 1 {
		t.Fatalf("expected single-flight resync count 1, got %d", got)
	}
	if got := fb.startTribHit.Load(); got != 0 {
		t.Fatalf("expected zero tributary dispatches on resync, got %d", got)
	}
	close(fb.resyncGate)

	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(snaps) >= 2 && snaps[len(snaps)-1].StateVersion == 5
	})

	// Stream delta aggregation checks.
	ctrl.applyLaneDelta(app.SessionDeltaEvent{SessionID: "s1", LaneID: "main", MessageID: "m1", Kind: "thinking", Delta: "想"})
	ctrl.applyLaneDelta(app.SessionDeltaEvent{SessionID: "s1", LaneID: "main", MessageID: "m1", Kind: "text_delta", Delta: "你好"})
	ctrl.applyLaneDelta(app.SessionDeltaEvent{SessionID: "s1", LaneID: "main", MessageID: "m1", Kind: "tool_call", Title: "read_file", Path: "a.go"})
	ctrl.applyLaneDelta(app.SessionDeltaEvent{SessionID: "s1", LaneID: "main", MessageID: "m1", Kind: "done"})
	mu.Lock()
	if len(streams) != 4 || streams[2].Text != "你好" || len(streams[2].Tools) != 1 || !streams[3].Done {
		t.Fatalf("unexpected lane stream updates: %+v", streams)
	}
	mu.Unlock()

	// Idempotent Close stops subscription and waits for goroutines.
	before := runtime.NumGoroutine()
	ctrl.Close()
	ctrl.Close()
	if fb.unsubCalls.Load() != 1 {
		t.Fatalf("expected unsub called once, got %d", fb.unsubCalls.Load())
	}
	if fb.closed.Load() != 1 {
		t.Fatalf("expected CloseSessions called once, got %d", fb.closed.Load())
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Logf("goroutines before=%d after=%d", before, after)
	}
}

func TestProposalsLaunchDismissIdempotentAndAutoDispatch(t *testing.T) {
	fb := newFakeBackend()
	fb.sessions["s1"] = app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "/repo", ProfileID: "claude-code"},
		Messages: []app.SessionMessage{
			{
				ID:     "m1",
				Sender: "assistant",
				BranchProposals: []app.BranchProposal{
					{ID: "p1", Title: "支流一", Brief: "任务一", WorkerProfile: "codex-cli", Status: app.ProposalStatusProposed},
					{ID: "p2", Title: "支流二", Brief: "任务二", WorkerProfile: "codex-cli", Status: app.ProposalStatusProposed},
				},
			},
		},
	}
	var seq int
	fb.startTribFn = func(_ context.Context, req app.StartTributaryRequest) (app.StartTributaryResult, error) {
		fb.mu.Lock()
		seq++
		id := "trib-" + string(rune('a'+seq-1))
		tv := app.TributaryView{Tributary: app.TributaryRecord{ID: id, SessionID: req.SessionID, Title: req.Title, Status: "completed"}}
		fb.tributaries[id] = tv
		mv := fb.sessions[req.SessionID]
		fb.mu.Unlock()
		if req.OnStarted != nil {
			req.OnStarted(tv, mv)
		}
		return app.StartTributaryResult{View: tv, MainView: mv}, nil
	}

	ctrl := NewWorkbenchController(fb, ControllerCallbacks{})
	defer ctrl.Close()

	// Manual launch + idempotent second call.
	res1, err := ctrl.LaunchBranchProposal(LaunchBranchProposalRequest{SessionID: "s1", MessageID: "m1", ProposalID: "p1"})
	if err != nil || res1.View.Tributary.ID == "" {
		t.Fatalf("first launch failed: %v %+v", err, res1)
	}
	res2, err := ctrl.LaunchBranchProposal(LaunchBranchProposalRequest{SessionID: "s1", MessageID: "m1", ProposalID: "p1"})
	if err != nil || res2.View.Tributary.ID != res1.View.Tributary.ID {
		t.Fatalf("idempotent relaunch failed: %v %+v", err, res2)
	}
	if fb.startTribHit.Load() != 1 {
		t.Fatalf("expected StartTributary called once, got %d", fb.startTribHit.Load())
	}

	// Dismiss updates status to dismissed.
	updated, err := ctrl.DismissBranchProposal(DismissBranchProposalRequest{SessionID: "s1", MessageID: "m1", ProposalID: "p2"})
	if err != nil || updated.Messages[0].BranchProposals[1].Status != app.ProposalStatusDismissed {
		t.Fatalf("dismiss failed: %v %+v", err, updated)
	}

	// BranchDispatchAuto triggers concurrent dispatch on SendSessionMessage.
	fb.mu.Lock()
	fb.settings.BranchDispatchMode = app.BranchDispatchAuto
	fb.mu.Unlock()
	autoProps := []app.BranchProposal{
		{ID: "ap1", Title: "自动1", Brief: "b1", WorkerProfile: "codex-cli", Status: app.ProposalStatusProposed},
		{ID: "ap2", Title: "自动2", Brief: "b2", WorkerProfile: "codex-cli", Status: app.ProposalStatusProposed},
	}
	fb.sendMsgFn = func(_ context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
		fb.mu.Lock()
		v := fb.sessions[req.SessionID]
		msg := app.SessionMessage{ID: "m2", Sender: "assistant", BranchProposals: autoProps}
		v.Messages = append(v.Messages, msg)
		fb.sessions[req.SessionID] = v
		fb.mu.Unlock()
		return app.SendSessionMessageResult{View: v, Message: msg}, nil
	}
	if _, err := ctrl.SendSessionMessage(app.SendSessionMessageRequest{SessionID: "s1", Message: "派发两条"}); err != nil {
		t.Fatalf("SendSessionMessage failed: %v", err)
	}
	waitFor(t, func() bool { return fb.startTribHit.Load() == 3 })
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}
