package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func sampleCheckpointForStore(status workflow.AttemptStatus, withApproval bool) workflow.AttemptCheckpoint {
	started := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	updated := time.Date(2026, 12, 25, 10, 5, 0, 0, time.UTC)
	cp := workflow.AttemptCheckpoint{
		SchemaVersion: workflow.CheckpointSchemaVersion,
		TributaryID:   "trib-fixture-01",
		SessionID:     "sess-fixture-01",
		AttemptID:     "att-0001-a1b2c3",
		AttemptSeq:    1,
		WorktreePath:  "C:/tmp/worktrees/trib-fixture-01",
		BranchRef:     "refs/heads/dfs/wb-sess-fixture-01-trib-fixture-01",
		StartSHA:      "1111111111111111111111111111111111111111",
		Status:        status,
		PolicyVersion: workflow.DefaultPolicyVersion,
		GuardState:    workflow.GuardStateStandard,
		HandoffID:     "handoff-fixture-01",
		ExternalRefs: map[string]string{
			"dfs_cli_receipt": "tree-abc123",
		},
		StartedAt: started,
		UpdatedAt: updated,
	}
	if withApproval {
		cp.CandidateSHA = "2222222222222222222222222222222222222222"
		cp.CandidateSource = workflow.CandidateSourceRecoveredTrailer
		cp.ApprovalBindings = []workflow.ApprovalBinding{
			{
				TributaryID:   "trib-fixture-01",
				AttemptID:     "att-0001-a1b2c3",
				CandidateSHA:  cp.CandidateSHA,
				SpecVersion:   1,
				SpecSHA256:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
				PolicyVersion: workflow.DefaultPolicyVersion,
				CriterionID:   "manual-review",
				Note:          "looks good",
				ConfirmedAt:   updated,
			},
		}
	}
	return cp
}

func TestCheckpointStoreGenerateAndLoadV1Fixtures(t *testing.T) {
	runningDir := filepath.Join("testdata", "checkpoints", "v1", "running")
	approvedDir := filepath.Join("testdata", "checkpoints", "v1", "recovered_with_approval")

	if os.Getenv("DFS_GENERATE_CHECKPOINT_FIXTURES") == "1" {
		if err := SaveAttemptCheckpoint(runningDir, sampleCheckpointForStore(workflow.AttemptStatusRunning, false)); err != nil {
			t.Fatalf("generate running fixture: %v", err)
		}
		if err := SaveAttemptCheckpoint(approvedDir, sampleCheckpointForStore(workflow.AttemptStatusRecovered, true)); err != nil {
			t.Fatalf("generate approved fixture: %v", err)
		}
	}

	gotRunning, err := LoadAttemptCheckpoint(runningDir)
	if err != nil {
		t.Fatalf("load v1 running fixture: %v", err)
	}
	if gotRunning.AttemptID != "att-0001-a1b2c3" || gotRunning.Status != workflow.AttemptStatusRunning || gotRunning.ExternalRefs["dfs_cli_receipt"] != "tree-abc123" {
		t.Fatalf("unexpected running fixture contents: %+v", gotRunning)
	}

	gotApproved, err := LoadAttemptCheckpoint(approvedDir)
	if err != nil {
		t.Fatalf("load v1 recovered_with_approval fixture: %v", err)
	}
	if gotApproved.CandidateSHA != "2222222222222222222222222222222222222222" ||
		gotApproved.CandidateSource != workflow.CandidateSourceRecoveredTrailer ||
		gotApproved.PolicyVersion != workflow.DefaultPolicyVersion ||
		gotApproved.GuardState != workflow.GuardStateStandard ||
		gotApproved.HandoffID != "handoff-fixture-01" ||
		len(gotApproved.ApprovalBindings) != 1 ||
		gotApproved.ApprovalBindings[0].CriterionID != "manual-review" {
		t.Fatalf("unexpected approved fixture contents: %+v", gotApproved)
	}

	// 往返写入后不得丢失任何核心字段或扩展槽。
	tmp := t.TempDir()
	if err := SaveAttemptCheckpoint(tmp, gotApproved); err != nil {
		t.Fatalf("round-trip save: %v", err)
	}
	reloaded, err := LoadAttemptCheckpoint(tmp)
	if err != nil {
		t.Fatalf("round-trip load: %v", err)
	}
	if reloaded.AttemptID != gotApproved.AttemptID ||
		reloaded.CandidateSHA != gotApproved.CandidateSHA ||
		len(reloaded.ApprovalBindings) != 1 ||
		reloaded.ExternalRefs["dfs_cli_receipt"] != "tree-abc123" ||
		reloaded.HandoffID != "handoff-fixture-01" {
		t.Fatalf("round-trip lost fields: %+v", reloaded)
	}
}

func TestCheckpointStoreRejectsUnknownFutureSchemaWithoutMutation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, CheckpointFileName)
	raw := []byte("{\n  \"schema_version\": 99,\n  \"future_field\": {\"nested\": true}\n}\n")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	beforeSum := Sum(raw)

	_, err := LoadAttemptCheckpoint(dir)
	if !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion, got %v", err)
	}
	var verErr *SchemaVersionError
	if !errors.As(err, &verErr) {
		t.Fatalf("expected *SchemaVersionError, got %T: %v", err, err)
	}
	if verErr.DiskVersion != 99 || verErr.SupportedMin != CheckpointSupportedMin || verErr.SupportedMax != CheckpointSupportedMax {
		t.Fatalf("unexpected SchemaVersionError details: %+v", verErr)
	}

	after, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if Sum(after) != beforeSum {
		t.Fatal("future schema checkpoint file was mutated on disk")
	}
}

func TestCheckpointStoreRejectsCorruptJSONAndTrailingGarbageWithoutMutation(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
	}{
		{name: "truncated-json", raw: []byte(`{"schema_version": 1, "attempt_id":`)},
		{name: "trailing-garbage", raw: []byte(`{"schema_version": 1, "tributary_id": "t", "session_id": "s", "attempt_id": "att-1", "attempt_seq": 1, "worktree_path": "/w", "branch_ref": "refs/heads/b", "start_sha": "1111111111111111111111111111111111111111", "status": "running", "started_at": "2026-12-25T10:00:00Z"} garbage`)},
		{name: "wrong-schema-type", raw: []byte(`{"schema_version": "one"}`)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, CheckpointFileName)
			if err := os.WriteFile(path, tc.raw, 0o600); err != nil {
				t.Fatal(err)
			}
			before := Sum(tc.raw)
			_, err := LoadAttemptCheckpoint(dir)
			if !errors.Is(err, ErrCorruptRecord) {
				t.Fatalf("expected ErrCorruptRecord for %s, got %v", tc.name, err)
			}
			after, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if Sum(after) != before {
				t.Fatalf("corrupt file %s was mutated on disk", tc.name)
			}
		})
	}
}

func TestCheckpointStoreMissingReturnsNotExist(t *testing.T) {
	_, err := LoadAttemptCheckpoint(t.TempDir())
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}
