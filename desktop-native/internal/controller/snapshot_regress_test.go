package controller

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestM2AcceptHandoffTrackedByStepTrackerAndEmitsViewOnTurnError(t *testing.T) {
	fb := newFakeBackend()
	started := make(chan struct{})
	gate := make(chan struct{})
	var ctxErr atomicErr
	fb.acceptHandoffFn = func(ctx context.Context, _ app.AcceptHandoffRequest) (app.AcceptHandoffResult, error) {
		close(started)
		select {
		case <-ctx.Done():
			ctxErr.Store(ctx.Err())
			return app.AcceptHandoffResult{
				View: &app.TributaryView{Tributary: app.TributaryRecord{ID: "t1", SessionID: "s1", Status: "cancelled"}},
			}, ctx.Err()
		case <-gate:
			return app.AcceptHandoffResult{
				View: &app.TributaryView{Tributary: app.TributaryRecord{ID: "t1", SessionID: "s1", Status: "error"}},
			}, errors.New("post-accept turn failed")
		}
	}

	var mu sync.Mutex
	var tribUpdated []string
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{
		OnTributaryUpdated: func(tv app.TributaryView) {
			mu.Lock()
			tribUpdated = append(tribUpdated, tv.Tributary.ID+":"+tv.Tributary.Status)
			mu.Unlock()
		},
	})
	defer ctrl.Close()

	// 1. DeleteSession must cancel in-flight AcceptHandoff tracked by StepTracker.
	done1 := make(chan error, 1)
	go func() {
		_, err := ctrl.AcceptHandoff(app.AcceptHandoffRequest{SessionID: "s1", TributaryID: "t1", HandoffID: "h1"})
		done1 <- err
	}()
	<-started
	if !ctrl.HasActiveSteps() {
		t.Fatal("expected AcceptHandoff to register active step in StepTracker")
	}
	if err := ctrl.DeleteSession("s1"); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	select {
	case <-done1:
	case <-time.After(time.Second):
		t.Fatal("AcceptHandoff was not cancelled by DeleteSession")
	}
	if ctxErr.Load() == nil {
		t.Fatal("expected AcceptHandoff context cancelled")
	}
	mu.Lock()
	if len(tribUpdated) == 0 || tribUpdated[len(tribUpdated)-1] != "t1:cancelled" {
		mu.Unlock()
		t.Fatalf("expected tributary view emitted even when AcceptHandoff returned error, got %v", tribUpdated)
	}
	mu.Unlock()
}

type atomicErr struct {
	mu  sync.Mutex
	err error
}

func (a *atomicErr) Store(err error) { a.mu.Lock(); a.err = err; a.mu.Unlock() }
func (a *atomicErr) Load() error     { a.mu.Lock(); defer a.mu.Unlock(); return a.err }

func TestM2QuoteDynamicBacktickFence(t *testing.T) {
	q := EvidenceQuote{
		ID:      "q-fence",
		Source:  QuoteSourceDiff,
		Path:    "README.md",
		Snippet: "before\n```go\nfmt.Println(1)\n```\nafter",
	}
	out := FormatEvidenceQuote(q)
	if !strings.Contains(out, "````text\n") || !strings.HasSuffix(out, "\n````") {
		t.Fatalf("expected 4-backtick fence when snippet contains triple backticks, got:\n%s", out)
	}
}
