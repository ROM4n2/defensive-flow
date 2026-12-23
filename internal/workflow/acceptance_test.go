package workflow

import (
	"strings"
	"testing"
	"time"
)

const (
	acceptanceTestSHA    = "0123456789abcdef0123456789abcdef01234567"
	acceptanceTestDigest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func mixedAcceptanceSpec() AcceptanceSpec {
	return AcceptanceSpec{
		SchemaVersion: AcceptanceSpecSchemaVersion,
		SpecVersion:   1,
		SpecSHA256:    acceptanceTestDigest,
		CreatedAt:     time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		Criteria: []CriterionSpec{
			{
				ID:          "ac-tests",
				Title:       "Repository tests pass",
				Description: "go test ./... exits zero",
				Required:    true,
				Kind:        CriterionKindCommand,
				Command:     []string{"go", "test", "./..."},
			},
			{
				ID:             "ac-dist-bundle",
				Title:          "Distribution bundle exists",
				Required:       true,
				Kind:           CriterionKindArtifact,
				ArtifactGlob:   "dist/**/*.js",
				MinBytes:       128,
				ExpectedSHA256: acceptanceTestDigest,
			},
			{
				ID:       "ac-manual-ux",
				Title:    "UX reviewed manually",
				Required: true,
				Kind:     CriterionKindManual,
			},
		},
	}
}

func evidenceFor(spec AcceptanceSpec, id string, kind CriterionKind, status CriterionStatus) CriterionEvidence {
	return CriterionEvidence{
		CriterionID:  id,
		Kind:         kind,
		Status:       status,
		CandidateSHA: acceptanceTestSHA,
		SpecVersion:  spec.SpecVersion,
		SpecSHA256:   spec.SpecSHA256,
		CheckedAt:    time.Date(2026, 12, 22, 10, 5, 0, 0, time.UTC),
	}
}

func totalCounts(c AcceptanceCounts) int {
	return c.Passed + c.Failed + c.Unverified + c.PendingManual + c.Blocked
}

func TestValidateAcceptanceSpecAcceptsMixedKinds(t *testing.T) {
	spec := mixedAcceptanceSpec()
	if err := ValidateAcceptanceSpec(spec); err != nil {
		t.Fatalf("expected valid mixed spec, got %v", err)
	}

	exact := mixedAcceptanceSpec()
	exact.Criteria = append(exact.Criteria, CriterionSpec{
		ID:           "ac-readme",
		Title:        "README updated",
		Required:     false,
		Kind:         CriterionKindArtifact,
		ArtifactPath: "docs/readme.md",
	})
	if err := ValidateAcceptanceSpec(exact); err != nil {
		t.Fatalf("expected valid exact artifact spec, got %v", err)
	}

	unsigned := mixedAcceptanceSpec()
	unsigned.SpecSHA256 = ""
	if err := ValidateAcceptanceSpec(unsigned); err != nil {
		t.Fatalf("expected pre-hash spec accepted, got %v", err)
	}
}

func TestValidateAcceptanceSpecRejectsInvalid(t *testing.T) {
	base := mixedAcceptanceSpec()
	cases := []struct {
		name   string
		mutate func(*AcceptanceSpec)
		want   string
	}{
		{"duplicate criterion id", func(s *AcceptanceSpec) {
			s.Criteria = append(s.Criteria, CriterionSpec{ID: "ac-tests", Title: "dup", Kind: CriterionKindManual})
		}, "duplicate criterion id"},
		{"empty criterion id", func(s *AcceptanceSpec) { s.Criteria[0].ID = "" }, "invalid criterion id"},
		{"invalid criterion id uppercase", func(s *AcceptanceSpec) { s.Criteria[0].ID = "AC-Tests" }, "invalid criterion id"},
		{"invalid criterion id slash", func(s *AcceptanceSpec) { s.Criteria[0].ID = "ac/tests" }, "invalid criterion id"},
		{"empty command argv", func(s *AcceptanceSpec) { s.Criteria[0].Command = nil }, "non-empty argv"},
		{"blank command executable", func(s *AcceptanceSpec) { s.Criteria[0].Command = []string{"  "} }, "non-empty argv"},
		{"missing artifact path and glob", func(s *AcceptanceSpec) { s.Criteria[1].ArtifactGlob = "" }, "exactly one of artifact_path or artifact_glob"},
		{"artifact path and glob both set", func(s *AcceptanceSpec) { s.Criteria[1].ArtifactPath = "dist/app.js" }, "exactly one of artifact_path or artifact_glob"},
		{"artifact path escape", func(s *AcceptanceSpec) {
			s.Criteria[1].ArtifactGlob = ""
			s.Criteria[1].ArtifactPath = "../secret.txt"
		}, "artifact_path"},
		{"artifact glob git dir", func(s *AcceptanceSpec) { s.Criteria[1].ArtifactGlob = ".git/**" }, ".git"},
		{"unknown kind", func(s *AcceptanceSpec) { s.Criteria[0].Kind = CriterionKind("shell") }, "unsupported kind"},
		{"unsupported schema version", func(s *AcceptanceSpec) { s.SchemaVersion = AcceptanceSpecSchemaVersion + 1 }, "schema version"},
		{"zero spec version", func(s *AcceptanceSpec) { s.SpecVersion = 0 }, "spec version"},
		{"empty criteria", func(s *AcceptanceSpec) { s.Criteria = nil }, "at least one criterion"},
		{"no required criteria", func(s *AcceptanceSpec) {
			for i := range s.Criteria {
				s.Criteria[i].Required = false
			}
		}, "at least one required criterion"},
		{"empty title", func(s *AcceptanceSpec) { s.Criteria[2].Title = "   " }, "title"},
		{"negative min bytes", func(s *AcceptanceSpec) { s.Criteria[1].MinBytes = -1 }, "min_bytes"},
		{"invalid expected sha256", func(s *AcceptanceSpec) { s.Criteria[1].ExpectedSHA256 = "xyz" }, "expected_sha256"},
		{"invalid spec sha256", func(s *AcceptanceSpec) { s.SpecSHA256 = "abc" }, "spec sha256"},
		{"formal_proof with command", func(s *AcceptanceSpec) {
			s.Criteria = append(s.Criteria, CriterionSpec{ID: "ac-proof", Title: "proof", Kind: CriterionKindFormalProof, Command: []string{"true"}})
		}, "formal_proof"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := base
			spec.Criteria = append([]CriterionSpec(nil), base.Criteria...)
			tc.mutate(&spec)
			err := ValidateAcceptanceSpec(spec)
			if err == nil {
				t.Fatalf("expected rejection for %s", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestAggregateAcceptanceStatusBlocksOnRequiredArtifactAndManual(t *testing.T) {
	spec := mixedAcceptanceSpec()
	cmd := evidenceFor(spec, "ac-tests", CriterionKindCommand, CriterionStatusPassed)
	artifactFailed := evidenceFor(spec, "ac-dist-bundle", CriterionKindArtifact, CriterionStatusFailed)
	manualPending := evidenceFor(spec, "ac-manual-ux", CriterionKindManual, CriterionStatusPendingManual)

	summary := AggregateAcceptanceStatus(spec, []CriterionEvidence{cmd, artifactFailed, manualPending})
	if summary.AllRequiredPassed {
		t.Fatal("expected required artifact failure to block all-required pass")
	}
	if summary.Counts != (AcceptanceCounts{Passed: 1, Failed: 1, PendingManual: 1}) {
		t.Fatalf("unexpected counts: %+v", summary.Counts)
	}

	artifactPassed := evidenceFor(spec, "ac-dist-bundle", CriterionKindArtifact, CriterionStatusPassed)
	summary = AggregateAcceptanceStatus(spec, []CriterionEvidence{cmd, artifactPassed, manualPending})
	if summary.AllRequiredPassed {
		t.Fatal("expected pending manual criterion to block all-required pass")
	}
	if summary.Counts != (AcceptanceCounts{Passed: 2, PendingManual: 1}) {
		t.Fatalf("unexpected counts: %+v", summary.Counts)
	}

	manualPassed := evidenceFor(spec, "ac-manual-ux", CriterionKindManual, CriterionStatusPassed)
	summary = AggregateAcceptanceStatus(spec, []CriterionEvidence{cmd, artifactPassed, manualPassed})
	if !summary.AllRequiredPassed {
		t.Fatalf("expected all required passed, got %+v", summary)
	}
	if summary.Counts != (AcceptanceCounts{Passed: 3}) {
		t.Fatalf("unexpected counts: %+v", summary.Counts)
	}
}

func TestAggregateAcceptanceStatusFormalProofNeverPassed(t *testing.T) {
	spec := mixedAcceptanceSpec()
	spec.Criteria = append(spec.Criteria, CriterionSpec{
		ID:       "ac-formal",
		Title:    "Formal proof reserved",
		Required: true,
		Kind:     CriterionKindFormalProof,
	})
	items := []CriterionEvidence{
		evidenceFor(spec, "ac-tests", CriterionKindCommand, CriterionStatusPassed),
		evidenceFor(spec, "ac-dist-bundle", CriterionKindArtifact, CriterionStatusPassed),
		evidenceFor(spec, "ac-manual-ux", CriterionKindManual, CriterionStatusPassed),
		evidenceFor(spec, "ac-formal", CriterionKindFormalProof, CriterionStatusPassed),
	}
	summary := AggregateAcceptanceStatus(spec, items)
	if summary.AllRequiredPassed {
		t.Fatal("formal_proof must never satisfy the required gate")
	}
	if summary.Counts.Passed != 3 || summary.Counts.Unverified != 1 {
		t.Fatalf("expected formal_proof counted as unverified, got %+v", summary.Counts)
	}

	// 即便证据类型被误标为 command，formal_proof 也不得被提升为 passed。
	items[3].Kind = CriterionKindCommand
	summary = AggregateAcceptanceStatus(spec, items)
	if summary.AllRequiredPassed || summary.Counts.Unverified != 1 {
		t.Fatalf("formal_proof promoted by command evidence: %+v", summary)
	}
}

func TestAggregateAcceptanceStatusOptionalFailureDoesNotBlock(t *testing.T) {
	spec := mixedAcceptanceSpec()
	spec.Criteria = append(spec.Criteria, CriterionSpec{
		ID:           "ac-optional-doc",
		Title:        "Optional changelog entry",
		Required:     false,
		Kind:         CriterionKindArtifact,
		ArtifactPath: "CHANGELOG.md",
	})
	items := []CriterionEvidence{
		evidenceFor(spec, "ac-tests", CriterionKindCommand, CriterionStatusPassed),
		evidenceFor(spec, "ac-dist-bundle", CriterionKindArtifact, CriterionStatusPassed),
		evidenceFor(spec, "ac-manual-ux", CriterionKindManual, CriterionStatusPassed),
		evidenceFor(spec, "ac-optional-doc", CriterionKindArtifact, CriterionStatusFailed),
	}
	summary := AggregateAcceptanceStatus(spec, items)
	if !summary.AllRequiredPassed {
		t.Fatalf("optional failure must not block all-required pass: %+v", summary)
	}
	if summary.Counts.Passed != 3 || summary.Counts.Failed != 1 {
		t.Fatalf("optional failure must remain counted: %+v", summary.Counts)
	}
	if totalCounts(summary.Counts) != len(spec.Criteria) {
		t.Fatalf("counts total %d must equal criteria %d", totalCounts(summary.Counts), len(spec.Criteria))
	}
}

func TestAggregateAcceptanceStatusHonorsSpecBinding(t *testing.T) {
	spec := mixedAcceptanceSpec()
	staleVersion := evidenceFor(spec, "ac-tests", CriterionKindCommand, CriterionStatusPassed)
	staleVersion.SpecVersion = spec.SpecVersion - 1
	staleHash := evidenceFor(spec, "ac-dist-bundle", CriterionKindArtifact, CriterionStatusPassed)
	staleHash.SpecSHA256 = strings.Repeat("f", 64)
	wrongKind := evidenceFor(spec, "ac-manual-ux", CriterionKindCommand, CriterionStatusPassed)
	extra := evidenceFor(spec, "ac-obsolete", CriterionKindCommand, CriterionStatusPassed)

	summary := AggregateAcceptanceStatus(spec, []CriterionEvidence{staleVersion, staleHash, wrongKind, extra})
	if summary.AllRequiredPassed {
		t.Fatal("stale or mismatched evidence must not satisfy current spec")
	}
	if summary.Counts.Unverified != 2 || summary.Counts.PendingManual != 1 || summary.Counts.Passed != 0 {
		t.Fatalf("unexpected counts for stale evidence: %+v", summary.Counts)
	}
	if totalCounts(summary.Counts) != len(spec.Criteria) {
		t.Fatalf("orphan items must not inflate counts: %d vs %d", totalCounts(summary.Counts), len(spec.Criteria))
	}
}

func TestAggregateAcceptanceStatusMissingEvidence(t *testing.T) {
	spec := mixedAcceptanceSpec()
	summary := AggregateAcceptanceStatus(spec, nil)
	if summary.AllRequiredPassed {
		t.Fatal("missing evidence must not pass")
	}
	if summary.Counts.Unverified != 2 || summary.Counts.PendingManual != 1 {
		t.Fatalf("unexpected counts for missing evidence: %+v", summary.Counts)
	}
	if totalCounts(summary.Counts) != len(spec.Criteria) {
		t.Fatalf("counts total %d must equal criteria %d", totalCounts(summary.Counts), len(spec.Criteria))
	}
}
