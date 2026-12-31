package controller

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestM1InspectorDiscardSingleFlightAndExtensions(t *testing.T) {
	fb := newFakeBackend()
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var discardHits atomic.Int32
	fb.discardFn = func(_ context.Context, req app.DiscardWorkingTreeFileRequest) error {
		discardHits.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		return nil
	}
	fb.wtDiffFn = func(_ context.Context, req app.WorkingTreeDiffRequest) (app.WorkingTreeDiffResult, error) {
		return app.WorkingTreeDiffResult{Repo: req.Repo, Files: []app.WorkingTreeFile{}}, nil
	}
	fb.extFn = func() app.ExtensionCatalog {
		return app.ExtensionCatalog{Panels: []app.PanelContribution{{ID: "diff", Title: "Diff"}}}
	}

	ctrl := NewWorkbenchController(fb, ControllerCallbacks{})
	defer ctrl.Close()

	firstDone := make(chan error, 1)
	go func() {
		_, err := ctrl.DiscardWorkingTreeFile(app.DiscardWorkingTreeFileRequest{Repo: "/repo", Path: "a.go"})
		firstDone <- err
	}()
	<-started

	_, dupErr := ctrl.DiscardWorkingTreeFile(app.DiscardWorkingTreeFileRequest{Repo: "/repo", Path: "a.go"})
	var ae *app.AppError
	if !errors.As(dupErr, &ae) || ae.Code != "run_locked" {
		t.Fatalf("expected run_locked on concurrent discard of same path, got %v", dupErr)
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first DiscardWorkingTreeFile failed: %v", err)
	}
	if got := discardHits.Load(); got != 1 {
		t.Fatalf("expected DiscardWorkingTreeFile backend hit once, got %d", got)
	}
	if cat := ctrl.ListExtensions(); len(cat.Panels) != 1 || cat.Panels[0].ID != "diff" {
		t.Fatalf("unexpected extensions catalog: %+v", cat)
	}
}

func TestM1VerifyAndAcceptanceTrackedByStepTrackerAndClosed(t *testing.T) {
	fb := newFakeBackend()
	verifyStarted := make(chan struct{})
	fb.verifyTribFn = func(ctx context.Context, _ app.RunTributaryVerifyRequest) (app.RunTributaryVerifyResult, error) {
		close(verifyStarted)
		<-ctx.Done()
		return app.RunTributaryVerifyResult{}, ctx.Err()
	}
	acceptStarted := make(chan struct{})
	fb.verifyAcceptFn = func(ctx context.Context, _ app.VerifyTributaryAcceptanceRequest) (app.AcceptanceView, error) {
		close(acceptStarted)
		<-ctx.Done()
		return app.AcceptanceView{}, ctx.Err()
	}

	ctrl := NewWorkbenchController(fb, ControllerCallbacks{})

	verifyDone := make(chan error, 1)
	go func() {
		_, err := ctrl.RunTributaryVerify(app.RunTributaryVerifyRequest{SessionID: "s1", TributaryID: "t1"})
		verifyDone <- err
	}()
	<-verifyStarted
	if !ctrl.HasActiveSteps() {
		t.Fatal("expected HasActiveSteps true while RunTributaryVerify runs")
	}

	acceptDone := make(chan error, 1)
	go func() {
		_, err := ctrl.VerifyTributaryAcceptance(app.VerifyTributaryAcceptanceRequest{SessionID: "s1", TributaryID: "t2"})
		acceptDone <- err
	}()
	<-acceptStarted

	// Duplicate RunTributaryVerify on same tributary must be single-flight rejected.
	if _, err := ctrl.RunTributaryVerify(app.RunTributaryVerifyRequest{SessionID: "s1", TributaryID: "t1"}); err == nil {
		t.Fatal("expected concurrent duplicate RunTributaryVerify rejected")
	}

	ctrl.Close()
	for _, ch := range []chan error{verifyDone, acceptDone} {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatal("expected Close() to cancel tracked verify/acceptance steps")
		}
	}
}

