package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
)

type tributaryVerifyTestRunner func(context.Context, proc.Spec) (proc.Result, error)

func (f tributaryVerifyTestRunner) Run(ctx context.Context, spec proc.Spec) (proc.Result, error) {
	return f(ctx, spec)
}

func newCandidateVerifyFixture(t *testing.T) (*Service, string, string) {
	t.Helper()
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		target := filepath.Join(req.WorkDir, "hello.txt")
		if err := os.WriteFile(target, []byte(req.Prompt+"\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "done"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	session, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	return svc, session.Session.ID, repo
}

func startVerifiedCandidate(t *testing.T, svc *Service, sessionID string) TributaryRecord {
	t.Helper()
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID: sessionID, Brief: "candidate A", WorkerProfile: "codex-cli",
		VerifyCommand: []string{"git", "status"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := started.View.Tributary
	if rec.LatestCommitSHA == "" || !rec.VerifyRan || !rec.VerifyPassed || rec.VerifyCommitSHA != rec.LatestCommitSHA {
		t.Fatalf("expected verified candidate A: %+v", rec)
	}
	return rec
}

func TestTributaryNewCandidateInvalidatesPreviousVerification(t *testing.T) {
	runParallel(t)
	for _, tc := range []struct {
		name string
		skip bool
	}{
		{name: "explicit-skip", skip: true},
		{name: "no-command"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, sessionID, _ := newCandidateVerifyFixture(t)
			a := startVerifiedCandidate(t, svc, sessionID)
			b, err := svc.SendTributaryMessage(t.Context(), SendTributaryMessageRequest{
				SessionID: sessionID, TributaryID: a.ID, Message: "candidate B",
				SkipAutoVerify: tc.skip,
			})
			if err != nil {
				t.Fatal(err)
			}
			r := b.View.Tributary
			if r.LatestCommitSHA == "" || r.LatestCommitSHA == a.LatestCommitSHA {
				t.Fatalf("expected a new candidate B, got %+v", r)
			}
			if r.VerifyRan || r.VerifyPassed || r.VerifyExitCode != 0 || r.VerifyCommitSHA != "" {
				t.Fatalf("new candidate inherited old verification: %+v", r)
			}
			reloaded, err := svc.InspectTributary(sessionID, a.ID)
			if err != nil {
				t.Fatal(err)
			}
			if reloaded.Tributary.VerifyRan || reloaded.Tributary.VerifyPassed {
				t.Fatalf("persisted B inherited old verification: %+v", reloaded.Tributary)
			}
			var oldEvidence bool
			for _, msg := range reloaded.Messages {
				if v := msg.VerifyResult; v != nil && v.CommitSHA == a.LatestCommitSHA && v.Passed {
					oldEvidence = true
				}
			}
			if !oldEvidence {
				t.Fatal("old candidate evidence must remain in history")
			}
		})
	}
}

func TestTributaryLateManualVerificationDoesNotOverwriteNewCandidate(t *testing.T) {
	runParallel(t)
	svc, sessionID, _ := newCandidateVerifyFixture(t)
	a := startVerifiedCandidate(t, svc, sessionID)
	started := make(chan struct{})
	release := make(chan struct{})
	svc.proc = tributaryVerifyTestRunner(func(ctx context.Context, _ proc.Spec) (proc.Result, error) {
		close(started)
		select {
		case <-release:
			return proc.Result{ExitCode: 0, Exited: true}, nil
		case <-ctx.Done():
			return proc.Result{}, ctx.Err()
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	type outcome struct {
		res RunTributaryVerifyResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		r, err := svc.RunTributaryVerify(ctx, RunTributaryVerifyRequest{
			SessionID: sessionID, TributaryID: a.ID, Command: []string{"fixture-slow-verify"},
		})
		done <- outcome{r, err}
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("manual verification never started")
	}

	if _, err := svc.RunTributaryVerify(ctx, RunTributaryVerifyRequest{
		SessionID: sessionID, TributaryID: a.ID, Command: []string{"fixture-duplicate"},
	}); err == nil {
		t.Fatal("concurrent manual verification should be rejected")
	}

	b, err := svc.SendTributaryMessage(ctx, SendTributaryMessageRequest{
		SessionID: sessionID, TributaryID: a.ID, Message: "candidate B", SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	bSHA := b.View.Tributary.LatestCommitSHA
	if bSHA == "" || bSHA == a.LatestCommitSHA {
		t.Fatalf("expected new candidate B, got %+v", b.View.Tributary)
	}
	close(release)
	var result outcome
	select {
	case result = <-done:
	case <-ctx.Done():
		t.Fatal("late verify never returned")
	}
	if result.err != nil {
		t.Fatal(result.err)
	}
	r := result.res.View.Tributary
	if r.LatestCommitSHA != bSHA || r.VerifyRan || r.VerifyPassed || r.TurnCount != 2 {
		t.Fatalf("late evidence overwrote B: %+v", r)
	}
	if result.res.Card.CommitSHA != a.LatestCommitSHA || !result.res.Card.Passed || !result.res.Card.Stale {
		t.Fatalf("historical evidence should still identify A: %+v", result.res.Card)
	}
	reloaded, err := svc.InspectTributary(sessionID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Tributary.LatestCommitSHA != bSHA || reloaded.Tributary.VerifyPassed {
		t.Fatalf("late evidence persisted over B: %+v", reloaded.Tributary)
	}
	var sawB, sawLate bool
	for _, msg := range reloaded.Messages {
		sawB = sawB || (msg.WorkerResult != nil && msg.WorkerResult.CommitSHA == bSHA)
		sawLate = sawLate || (msg.VerifyResult != nil && msg.VerifyResult.CommitSHA == a.LatestCommitSHA && strings.Join(msg.VerifyResult.Command, " ") == "fixture-slow-verify" && msg.VerifyResult.Stale)
	}
	if !sawB || !sawLate {
		t.Fatal("both the newer candidate and historical verification must remain in the history")
	}
}

func TestTributaryLegacyVerificationWithoutCandidateBindingIsNotCurrent(t *testing.T) {
	runParallel(t)
	svc, sessionID, _ := newCandidateVerifyFixture(t)
	a := startVerifiedCandidate(t, svc, sessionID)
	tribDir, err := svc.tributaryDirPath(sessionID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.VerifyCommitSHA = ""
	if err := saveTributaryRecord(tribDir, a); err != nil {
		t.Fatal(err)
	}
	reloaded, err := svc.InspectTributary(sessionID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	r := reloaded.Tributary
	if r.VerifyRan || r.VerifyPassed || strings.Contains(r.TierReason, "验证已通过") {
		t.Fatalf("legacy unbound pass must not appear current: %+v", r)
	}
	found := false
	for _, m := range reloaded.Messages {
		found = found || (m.VerifyResult != nil && m.VerifyResult.CommitSHA == a.LatestCommitSHA && m.VerifyResult.Passed)
	}
	if !found {
		t.Fatal("legacy history was lost")
	}
}
