package controller

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestCloseDoesNotDeadlockWithInFlightAutoDispatch(t *testing.T) {
	fb := newFakeBackend()
	fb.settings.BranchDispatchMode = app.BranchDispatchAuto
	fb.sessions["s1"] = app.SessionView{Session: app.SessionRecord{ID: "s1", Repo: "/repo"}}

	started := make(chan struct{})
	fb.startTribFn = func(ctx context.Context, _ app.StartTributaryRequest) (app.StartTributaryResult, error) {
		close(started)
		<-ctx.Done()
		return app.StartTributaryResult{}, ctx.Err()
	}
	fb.sendMsgFn = func(_ context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error) {
		msg := app.SessionMessage{
			ID:     "m1",
			Sender: "assistant",
			BranchProposals: []app.BranchProposal{
				{ID: "p-auto", Title: "自动支流", Brief: "b", WorkerProfile: "codex-cli", Status: app.ProposalStatusProposed},
			},
		}
		v := fb.sessions[req.SessionID]
		v.Messages = append(v.Messages, msg)
		fb.sessions[req.SessionID] = v
		return app.SendSessionMessageResult{View: v, Message: msg}, nil
	}

	ctrl := NewWorkbenchController(fb, ControllerCallbacks{})
	if _, err := ctrl.SendSessionMessage(app.SendSessionMessageRequest{SessionID: "s1", Message: "go"}); err != nil {
		t.Fatalf("SendSessionMessage failed: %v", err)
	}
	<-started

	closedCh := make(chan struct{})
	go func() {
		ctrl.Close()
		close(closedCh)
	}()

	select {
	case <-closedCh:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("ctrl.Close() deadlocked with in-flight autoDispatchProposals tributary")
	}
	if fb.closed.Load() != 1 {
		t.Fatalf("expected CloseSessions called once, got %d", fb.closed.Load())
	}
}

func TestLaunchBranchProposalSingleFlightAndErrorPropagation(t *testing.T) {
	fb := newFakeBackend()
	fb.sessions["s1"] = app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "/repo"},
		Messages: []app.SessionMessage{
			{
				ID:     "m1",
				Sender: "assistant",
				BranchProposals: []app.BranchProposal{
					{ID: "p1", Title: "支流1", Brief: "b1", WorkerProfile: "codex-cli", Status: app.ProposalStatusProposed},
					{ID: "p-done", Title: "已派支流", Brief: "b2", WorkerProfile: "codex-cli", Status: app.ProposalStatusLaunched, TributaryID: "missing-t"},
				},
			},
		},
	}

	gate := make(chan struct{})
	inStart := make(chan struct{}, 1)
	fb.startTribFn = func(_ context.Context, req app.StartTributaryRequest) (app.StartTributaryResult, error) {
		select {
		case inStart <- struct{}{}:
		default:
		}
		<-gate
		tv := app.TributaryView{Tributary: app.TributaryRecord{ID: "t1", SessionID: req.SessionID, Title: req.Title}}
		if req.OnStarted != nil {
			req.OnStarted(tv, fb.sessions[req.SessionID])
		}
		return app.StartTributaryResult{View: tv}, nil
	}
	fb.updatePropFn = func(string, string, string, string, string) (app.SessionView, error) {
		return app.SessionView{}, errors.New("persist proposal failed")
	}

	var errMu sync.Mutex
	var emittedErrs []*app.AppError
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{
		OnError: func(ae *app.AppError) {
			errMu.Lock()
			emittedErrs = append(emittedErrs, ae)
			errMu.Unlock()
		},
	})
	defer ctrl.Close()

	// Concurrent double launch on same proposal: second must fail with run_locked.
	firstDone := make(chan error, 1)
	go func() {
		_, err := ctrl.LaunchBranchProposal(LaunchBranchProposalRequest{SessionID: "s1", MessageID: "m1", ProposalID: "p1"})
		firstDone <- err
	}()
	<-inStart

	_, dupErr := ctrl.LaunchBranchProposal(LaunchBranchProposalRequest{SessionID: "s1", MessageID: "m1", ProposalID: "p1"})
	var ae *app.AppError
	if !errors.As(dupErr, &ae) || ae.Code != "run_locked" {
		t.Fatalf("expected run_locked on concurrent duplicate launch, got %v", dupErr)
	}
	close(gate)
	if err := <-firstDone; err != nil {
		t.Fatalf("first launch failed: %v", err)
	}
	if fb.startTribHit.Load() != 1 {
		t.Fatalf("expected StartTributary called once, got %d", fb.startTribHit.Load())
	}

	// UpdateBranchProposalStatus error must be emitted, not swallowed.
	errMu.Lock()
	foundPersistErr := false
	for _, e := range emittedErrs {
		if e != nil && e.Message == "persist proposal failed" {
			foundPersistErr = true
		}
	}
	errMu.Unlock()
	if !foundPersistErr {
		t.Fatalf("expected UpdateBranchProposalStatus error emitted, got %+v", emittedErrs)
	}

	// Already-launched proposal whose InspectTributary fails must NOT fall through to StartTributary.
	if _, err := ctrl.LaunchBranchProposal(LaunchBranchProposalRequest{SessionID: "s1", MessageID: "m1", ProposalID: "p-done"}); err == nil {
		t.Fatal("expected error when InspectTributary fails for launched proposal")
	}
	if fb.startTribHit.Load() != 1 {
		t.Fatalf("expected no second StartTributary after InspectTributary failure, got %d", fb.startTribHit.Load())
	}
}

