package evidence

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	storeTestCandSHA  = "0123456789abcdef0123456789abcdef01234567"
	storeTestOtherSHA = "fedcba9876543210fedcba9876543210fedcba98"
)

func storeTestAcceptanceSpec(version int) workflow.AcceptanceSpec {
	return workflow.AcceptanceSpec{
		SchemaVersion: workflow.AcceptanceSpecSchemaVersion,
		SpecVersion:   version,
		CreatedAt:     time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		Criteria: []workflow.CriterionSpec{
			{
				ID:       "ac-tests",
				Title:    "Repository tests pass",
				Required: true,
				Kind:     workflow.CriterionKindCommand,
				Command:  []string{"go", "test", "./..."},
			},
			{
				ID:           "ac-artifact",
				Title:        "Artifact exists",
				Required:     true,
				Kind:         workflow.CriterionKindArtifact,
				ArtifactPath: "dist/app.js",
			},
		},
	}
}

func saveTestSpec(t *testing.T, root string, spec workflow.AcceptanceSpec) workflow.AcceptanceSpec {
	t.Helper()
	digest, err := SaveAcceptanceSpec(root, spec)
	if err != nil {
		t.Fatalf("save spec v%d: %v", spec.SpecVersion, err)
	}
	loaded, err := LoadAcceptanceSpec(root, spec.SpecVersion)
	if err != nil {
		t.Fatalf("load spec v%d: %v", spec.SpecVersion, err)
	}
	if loaded.SpecSHA256 != digest {
		t.Fatalf("loaded spec sha %s != saved %s", loaded.SpecSHA256, digest)
	}
	return loaded
}

func storeTestEvidence(spec workflow.AcceptanceSpec, candSHA, id string, kind workflow.CriterionKind, status workflow.CriterionStatus) workflow.CriterionEvidence {
	return workflow.CriterionEvidence{
		CriterionID:  id,
		Kind:         kind,
		Status:       status,
		CandidateSHA: candSHA,
		SpecVersion:  spec.SpecVersion,
		SpecSHA256:   spec.SpecSHA256,
		CheckedAt:    time.Date(2026, 12, 22, 11, 0, 0, 0, time.UTC),
	}
}

func storeTestArtifactEvidence(t *testing.T, root string, spec workflow.AcceptanceSpec, candSHA, id string) workflow.CriterionEvidence {
	t.Helper()
	item := storeTestEvidence(spec, candSHA, id, workflow.CriterionKindArtifact, workflow.CriterionStatusPassed)
	item.Summary = "artifact ok"
	ref, err := SaveCriterionEvidence(root, CriterionEvidenceRecord{
		Kind:         workflow.CriterionKindArtifact,
		CriterionID:  id,
		CandidateSHA: candSHA,
		SpecVersion:  spec.SpecVersion,
		SpecSHA256:   spec.SpecSHA256,
		Status:       workflow.CriterionStatusPassed,
		Summary:      item.Summary,
		CheckedAt:    item.CheckedAt,
	})
	if err != nil {
		t.Fatalf("save artifact evidence: %v", err)
	}
	item.EvidenceRef = ref
	return item
}

func storeTestTable(spec workflow.AcceptanceSpec, candSHA string, items []workflow.CriterionEvidence) workflow.AcceptanceEvidenceTable {
	summary := workflow.AggregateAcceptanceStatus(spec, items)
	return workflow.AcceptanceEvidenceTable{
		SchemaVersion:     workflow.AcceptanceSpecSchemaVersion,
		TributaryID:       "trib-a1",
		CandidateSHA:      candSHA,
		SpecVersion:       spec.SpecVersion,
		SpecSHA256:        spec.SpecSHA256,
		Items:             items,
		AllRequiredPassed: summary.AllRequiredPassed,
		Counts:            summary.Counts,
	}
}

func tablePath(root, specSHA, candSHA string) string {
	return filepath.Join(root, "runs", fmt.Sprintf("%s-%s", specSHA[:8], candSHA[:8]), "table.json")
}

