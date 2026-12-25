package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func sampleHandoffEnvelope(id string, kind workflow.HandoffKind) workflow.HandoffEnvelope {
	created := time.Date(2026, 12, 25, 14, 30, 0, 0, time.UTC)
	env := workflow.HandoffEnvelope{
		SchemaVersion: workflow.HandoffSchemaVersion,
		HandoffID:     id,
		Kind:          kind,
		CreatedAt:     created,
		Source: workflow.HandoffSource{
			RepoID:          "repo-1234567890ab",
			SessionID:       "sess-fixture-01",
			TributaryID:     "trib-fixture-01",
			AttemptID:       "att-0001-a1b2c3",
			Role:            workflow.RoleBuilder,
			ExecutorProfile: "claude-code",
			WorktreePath:    "C:/tmp/worktrees/trib-fixture-01",
			BranchRef:       "refs/heads/dfs/wb-sess-fixture-01-trib-fixture-01",
		},
		Target: workflow.HandoffTarget{
			Role:            workflow.RoleBuilder,
			ExecutorProfile: "codex-cli",
			AllowedScope:    []string{"internal/evidence", "internal/workflow"},
		},
		Goal:            "handoff portable envelope fixture",
		SpecVersion:     1,
		SpecSHA256:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		CandidateSHA:    "2222222222222222222222222222222222222222",
		DecisionRefs:    []string{"dec-001"},
		EvidenceRefs:    []string{"runs/aaaaaaaa-22222222/table.json"},
		UnfinishedItems: []string{"verify M2 store"},
		PolicyVersion:   workflow.DefaultPolicyVersion,
		GuardState:      workflow.GuardStateStandard,
		ExternalRefs:    map[string]string{"issue": "#14"},
	}
	if kind == workflow.HandoffKindRole {
		env.Target.Role = workflow.RoleReviewer
		env.Target.ExecutorProfile = "opencode-acp"
		env.Target.AllowedScope = nil
	}
	return env
}

func TestComputeHandoffContentSHA256StabilityAndTamper(t *testing.T) {
	base := sampleHandoffEnvelope("ho-digest-01", workflow.HandoffKindExecutor)
	reordered := base
	reordered.Target.AllowedScope = []string{"internal/workflow", "internal/evidence"}
	reordered.CreatedAt = base.CreatedAt.In(time.FixedZone("CST", 8*3600))
	sumBase, err := ComputeHandoffContentSHA256(base)
	if err != nil {
		t.Fatalf("hash base: %v", err)
	}
	sumReordered, err := ComputeHandoffContentSHA256(reordered)
	if err != nil {
		t.Fatalf("hash reordered: %v", err)
	}
	if sumBase != sumReordered {
		t.Fatalf("expected stable digest across slice order/tz: %s vs %s", sumBase, sumReordered)
	}
	if !slices.Equal(reordered.Target.AllowedScope, []string{"internal/workflow", "internal/evidence"}) {
		t.Fatal("ComputeHandoffContentSHA256 must not mutate caller slice")
	}

	tampered := base
	tampered.Goal = "tampered goal"
	sumTampered, err := ComputeHandoffContentSHA256(tampered)
	if err != nil {
		t.Fatal(err)
	}
	if sumTampered == sumBase {
		t.Fatal("expected content digest to change after goal mutation")
	}
}

func TestHandoffStoreGenerateAndLoadV1Fixture(t *testing.T) {
	fixtureDir := filepath.Join("testdata", "handoffs", "v1")
	if os.Getenv("DFS_GENERATE_HANDOFF_FIXTURES") == "1" {
		if _, err := SaveHandoffEnvelope(fixtureDir, sampleHandoffEnvelope("ho-fixture-exec", workflow.HandoffKindExecutor)); err != nil {
			t.Fatalf("generate executor fixture: %v", err)
		}
		if _, err := SaveHandoffEnvelope(fixtureDir, sampleHandoffEnvelope("ho-fixture-role", workflow.HandoffKindRole)); err != nil {
			t.Fatalf("generate role fixture: %v", err)
		}
		ledger := workflow.HandoffLedger{
			SchemaVersion: workflow.HandoffSchemaVersion,
			Acceptances: []workflow.HandoffAcceptance{
				{
					HandoffID:         "ho-fixture-exec",
					ContentSHA256:     "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
					Kind:              workflow.HandoffKindExecutor,
					RecipientProfile:  "codex-cli",
					RecipientRole:     workflow.RoleBuilder,
					TargetRepoID:      "repo-1234567890ab",
					TargetTributaryID: "trib-fixture-01",
					AllowedScope:      []string{"internal/evidence"},
					PolicyVersion:     workflow.DefaultPolicyVersion,
					NewAttemptID:      "att-0002-c1d2e3",
					ConfirmedByUser:   true,
					AcceptedAt:        time.Date(2026, 12, 25, 14, 35, 0, 0, time.UTC),
				},
			},
			UpdatedAt: time.Date(2026, 12, 25, 14, 35, 0, 0, time.UTC),
		}
		if err := SaveHandoffLedger(fixtureDir, ledger); err != nil {
			t.Fatalf("generate ledger fixture: %v", err)
		}
	}

	gotExec, err := LoadHandoffEnvelope(fixtureDir, "ho-fixture-exec")
	if err != nil {
		t.Fatalf("load executor fixture: %v", err)
	}
	wantSum, err := ComputeHandoffContentSHA256(gotExec)
	if err != nil {
		t.Fatal(err)
	}
	if gotExec.ContentSHA256 != wantSum || gotExec.Source.RepoID != "repo-1234567890ab" || len(gotExec.Target.AllowedScope) != 2 {
		t.Fatalf("unexpected executor fixture: %+v", gotExec)
	}

	envs, err := ListHandoffEnvelopes(fixtureDir)
	if err != nil {
		t.Fatalf("list envelopes: %v", err)
	}
	if len(envs) != 2 {
		t.Fatalf("expected 2 fixture envelopes, got %d", len(envs))
	}

	ledger, err := LoadHandoffLedger(fixtureDir)
	if err != nil {
		t.Fatalf("load ledger fixture: %v", err)
	}
	if len(ledger.Acceptances) != 1 || ledger.Acceptances[0].HandoffID != "ho-fixture-exec" {
		t.Fatalf("unexpected ledger fixture: %+v", ledger)
	}

	// 往返写入离线文件并读回验证零字段丢失。
	offline := filepath.Join(t.TempDir(), "export.json")
	if err := SaveHandoffEnvelopeFile(offline, gotExec); err != nil {
		t.Fatalf("save offline: %v", err)
	}
	reloaded, err := LoadHandoffEnvelopeFile(offline)
	if err != nil {
		t.Fatalf("load offline: %v", err)
	}
	if reloaded.HandoffID != gotExec.HandoffID || reloaded.ContentSHA256 != gotExec.ContentSHA256 ||
		reloaded.CandidateSHA != gotExec.CandidateSHA || reloaded.ExternalRefs["issue"] != "#14" {
		t.Fatalf("offline round-trip mismatch: %+v", reloaded)
	}
}