func TestLoadSessionSnapshotRejectsOlderVersion(t *testing.T) {
	fb := newFakeBackend()
	fb.snapshots["s1"] = workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		SessionID:      "s1",
		StateVersion:   2,
		MainPhase:      workflow.PhaseIdle,
		Tributaries:    []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{},
	}
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{})
	defer ctrl.Close()

	ctrl.SeedSnapshot(workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		SessionID:      "s1",
		StateVersion:   5,
		MainPhase:      workflow.PhaseIdle,
		Tributaries:    []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{},
	})

	got, err := ctrl.LoadSessionSnapshot("s1")
	if err != nil {
		t.Fatalf("LoadSessionSnapshot failed: %v", err)
	}
	if got.StateVersion != 5 {
		t.Fatalf("expected cached StateVersion 5 preserved against stale v2, got %d", got.StateVersion)
	}
}

func TestDeleteSessionCancelsActiveTributaries(t *testing.T) {
	fb := newFakeBackend()
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{})
	defer ctrl.Close()

	tctx, _, done, ok := ctrl.steps.Start(TributaryKey("s1", "t1"))
	if !ok {
		t.Fatal("expected tributary step start ok")
	}
	defer done()

	if err := ctrl.DeleteSession("s1"); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	select {
	case <-tctx.Done():
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected DeleteSession to cancel active tributary step")
	}
}

func TestLaunchBranchProposalDoesNotOverwriteWithStaleMainView(t *testing.T) {
	fb := newFakeBackend()
	staleMV := app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "/repo"},
		Messages: []app.SessionMessage{
			{
				ID:     "m1",
				Sender: "assistant",
				BranchProposals: []app.BranchProposal{
					{ID: "p1", Title: "支流1", Brief: "b1", WorkerProfile: "codex-cli", Status: app.ProposalStatusProposed},
				},
			},
		},
	}
	fb.sessions["s1"] = staleMV

	gate := make(chan struct{})
	onStartedDone := make(chan struct{})
	fb.startTribFn = func(_ context.Context, req app.StartTributaryRequest) (app.StartTributaryResult, error) {
		tv := app.TributaryView{Tributary: app.TributaryRecord{ID: "t1", SessionID: req.SessionID, Title: req.Title}}
		if req.OnStarted != nil {
			// Pass stale main view (proposal still "proposed") fetched before OnStarted, matching app.Service.
			req.OnStarted(tv, staleMV)
		}
		close(onStartedDone)
		<-gate
		return app.StartTributaryResult{View: tv, MainView: fb.sessions[req.SessionID]}, nil
	}

	var mu sync.Mutex
	var emitted []app.SessionView
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{
		OnSessionUpdated: func(v app.SessionView) {
			mu.Lock()
			emitted = append(emitted, v)
			mu.Unlock()
		},
	})
	defer ctrl.Close()

	done := make(chan error, 1)
	go func() {
		_, err := ctrl.LaunchBranchProposal(LaunchBranchProposalRequest{SessionID: "s1", MessageID: "m1", ProposalID: "p1"})
		done <- err
	}()
	<-onStartedDone

	mu.Lock()
	if len(emitted) == 0 {
		mu.Unlock()
		t.Fatal("expected updated SessionView emitted during OnStarted")
	}
	last := emitted[len(emitted)-1]
	mu.Unlock()
	if got := last.Messages[0].BranchProposals[0]; got.Status != app.ProposalStatusLaunched || got.TributaryID != "t1" {
		t.Fatalf("stale main view reverted proposal during OnStarted: %+v (all emitted=%d)", got, len(emitted))
	}
	close(gate)
	if err := <-done; err != nil {
		t.Fatalf("LaunchBranchProposal failed: %v", err)
	}
}