func setupReusableCommandEvidence(t *testing.T) (root string, spec workflow.AcceptanceSpec, ref string, argv []string) {
	t.Helper()
	root = t.TempDir()
	spec = saveTestSpec(t, root, storeTestAcceptanceSpec(1))
	argv = []string{"go", "test", "./..."}
	exit := 0
	ref, err := SaveCommandEvidence(root, CommandEvidenceRecord{
		CriterionID:  "ac-tests",
		CandidateSHA: storeTestCandSHA,
		SpecVersion:  spec.SpecVersion,
		SpecSHA256:   spec.SpecSHA256,
		Argv:         argv,
		Status:       workflow.CriterionStatusPassed,
		ExitCode:     &exit,
		CheckedAt:    time.Date(2026, 12, 22, 11, 5, 0, 0, time.UTC),
	}, []byte("ok\n"), []byte(""))
	if err != nil {
		t.Fatalf("save command evidence: %v", err)
	}
	cmd := storeTestEvidence(spec, storeTestCandSHA, "ac-tests", workflow.CriterionKindCommand, workflow.CriterionStatusPassed)
	cmd.EvidenceRef = ref
	artifact := storeTestArtifactEvidence(t, root, spec, storeTestCandSHA, "ac-artifact")
	if err := SaveAcceptanceTable(root, storeTestTable(spec, storeTestCandSHA, []workflow.CriterionEvidence{cmd, artifact})); err != nil {
		t.Fatalf("save table: %v", err)
	}
	return root, spec, ref, argv
}

func TestSaveAcceptanceSpecIsExclusiveImmutable(t *testing.T) {
	root := t.TempDir()
	spec := storeTestAcceptanceSpec(1)
	digest, err := SaveAcceptanceSpec(root, spec)
	if err != nil {
		t.Fatalf("save spec: %v", err)
	}
	if !validHexDigest(digest, 64) {
		t.Fatalf("expected 64-hex spec digest, got %q", digest)
	}
	specPath := filepath.Join(root, "specs", "v1.json")
	before, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	changed := storeTestAcceptanceSpec(1)
	changed.Criteria[0].Title = "Changed title"
	if _, err := SaveAcceptanceSpec(root, changed); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected exclusive write error, got %v", err)
	}
	after, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("existing v1.json was modified by rejected overwrite")
	}
	loaded, err := LoadAcceptanceSpec(root, 1)
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	if loaded.SpecSHA256 != digest || loaded.Criteria[0].Title != spec.Criteria[0].Title {
		t.Fatalf("unexpected loaded spec: %+v", loaded)
	}
}

