package bridge

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestBridgeTributaryCancelReKeysUnifiedActiveKey(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	t.Setenv("DFS_FLOW_SESSIONS_DIR", filepath.Join(base, "sessions"))

	wb, _, _ := newContractService(t)
	ctx, cancel := context.WithCancelCause(context.Background())
	entry := &activeStep{cancel: cancel, done: make(chan struct{})}
	defer close(entry.done)

	const (
		sessID = "sess-demo01"
		tribID = "trib-abc123"
	)
	key := "session:" + sessID + ":trib:" + tribID
	wb.mu.Lock()
	wb.active[key] = entry
	wb.mu.Unlock()
	defer func() {
		wb.mu.Lock()
		delete(wb.active, key)
		wb.mu.Unlock()
	}()

	resp := wb.CancelTributaryTurn(sessID, tribID)
	if !resp.Cancelled {
		t.Fatalf("expected CancelTributaryTurn to cancel active first-turn key %q", key)
	}
	if ctx.Err() == nil {
		t.Fatalf("expected context to be cancelled via unified key %q", key)
	}
}

func TestBridgeTributaryValidationErrors(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	t.Setenv("DFS_FLOW_SESSIONS_DIR", filepath.Join(base, "sessions"))

	wb, _, _ := newContractService(t)
	repo, _, _ := makeDesktopFixture(t)
	created := wb.CreateSession(app.CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if created.Error != nil || created.Session == nil {
		t.Fatalf("CreateSession failed: %+v", created.Error)
	}
	sessID := created.Session.Session.ID

	badStart := wb.StartTributary(app.StartTributaryRequest{SessionID: sessID, Brief: "   "})
	if badStart.Error == nil || badStart.Error.Code != "input" {
		t.Fatalf("expected input error for blank brief, got %+v", badStart)
	}
	if badStart.Result != nil {
		t.Fatalf("expected nil Result on early StartTributary error to prevent empty MainView overwrite, got %+v", badStart.Result)
	}
	badInspect := wb.InspectTributary(sessID, "invalid/id")
	if badInspect.Error == nil || badInspect.Error.Code != "input" {
		t.Fatalf("expected input error for invalid tributary id, got %+v", badInspect)
	}
}
