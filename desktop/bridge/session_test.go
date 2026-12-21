package bridge

import (
	"path/filepath"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestBridgeSessionLifecycleAndInvalidInput(t *testing.T) {
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	t.Setenv("DFS_FLOW_SESSIONS_DIR", filepath.Join(base, "sessions"))

	repo, _, _ := makeDesktopFixture(t)
	wb, events, mu := newContractService(t)

	created := wb.CreateSession(app.CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if created.Error != nil || created.Session == nil {
		t.Fatalf("CreateSession failed: %+v", created.Error)
	}
	sessID := created.Session.Session.ID

	listed := wb.ListSessions(repo)
	if listed.Error != nil || listed.Result == nil || len(listed.Result.Sessions) != 1 {
		t.Fatalf("ListSessions failed: %+v", listed)
	}

	inspected := wb.InspectSession(sessID)
	if inspected.Error != nil || inspected.Session == nil || inspected.Session.Session.ID != sessID {
		t.Fatalf("InspectSession failed: %+v", inspected)
	}

	bad := wb.SendSessionMessage(app.SendSessionMessageRequest{SessionID: sessID, Message: "   "})
	if bad.Error == nil || bad.Error.Code != "input" {
		t.Fatalf("expected input error on blank message, got %+v", bad)
	}

	if del := wb.DeleteSession(sessID); !del.Cancelled {
		t.Fatalf("expected DeleteSession success, got %+v", del)
	}
	wb.CloseSessions()

	after := wb.ListSessions(repo)
	if after.Error != nil || after.Result == nil || len(after.Result.Sessions) != 0 {
		t.Fatalf("expected 0 sessions after delete, got %+v", after)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(*events) == 0 || (*events)[0].name != eventSessionUpdated {
		t.Fatalf("expected session:updated event emitted, got %+v", *events)
	}
}
