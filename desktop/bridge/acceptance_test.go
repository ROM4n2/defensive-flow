package bridge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func makeBridgeAcceptanceFixture(t *testing.T) (*WorkbenchService, *[]bridgeEvent, string, string, string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	repo, _, task := makeDesktopFixture(t)
	headSHA := task.BaseSHA
	sessionsDir := filepath.Join(base, "sessions")
	wb, events := newContractServiceWithDeps(app.Dependencies{SessionsDir: sessionsDir})
	created := wb.CreateSession(app.CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if created.Error != nil || created.Session == nil {
		t.Fatalf("CreateSession failed: %+v", created.Error)
	}
	sessionID := created.Session.Session.ID
	tribID := "trib-acc001"
	tribDir := filepath.Join(sessionsDir, sessionID, "tributaries", tribID)
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rec := app.TributaryRecord{
		SchemaVersion:   app.TributarySchemaVersion,
		ID:              tribID,
		SessionID:       sessionID,
		Title:           "bridge acceptance",
		Brief:           "fixture",
		WorkerProfile:   "codex-cli",
		Status:          "completed",
		BaseSHA:         headSHA,
		LatestCommitSHA: headSHA,
		WorktreePath:    repo,
		WorktreeBranch:  "dfs-flow/acc-bridge",
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tribDir, "tributary.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return wb, events, repo, sessionID, tribID
}

func newContractServiceWithDeps(deps app.Dependencies) (*WorkbenchService, *[]bridgeEvent) {
	var events []bridgeEvent
	wb := NewWorkbenchService(app.NewServiceWithDeps(deps))
	wb.SetEmitter(func(name string, payload any) {
		events = append(events, bridgeEvent{name: name, payload: payload})
	})
	return wb, &events
}

func TestBridgeAcceptanceRoundTrip(t *testing.T) {
	wb, events, _, sessionID, tribID := makeBridgeAcceptanceFixture(t)
	headSHA := func() string {
		view := wb.InspectTributary(sessionID, tribID)
		if view.Error != nil || view.Tributary == nil {
			t.Fatalf("InspectTributary failed: %+v", view)
		}
		return view.Tributary.Tributary.LatestCommitSHA
	}()

	confirm := wb.ConfirmAcceptanceSpec(app.ConfirmAcceptanceSpecRequest{
		SessionID:   sessionID,
		TributaryID: tribID,
		Criteria: []workflow.CriterionSpec{
			{ID: "head", Title: "HEAD readable", Required: true, Kind: workflow.CriterionKindCommand, Command: []string{"git", "rev-parse", "HEAD"}},
			{ID: "artifact", Title: "p.go exists", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: "p.go"},
			{ID: "manual-check", Title: "Manual check", Required: true, Kind: workflow.CriterionKindManual},
		},
	})
	if confirm.Error != nil || confirm.View == nil || !confirm.View.HasSpec || confirm.View.SpecVersion != 1 {
		t.Fatalf("ConfirmAcceptanceSpec failed: %+v", confirm)
	}

	verify := wb.VerifyTributaryAcceptance(app.VerifyTributaryAcceptanceRequest{
		SessionID:   sessionID,
		TributaryID: tribID,
	})
	if verify.Error != nil || verify.View == nil || verify.View.Table == nil {
		t.Fatalf("VerifyTributaryAcceptance failed: %+v", verify)
	}
	if verify.View.Counts.Passed != 2 || verify.View.Counts.PendingManual != 1 || verify.View.AllRequiredPassed {
		t.Fatalf("expected 2 passed + 1 pending manual, got %+v", verify.View)
	}
	if len(*events) == 0 {
		t.Fatal("expected acceptance mutations to emit update events")
	}

	manual := wb.ConfirmManualCriterion(app.ConfirmManualCriterionRequest{
		SessionID:    sessionID,
		TributaryID:  tribID,
		CriterionID:  "manual-check",
		CandidateSHA: headSHA,
		SpecVersion:  1,
		Note:         "reviewed",
	})
	if manual.Error != nil || manual.View == nil || !manual.View.AllRequiredPassed || !manual.View.GateEligible {
		t.Fatalf("ConfirmManualCriterion failed: %+v", manual)
	}

	logResp := wb.ReadAcceptanceCriterionLog(app.ReadAcceptanceCriterionLogRequest{
		SessionID:    sessionID,
		TributaryID:  tribID,
		CriterionID:  "head",
		SpecVersion:  1,
		CandidateSHA: headSHA,
	})
	if logResp.Error != nil || logResp.Log == nil {
		t.Fatalf("ReadAcceptanceCriterionLog failed: %+v", logResp)
	}
	if logResp.Log.Status != workflow.CriterionStatusPassed || len(logResp.Log.Argv) == 0 || logResp.Log.Argv[0] != "git" || !strings.Contains(logResp.Log.Stdout, headSHA) {
		t.Fatalf("unexpected criterion log: %+v", logResp.Log)
	}
	if len(logResp.Log.Stdout) > 64*1024 || len(logResp.Log.Stderr) > 64*1024 {
		t.Fatalf("criterion log must stay bounded: stdout=%d stderr=%d", len(logResp.Log.Stdout), len(logResp.Log.Stderr))
	}

	stale := wb.ConfirmManualCriterion(app.ConfirmManualCriterionRequest{
		SessionID:    sessionID,
		TributaryID:  tribID,
		CriterionID:  "manual-check",
		CandidateSHA: "0000000000000000000000000000000000000000",
		SpecVersion:  1,
	})
	if stale.Error == nil || stale.Error.Code != "stale_candidate" {
		t.Fatalf("expected stale_candidate error, got %+v", stale)
	}
}
