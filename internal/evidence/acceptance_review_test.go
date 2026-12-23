package evidence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func reviewSpecWithCriteria(version int, criteria ...workflow.CriterionSpec) workflow.AcceptanceSpec {
	return workflow.AcceptanceSpec{
		SchemaVersion: workflow.AcceptanceSpecSchemaVersion,
		SpecVersion:   version,
		CreatedAt:     time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
		Criteria:      criteria,
	}
}

func TestTableVerificationRejectsTamperedCommandLog(t *testing.T) {
	root, spec, ref, _ := setupReusableCommandEvidence(t)
	logPath := filepath.Join(root, strings.TrimSuffix(ref, ".json")+".stdout.log")
	if err := os.WriteFile(logPath, []byte("tampered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAcceptanceTable(root, spec.SpecSHA256, storeTestCandSHA); err == nil {
		t.Fatal("LoadAcceptanceTable must reject a passed command whose log was tampered")
	}
}

func TestTableVerificationRejectsWrongArgvEvidence(t *testing.T) {
	root, spec, ref, _ := setupReusableCommandEvidence(t)
	rec, _, _, err := LoadCommandEvidence(root, ref)
	if err != nil {
		t.Fatal(err)
	}
	rec.Argv = []string{"go", "test", "./other/..."}
	rec.ArgvHash = ArgvHash(rec.Argv)
	if _, err := SaveCommandEvidence(root, rec, []byte("ok\n"), []byte("")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAcceptanceTable(root, spec.SpecSHA256, storeTestCandSHA); err == nil {
		t.Fatal("LoadAcceptanceTable must reject passed command evidence with mismatched argv")
	}
}

func TestTableVerificationRejectsPassedArtifactWithoutEvidence(t *testing.T) {
	root := t.TempDir()
	spec := saveTestSpec(t, root, reviewSpecWithCriteria(1, workflow.CriterionSpec{
		ID:           "ac-artifact",
		Title:        "Artifact exists",
		Required:     true,
		Kind:         workflow.CriterionKindArtifact,
		ArtifactPath: "dist/app.js",
	}))
	item := storeTestEvidence(spec, storeTestCandSHA, "ac-artifact", workflow.CriterionKindArtifact, workflow.CriterionStatusPassed)
	if err := SaveAcceptanceTable(root, storeTestTable(spec, storeTestCandSHA, []workflow.CriterionEvidence{item})); err == nil {
		t.Fatal("SaveAcceptanceTable must reject passed artifact without readable evidence reference")
	}
}

func TestTableVerificationRejectsPassedManualWithoutEvidence(t *testing.T) {
	root := t.TempDir()
	spec := saveTestSpec(t, root, reviewSpecWithCriteria(1, workflow.CriterionSpec{
		ID:       "ac-manual",
		Title:    "Manual review",
		Required: true,
		Kind:     workflow.CriterionKindManual,
	}))
	item := storeTestEvidence(spec, storeTestCandSHA, "ac-manual", workflow.CriterionKindManual, workflow.CriterionStatusPassed)
	if err := SaveAcceptanceTable(root, storeTestTable(spec, storeTestCandSHA, []workflow.CriterionEvidence{item})); err == nil {
		t.Fatal("SaveAcceptanceTable must reject passed manual criterion without readable evidence reference")
	}
}