func TestTamperedAcceptanceBytesRejected(t *testing.T) {
	t.Run("spec raw noncanonical bytes", func(t *testing.T) {
		root := t.TempDir()
		saveTestSpec(t, root, storeTestAcceptanceSpec(1))
		specPath := filepath.Join(root, "specs", "v1.json")
		raw, err := os.ReadFile(specPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(specPath, append(raw, ' '), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadAcceptanceSpec(root, 1); err == nil {
			t.Fatal("expected noncanonical spec bytes rejected")
		}
	})

	t.Run("spec canonical rewrite digest mismatch", func(t *testing.T) {
		root := t.TempDir()
		saveTestSpec(t, root, storeTestAcceptanceSpec(1))
		specPath := filepath.Join(root, "specs", "v1.json")
		raw, err := os.ReadFile(specPath)
		if err != nil {
			t.Fatal(err)
		}
		var spec workflow.AcceptanceSpec
		if err := json.Unmarshal(raw, &spec); err != nil {
			t.Fatal(err)
		}
		spec.Criteria[0].Title = "Tampered title"
		tampered, err := json.MarshalIndent(spec, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(specPath, tampered, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadAcceptanceSpec(root, 1); err == nil || !strings.Contains(err.Error(), "sha256") {
			t.Fatalf("expected sha256 verification failure, got %v", err)
		}
	})

	t.Run("table raw noncanonical bytes", func(t *testing.T) {
		root, spec, _, _ := setupReusableCommandEvidence(t)
		path := tablePath(root, spec.SpecSHA256, storeTestCandSHA)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadAcceptanceTable(root, spec.SpecSHA256, storeTestCandSHA); err == nil {
			t.Fatal("expected noncanonical table bytes rejected")
		}
	})

	t.Run("table canonical rewrite summary mismatch", func(t *testing.T) {
		root, spec, _, _ := setupReusableCommandEvidence(t)
		path := tablePath(root, spec.SpecSHA256, storeTestCandSHA)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var table workflow.AcceptanceEvidenceTable
		if err := json.Unmarshal(raw, &table); err != nil {
			t.Fatal(err)
		}
		table.Items[0].Status = workflow.CriterionStatusFailed
		tampered, err := json.MarshalIndent(table, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, tampered, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadAcceptanceTable(root, spec.SpecSHA256, storeTestCandSHA); err == nil || !strings.Contains(err.Error(), "summary") {
			t.Fatalf("expected summary mismatch on tampered table, got %v", err)
		}
	})

	t.Run("log tampered bytes fail sha256", func(t *testing.T) {
		root, spec, ref, _ := setupReusableCommandEvidence(t)
		logPath := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(ref, ".json")+".stdout.log"))
		if err := os.WriteFile(logPath, []byte("tampered\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := LoadCommandEvidence(root, ref); err == nil || !strings.Contains(err.Error(), "sha256") {
			t.Fatalf("expected log sha256 failure, got %v", err)
		}
		_, hit, err := FindReusableCommandEvidence(root, spec.SpecSHA256, storeTestCandSHA, "ac-tests", ArgvHash([]string{"go", "test", "./..."}))
		if err == nil || hit {
			t.Fatalf("tampered log must not be reusable: hit=%v err=%v", hit, err)
		}
	})
}

func TestUnsupportedSchemaVersionRejectedWithoutDiskWrites(t *testing.T) {
	root := t.TempDir()
	future := storeTestAcceptanceSpec(1)
	future.SchemaVersion = workflow.AcceptanceSpecSchemaVersion + 1
	if _, err := SaveAcceptanceSpec(root, future); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "specs", "v1.json")); !os.IsNotExist(err) {
		t.Fatalf("future schema save must not write spec file: %v", err)
	}

	specsDir := filepath.Join(root, "specs")
	if err := os.MkdirAll(specsDir, 0700); err != nil {
		t.Fatal(err)
	}
	futurePath := filepath.Join(specsDir, "v2.json")
	futureOnDisk := storeTestAcceptanceSpec(2)
	futureOnDisk.SchemaVersion = workflow.AcceptanceSpecSchemaVersion + 1
	if err := WriteCanonicalJSON(futurePath, futureOnDisk); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(futurePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAcceptanceSpec(root, 2); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion on load, got %v", err)
	}
	after, err := os.ReadFile(futurePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("rejected future schema load modified the file")
	}

	futureTable := workflow.AcceptanceEvidenceTable{
		SchemaVersion: workflow.AcceptanceSpecSchemaVersion + 1,
		TributaryID:   "trib-a1",
		CandidateSHA:  storeTestCandSHA,
		SpecVersion:   1,
		SpecSHA256:    strings.Repeat("a", 64),
	}
	if err := SaveAcceptanceTable(root, futureTable); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("expected ErrUnsupportedSchemaVersion for table save, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "runs")); !os.IsNotExist(err) {
		t.Fatalf("future table save must not create runs dir: %v", err)
	}
}

func TestSpecVersionBumpKeepsHistoryButNotCurrentTable(t *testing.T) {
	root := t.TempDir()
	spec1 := saveTestSpec(t, root, storeTestAcceptanceSpec(1))
	exit := 0
	cmdRef, err := SaveCommandEvidence(root, CommandEvidenceRecord{
		CriterionID:  "ac-tests",
		CandidateSHA: storeTestCandSHA,
		SpecVersion:  spec1.SpecVersion,
		SpecSHA256:   spec1.SpecSHA256,
		Argv:         []string{"go", "test", "./..."},
		Status:       workflow.CriterionStatusPassed,
		ExitCode:     &exit,
		CheckedAt:    time.Date(2026, 12, 22, 11, 5, 0, 0, time.UTC),
	}, []byte("ok\n"), []byte(""))
	if err != nil {
		t.Fatalf("save command evidence: %v", err)
	}
	cmd := storeTestEvidence(spec1, storeTestCandSHA, "ac-tests", workflow.CriterionKindCommand, workflow.CriterionStatusPassed)
	cmd.EvidenceRef = cmdRef
	items := []workflow.CriterionEvidence{
		cmd,
		storeTestArtifactEvidence(t, root, spec1, storeTestCandSHA, "ac-artifact"),
	}
	if err := SaveAcceptanceTable(root, storeTestTable(spec1, storeTestCandSHA, items)); err != nil {
		t.Fatalf("save v1 table: %v", err)
	}

	v2 := storeTestAcceptanceSpec(2)
	v2.Criteria = append(v2.Criteria, workflow.CriterionSpec{
		ID:       "ac-manual",
		Title:    "Manual check",
		Required: true,
		Kind:     workflow.CriterionKindManual,
	})
	spec2 := saveTestSpec(t, root, v2)
	if spec1.SpecSHA256 == spec2.SpecSHA256 {
		t.Fatal("v2 digest must differ from v1")
	}

	specs, err := ListAcceptanceSpecs(root)
	if err != nil {
		t.Fatalf("list specs: %v", err)
	}
	if len(specs) != 2 || specs[0].SpecVersion != 1 || specs[1].SpecVersion != 2 {
		t.Fatalf("expected specs [v1, v2], got %+v", specs)
	}

	loadedV1, err := LoadAcceptanceSpec(root, 1)
	if err != nil || loadedV1.SpecSHA256 != spec1.SpecSHA256 {
		t.Fatalf("v1 must remain readable: %v", err)
	}
	if got, err := LoadAcceptanceTable(root, spec1.SpecSHA256, storeTestCandSHA); err != nil || got.SpecVersion != 1 || !got.AllRequiredPassed {
		t.Fatalf("v1 table must remain readable: got=%+v err=%v", got, err)
	}
	if _, err := LoadAcceptanceTable(root, spec2.SpecSHA256, storeTestCandSHA); !os.IsNotExist(err) {
		t.Fatalf("expected no table for (v2, same candidate), got %v", err)
	}
	_, hit, err := FindReusableCommandEvidence(root, spec2.SpecSHA256, storeTestCandSHA, "ac-tests", ArgvHash([]string{"go", "test", "./..."}))
	if err != nil || hit {
		t.Fatalf("v1 command evidence must not be reused for v2: hit=%v err=%v", hit, err)
	}
}

func TestFindReusableCommandEvidenceRequiresExactTupleAndVerifiedLogs(t *testing.T) {
	root, spec, ref, argv := setupReusableCommandEvidence(t)
	argvHash := ArgvHash(argv)

	reused, hit, err := FindReusableCommandEvidence(root, spec.SpecSHA256, storeTestCandSHA, "ac-tests", argvHash)
	if err != nil || !hit {
		t.Fatalf("expected reuse hit, hit=%v err=%v", hit, err)
	}
	if reused.ReusedFrom != ref || reused.EvidenceRef != ref || reused.Status != workflow.CriterionStatusPassed {
		t.Fatalf("unexpected reused evidence: %+v", reused)
	}

	cases := []struct {
		name     string
		specSHA  string
		candSHA  string
		id       string
		argvHash string
	}{
		{"argv hash mismatch", spec.SpecSHA256, storeTestCandSHA, "ac-tests", ArgvHash([]string{"go", "test", "./internal/..."})},
		{"criterion absent", spec.SpecSHA256, storeTestCandSHA, "ac-missing", argvHash},
		{"candidate mismatch", spec.SpecSHA256, storeTestOtherSHA, "ac-tests", argvHash},
		{"spec mismatch", strings.Repeat("d", 64), storeTestCandSHA, "ac-tests", argvHash},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, hit, err := FindReusableCommandEvidence(root, tc.specSHA, tc.candSHA, tc.id, tc.argvHash)
			if err != nil {
				t.Fatalf("expected clean miss, got error: %v", err)
			}
			if hit {
				t.Fatal("expected reuse miss")
			}
		})
	}

	logPath := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(ref, ".json")+".stdout.log"))
	if err := os.WriteFile(logPath, []byte("tampered\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := FindReusableCommandEvidence(root, spec.SpecSHA256, storeTestCandSHA, "ac-tests", argvHash); err == nil || hit {
		t.Fatalf("tampered log must fail reuse verification: hit=%v err=%v", hit, err)
	}
}