func TestHandoffStoreRejectsUnknownSchemaAndCorruptWithoutMutation(t *testing.T) {
	for _, ver := range []int{0, 2, 99} {
		dir := t.TempDir()
		hoDir := filepath.Join(dir, HandoffsDirName)
		if err := os.MkdirAll(hoDir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(hoDir, "ho-bad-ver.json")
		raw := []byte("{\"schema_version\": " + string(rune('0'+ver%10)) + "}\n")
		if ver == 99 {
			raw = []byte("{\"schema_version\": 99, \"future\": true}\n")
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		before := Sum(raw)
		_, err := LoadHandoffEnvelope(dir, "ho-bad-ver")
		if !errors.Is(err, ErrUnsupportedSchemaVersion) {
			t.Fatalf("ver=%d expected ErrUnsupportedSchemaVersion, got %v", ver, err)
		}
		var verErr *SchemaVersionError
		if !errors.As(err, &verErr) || verErr.DiskVersion != ver {
			t.Fatalf("ver=%d unexpected SchemaVersionError: %T %v", ver, err, err)
		}
		after, readErr := os.ReadFile(path)
		if readErr != nil || Sum(after) != before {
			t.Fatalf("ver=%d mutated file on disk", ver)
		}
	}

	corruptCases := []struct {
		name string
		raw  []byte
	}{
		{name: "truncated", raw: []byte(`{"schema_version": 1, "handoff_id":`)},
		{name: "trailing-garbage", raw: []byte(`{"schema_version": 1} extra`)},
		{name: "bad-schema-type", raw: []byte(`{"schema_version": "1"}`)},
	}
	for _, tc := range corruptCases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.json")
			if err := os.WriteFile(path, tc.raw, 0o600); err != nil {
				t.Fatal(err)
			}
			before := Sum(tc.raw)
			if _, err := LoadHandoffEnvelopeFile(path); !errors.Is(err, ErrCorruptRecord) {
				t.Fatalf("%s: expected ErrCorruptRecord, got %v", tc.name, err)
			}
			after, readErr := os.ReadFile(path)
			if readErr != nil || Sum(after) != before {
				t.Fatalf("%s: corrupt file mutated", tc.name)
			}
		})
	}
}

func TestHandoffStoreRejectsTraversalSymlinkAndHandlesMissingLedger(t *testing.T) {
	dir := t.TempDir()
	if _, err := LoadHandoffEnvelope(dir, "../escape"); err == nil {
		t.Fatal("expected path traversal handoff_id to fail")
	}
	if _, err := LoadHandoffEnvelope(dir, "BAD_ID"); err == nil {
		t.Fatal("expected invalid handoff_id to fail")
	}

	ledger, err := LoadHandoffLedger(dir)
	if err != nil {
		t.Fatalf("missing accepted.json should return empty ledger, got: %v", err)
	}
	if ledger.SchemaVersion != workflow.HandoffSchemaVersion || len(ledger.Acceptances) != 0 {
		t.Fatalf("unexpected empty ledger: %+v", ledger)
	}

	// 拒绝目录等非常规文件（跨平台生效），且在支持平台验证符号链接拒绝。
	if _, err := LoadHandoffEnvelopeFile(dir); err == nil {
		t.Fatal("expected directory path to be rejected as non-regular")
	}
	if runtime.GOOS != "windows" {
		target := filepath.Join(t.TempDir(), "real.json")
		if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link.json")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadHandoffEnvelopeFile(link); err == nil {
			t.Fatal("expected symlink envelope file to be rejected")
		}
	}
}