func TestM1GuardAndRecoveryPassThroughAndReadOnlyRefresh(t *testing.T) {
	fb := newFakeBackend()
	fb.snapshots["s1"] = workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		SessionID:      "s1",
		StateVersion:   3,
		MainPhase:      workflow.PhaseIdle,
		Tributaries:    []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{},
	}

	var gotGuardReq app.ResolveGuardApprovalRequest
	fb.resolveGuardFn = func(_ context.Context, req app.ResolveGuardApprovalRequest) (app.GuardStateView, error) {
		gotGuardReq = req
		return app.GuardStateView{TributaryID: req.TributaryID, PolicyVersion: req.PolicyVersion}, nil
	}
	var gotClaimReq app.ClaimRecoveredCandidateRequest
	fb.claimFn = func(_ context.Context, req app.ClaimRecoveredCandidateRequest) (app.ReconcileTributaryResult, error) {
		gotClaimReq = req
		return app.ReconcileTributaryResult{
			View: app.TributaryView{Tributary: app.TributaryRecord{ID: req.TributaryID, SessionID: req.SessionID}},
		}, nil
	}
	var gotAbandonReq app.AbandonUnconfirmedAttemptRequest
	fb.abandonFn = func(_ context.Context, req app.AbandonUnconfirmedAttemptRequest) (app.ReconcileTributaryResult, error) {
		gotAbandonReq = req
		return app.ReconcileTributaryResult{
			View: app.TributaryView{Tributary: app.TributaryRecord{ID: req.TributaryID, SessionID: req.SessionID}},
		}, nil
	}

	var mu sync.Mutex
	var snapCount int
	ctrl := NewWorkbenchController(fb, ControllerCallbacks{
		OnSnapshot: func(workflow.SessionSnapshot) {
			mu.Lock()
			snapCount++
			mu.Unlock()
		},
	})
	defer ctrl.Close()

	_, err := ctrl.ResolveGuardApproval(app.ResolveGuardApprovalRequest{
		SessionID:     "s1",
		TributaryID:   "t1",
		ActionID:      "act-9",
		AttemptID:     "att-42",
		PolicyVersion: "pol-v2",
		Allow:         true,
	})
	if err != nil {
		t.Fatalf("ResolveGuardApproval failed: %v", err)
	}
	if gotGuardReq.ActionID != "act-9" || gotGuardReq.AttemptID != "att-42" || gotGuardReq.PolicyVersion != "pol-v2" || !gotGuardReq.Allow {
		t.Fatalf("unexpected guard request forwarded: %+v", gotGuardReq)
	}

	if _, err := ctrl.ClaimRecoveredCandidate(app.ClaimRecoveredCandidateRequest{
		SessionID: "s1", TributaryID: "t1", AttemptID: "att-42", Note: "claim",
	}); err != nil {
		t.Fatalf("ClaimRecoveredCandidate failed: %v", err)
	}
	if gotClaimReq.AttemptID != "att-42" || gotClaimReq.Note != "claim" {
		t.Fatalf("unexpected claim request forwarded: %+v", gotClaimReq)
	}

	if _, err := ctrl.AbandonUnconfirmedAttempt(app.AbandonUnconfirmedAttemptRequest{
		SessionID: "s1", TributaryID: "t1", AttemptID: "att-42", Reason: "abandon",
	}); err != nil {
		t.Fatalf("AbandonUnconfirmedAttempt failed: %v", err)
	}
	if gotAbandonReq.AttemptID != "att-42" || gotAbandonReq.Reason != "abandon" {
		t.Fatalf("unexpected abandon request forwarded: %+v", gotAbandonReq)
	}

	if got := fb.startTribHit.Load(); got != 0 {
		t.Fatalf("expected zero automatic redispatches, got %d", got)
	}
	if got := fb.resyncCalls.Load(); got != 3 {
		t.Fatalf("expected 3 read-only snapshot refreshes, got %d", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if snapCount != 3 {
		t.Fatalf("expected 3 OnSnapshot callbacks, got %d", snapCount)
	}
}

func TestM1AcceptHandoffForwardsBindingAndReturnsUpdatedPreviewOnReject(t *testing.T) {
	fb := newFakeBackend()
	var gotReq app.AcceptHandoffRequest
	updatedPreview := workflow.HandoffPreview{
		HandoffID: "h-1",
		CanAccept: false,
		Verdict:   "blocked",
		Reasons:   []string{"digest changed"},
	}
	fb.acceptHandoffFn = func(_ context.Context, req app.AcceptHandoffRequest) (app.AcceptHandoffResult, error) {
		gotReq = req
		return app.AcceptHandoffResult{Preview: updatedPreview}, errors.New("stale digest")
	}

	ctrl := NewWorkbenchController(fb, ControllerCallbacks{})
	defer ctrl.Close()

	res, err := ctrl.AcceptHandoff(app.AcceptHandoffRequest{
		SessionID:             "s1",
		TributaryID:           "t1",
		HandoffID:             "h-1",
		ExpectedContentSHA256: "sha256-deadbeef",
		ConfirmedByUser:       true,
	})
	if err == nil {
		t.Fatal("expected error when handoff accept rejected")
	}
	if gotReq.ExpectedContentSHA256 != "sha256-deadbeef" || !gotReq.ConfirmedByUser {
		t.Fatalf("expected binding fields forwarded verbatim, got %+v", gotReq)
	}
	if res.Preview.HandoffID != "h-1" || res.Preview.CanAccept || len(res.Preview.Reasons) != 1 {
		t.Fatalf("expected updated preview returned alongside error, got %+v", res.Preview)
	}
}

func TestM1EvidenceQuoteBoundsAppendAndStaleDetection(t *testing.T) {
	// > 24 lines truncation
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "line content"
	}
	longLines := EvidenceQuote{
		ID:           "q1",
		Source:       QuoteSourceLog,
		Label:        "verify",
		CandidateSHA: "abcdef1234567890",
		StartLine:    10,
		EndLine:      39,
		Snippet:      strings.Join(lines, "\n"),
	}
	formattedLines := FormatEvidenceQuote(longLines)
	if !strings.Contains(formattedLines, "已截断") {
		t.Fatalf("expected truncation marker for >24 lines, got:\n%s", formattedLines)
	}
	// Body lines should be capped at MaxQuoteLines (24) plus header and truncation marker.
	if got := strings.Count(formattedLines, "line content"); got > MaxQuoteLines {
		t.Fatalf("expected at most %d quoted lines, got %d", MaxQuoteLines, got)
	}

	// > 1200 chars (CJK rune-safe) truncation
	bigText := strings.Repeat("中", 1400)
	longChars := EvidenceQuote{
		ID:           "q2",
		Source:       QuoteSourceDiff,
		Path:         "a.go",
		CandidateSHA: "abcdef1234567890",
		Snippet:      bigText,
	}
	formattedChars := FormatEvidenceQuote(longChars)
	if !utf8.ValidString(formattedChars) {
		t.Fatal("formatted quote must remain valid UTF-8")
	}
	if !strings.Contains(formattedChars, "已截断") {
		t.Fatalf("expected truncation marker for >1200 chars")
	}
	if utf8.RuneCountInString(formattedChars) > MaxQuoteChars+160 {
		t.Fatalf("formatted quote unexpectedly large: %d runes", utf8.RuneCountInString(formattedChars))
	}

	// AppendQuoteToDraft preserves existing user text and separates with blank line.
	draft := "请先解释这段失败原因"
	next := AppendQuoteToDraft(draft, longChars)
	if !strings.HasPrefix(next, draft+"\n\n") {
		t.Fatalf("expected existing draft preserved with blank line separator, got:\n%s", next)
	}
	if got := AppendQuoteToDraft("   ", longLines); strings.HasPrefix(got, "\n") {
		t.Fatalf("expected empty draft not prefixed with blank line, got:\n%q", got)
	}

	// IsQuoteStale detects changed candidate SHA without mutating original SHA.
	orig := longChars.CandidateSHA
	if IsQuoteStale(longChars, "abcdef1234567890") {
		t.Fatal("expected matching SHA not stale")
	}
	if !IsQuoteStale(longChars, "9999999999999999") {
		t.Fatal("expected changed candidate SHA to be stale")
	}
	if longChars.CandidateSHA != orig {
		t.Fatalf("CandidateSHA mutated: got %q want %q", longChars.CandidateSHA, orig)
	}
	if IsQuoteStale(EvidenceQuote{ID: "q3"}, "9999999999999999") {
		t.Fatal("expected quote without CandidateSHA not stale")
	}

	termFormatted := FormatEvidenceQuote(EvidenceQuote{
		ID:      "qt1",
		Source:  QuoteSourceTerminal,
		Label:   "dfs-flow",
		Snippet: "FAIL TestFoo",
	})
	if !strings.Contains(termFormatted, "> [引用 终端 · dfs-flow]") {
		t.Fatalf("expected terminal quote header, got:\n%s", termFormatted)
	}
}