func TestFindReusableCommandEvidenceMissesNonPassedCriterion(t *testing.T) {
	root := t.TempDir()
	spec := saveTestSpec(t, root, storeTestAcceptanceSpec(1))
	exit := 1
	ref, err := SaveCommandEvidence(root, CommandEvidenceRecord{
		CriterionID:  "ac-tests",
		CandidateSHA: storeTestCandSHA,
		SpecVersion:  spec.SpecVersion,
		SpecSHA256:   spec.SpecSHA256,
		Argv:         []string{"go", "test", "./..."},
		Status:       workflow.CriterionStatusFailed,
		ExitCode:     &exit,
		CheckedAt:    time.Date(2026, 12, 22, 11, 5, 0, 0, time.UTC),
	}, []byte("FAIL\n"), []byte(""))
	if err != nil {
		t.Fatalf("save command evidence: %v", err)
	}
	cmd := storeTestEvidence(spec, storeTestCandSHA, "ac-tests", workflow.CriterionKindCommand, workflow.CriterionStatusFailed)
	cmd.EvidenceRef = ref
	artifact := storeTestArtifactEvidence(t, root, spec, storeTestCandSHA, "ac-artifact")
	if err := SaveAcceptanceTable(root, storeTestTable(spec, storeTestCandSHA, []workflow.CriterionEvidence{cmd, artifact})); err != nil {
		t.Fatalf("save table: %v", err)
	}
	if _, hit, err := FindReusableCommandEvidence(root, spec.SpecSHA256, storeTestCandSHA, "ac-tests", ArgvHash([]string{"go", "test", "./..."})); err != nil || hit {
		t.Fatalf("failed command evidence must not be reused: hit=%v err=%v", hit, err)
	}
}
